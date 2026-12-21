package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
)

type rounds struct {
	app  *App
	mu   sync.Mutex
	byID map[string]*round
}

type round struct {
	mu                           sync.Mutex
	page, receiver, scene, title string
	epoch                        int
	last                         time.Time
	initial, state, submitted    M
	note                         string
	preview                      M
	ready                        chan struct{}
	waiting, busy                bool
	revision                     int
	queue                        []M
	result                       M
	jobID                        int
	failure                      string
}

func newRounds(a *App) *rounds {
	return &rounds{app: a, byID: make(map[string]*round)}
}

func newKey() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}

func (rs *rounds) add(r *round) error {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	for key, old := range rs.byID {
		old.mu.Lock()
		age := time.Since(old.last)
		stale := !old.waiting && !old.busy && age > 4*time.Hour
		old.mu.Unlock()
		if stale {
			delete(rs.byID, key)
		}
	}
	if len(rs.byID) >= 128 {
		return errors.New("本机等待的交接太多，请稍后重试")
	}
	r.page, r.receiver, r.last, r.ready = newKey(), newKey(), time.Now(), make(chan struct{})
	rs.byID[r.page], rs.byID[r.receiver] = r, r
	return nil
}

var revisionName = regexp.MustCompile(`^codex-([a-zA-Z0-9][a-zA-Z0-9_-]{0,79})$`)

func (rs *rounds) open(body M) (M, error) {
	a := rs.app
	scene := jsonx.String(body["scene"])
	// 修订版只从 Codex 的专属目录加载，不改变共用的场景菜单。
	if m := revisionName.FindStringSubmatch(scene); m != nil {
		a.mu.Lock()
		same := a.sceneID == scene
		a.mu.Unlock()
		if !same {
			if err := a.usePanel(scene, filepath.Join("output", "codex", m[1], "panel.json")); err != nil {
				return nil, err
			}
		}
	}
	loaded, err := a.API("load", M{"scene": scene})
	if err != nil {
		return nil, err
	}
	if jsonx.Bool(jsonx.Map(loaded)["empty"]) {
		return nil, errors.New(jsonx.String(jsonx.Map(loaded)["text"]))
	}
	a.sceneLock.RLock()
	defer a.sceneLock.RUnlock()
	a.mu.Lock()
	r := &round{scene: a.sceneID, epoch: a.sceneEpoch, title: jsonx.String(a.panel["title"]), state: a.base}
	if jsonx.Bool(body["tune"]) {
		r.state = a.state
	}
	a.mu.Unlock()
	if scene != "" && r.scene != scene {
		return nil, errors.New("场景已切换，请重新打开")
	}
	// 首图和直接出图都取同一个快照。渲染首图不会改动原来的滑块。
	r.initial = r.state
	img, b64, err := a.render(r.initial, nil, M{"height": 1080, "samples": 64})
	if err != nil {
		return nil, err
	}
	r.preview = img
	// Codex 可以直接在聊天里显示这张图，用户不必先打开任何页面。
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return nil, errors.New("未能读取初版图片")
	}
	sum := sha256.Sum256(raw)
	previewPath := filepath.Join(a.root, "output", "tmp", fmt.Sprintf("review-%x.jpg", sum[:10]))
	if err := os.MkdirAll(filepath.Dir(previewPath), 0755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(previewPath, raw, 0644); err != nil {
		return nil, err
	}
	if err := rs.add(r); err != nil {
		return nil, err
	}
	path := "/codex"
	if jsonx.Bool(body["tune"]) {
		path += "/tune"
	}
	return M{"session": r.receiver, "path": path + "#" + r.page, "scene": r.scene, "title": r.title, "image": img["image"], "preview_path": previewPath, "seconds": img["total_seconds"]}, nil
}

func (r *round) status() M {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := M{"title": r.title, "scene": r.scene, "waiting": r.waiting, "busy": r.busy, "received": r.result != nil && len(r.queue) == 0, "action": r.result["action"], "failure": r.failure, "revision": r.revision, "pending": len(r.queue)}
	if r.submitted != nil {
		out["submitted"] = r.submitted
	}
	if r.jobID != 0 {
		out["job"] = r.jobID
	}
	for _, k := range []string{"path", "folder", "kind", "seconds"} {
		if v, ok := r.result[k]; ok {
			out[k] = v
		}
	}
	return out
}

// 长轮询不占用出图队列。超时只结束这一次请求，用户先点按钮也不会丢消息。
func (r *round) wait(ctx context.Context, d time.Duration, after int) (M, error) {
	r.mu.Lock()
	if r.waiting {
		r.mu.Unlock()
		return nil, errors.New("这一轮已经有一个 Codex 在等待")
	}
	if len(r.queue) == 0 && (r.revision > after || r.result["action"] == "cancelled") {
		r.mu.Unlock()
		return M{"action": "received"}, nil
	}
	r.waiting = true
	ready := r.ready
	r.mu.Unlock()
	defer func() { r.mu.Lock(); r.waiting = false; r.last = time.Now(); r.mu.Unlock() }()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return M{"action": "waiting"}, nil
	case <-ready:
		r.mu.Lock()
		defer r.mu.Unlock()
		if len(r.queue) == 0 {
			return M{"action": "received"}, nil
		}
		return r.queue[0], nil
	}
}

func (r *round) begin(version int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.busy || r.revision != version || r.result["action"] == "cancelled" {
		return errors.New("这一版已经提交，请等页面同步后再试")
	}
	if len(r.queue) >= 32 {
		return errors.New("等待接收的版本太多，请先回到 Codex 确认连接")
	}
	r.busy, r.failure = true, ""
	r.jobID = 0
	return nil
}

func (r *round) complete(result M, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.busy = false
	r.last = time.Now()
	if err != nil {
		r.failure = err.Error()
		return
	}
	r.revision++
	result["revision"] = r.revision
	r.result = result
	if len(r.queue) == 0 {
		close(r.ready)
	}
	r.queue = append(r.queue, result)
}

func receiverOnly(op string) bool {
	return op == "wait" || op == "ack" || op == "approve" || op == "inspect"
}

func (rs *rounds) api(ctx context.Context, op string, body M) (M, error) {
	if op == "open" {
		return rs.open(body)
	}
	owner := receiverOnly(op)
	key := jsonx.String(body["token"])
	if owner {
		key = jsonx.String(body["session"])
	}
	rs.mu.Lock()
	r := rs.byID[key]
	rs.mu.Unlock()
	if r == nil || (owner && key != r.receiver) || (!owner && key != r.page) {
		return nil, errors.New("本轮链接无效或已过期，请在原来的 Codex 对话里重新打开")
	}
	r.mu.Lock()
	r.last = time.Now()
	state, jobID := r.state, r.jobID
	r.mu.Unlock()
	switch op {
	case "wait":
		return r.wait(ctx, time.Duration(jsonx.Clamp(jsonx.FloatOr(body, "seconds", 40), 0, 45)*float64(time.Second)), jobID0(body["after"]))
	case "ack":
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.result == nil {
			return nil, errors.New("尚未提交")
		}
		if len(r.queue) == 0 || jobID0(r.queue[0]["revision"]) != jobID0(body["revision"]) {
			return M{"received": false}, nil
		}
		r.queue = r.queue[1:]
		if len(r.queue) == 0 {
			r.ready = make(chan struct{})
		}
		return M{"received": true}, nil
	case "status", "review":
		out := r.status()
		if op == "review" {
			out["image"] = r.preview["image"]
		}
		return out, nil
	case "cancel":
		if err := r.begin(jobID0(body["revision"])); err != nil {
			return nil, err
		}
		r.complete(M{"action": "cancelled", "text": "用户已结束本轮，无需修改或出图。"}, nil)
		return r.status(), nil
	}

	a := rs.app
	a.sceneLock.RLock()
	defer a.sceneLock.RUnlock()
	if a.sceneEpoch != r.epoch {
		return nil, errors.New("场景已经切换，请在 Codex 重新打开这一版")
	}
	panel, base, _ := a.current()
	// 从调参页退回初版时，“满意”只认用户此刻看到的那张图。
	if op == "revise" || (op == "final_start" && body["state"] == nil) {
		state = r.initial
	}
	if sent, ok := body["state"].(M); ok && !owner {
		if !jsonx.SameKeys(sent, base) {
			return nil, errors.New("这份参数和当前场景不匹配")
		}
		state = sent
	}
	switch op {
	case "inspect":
		text, _, err := tuning.Describe(panel, base, state, tuning.DescribeOptions{RefPaths: refPaths(r.scene, state)})
		return M{"state": state, "text": text, "status": r.status()}, err
	case "handoff", "revise":
		note := strings.TrimSpace(jsonx.String(body["note"]))
		if op == "revise" && note == "" {
			return nil, errors.New("请先写下想怎么改")
		}
		r.mu.Lock()
		prev, prevNote, prevKind := r.submitted, r.note, r.result["action"]
		r.mu.Unlock()
		if prevKind == "handoff" && jsonx.Equal(prev, state) && (note == "" || note == prevNote) {
			return nil, errors.New("这一版已经交过了，改动参数或补一句再提交。")
		}
		if op == "handoff" && note == "" && prev == nil && jsonx.Equal(state, base) {
			return nil, errors.New("还没做调整。满意可以直接出成品，也可以写一句想法。")
		}
		if err := r.begin(jobID0(body["revision"])); err != nil {
			return nil, err
		}
		// 文件全部落盘后才通知等待方。显示用的文件名不包含交接令牌。
		result, err := a.saveHandoff(state, note, jsonx.Array(body["poses"]), false, stamp()+"-"+newKey()[:8])
		if err != nil {
			r.complete(nil, err)
			return nil, err
		}
		result["action"], result["scene"] = op, r.scene
		result["path"] = filepath.Join(a.root, filepath.FromSlash(jsonx.String(result["folder"])))
		r.mu.Lock()
		r.state, r.submitted, r.note = state, state, note
		r.mu.Unlock()
		r.complete(result, nil)
		return r.status(), nil
	case "approve", "final_start":
		kind, spec := jsonx.String(body["kind"]), jsonx.Map(body["spec"])
		if op == "approve" {
			kind = "image"
			spec = M{"height": jsonx.FloatOr(body, "height", 1080), "samples": 256}
		}
		if err := r.begin(jobID0(body["revision"])); err != nil {
			return nil, err
		}
		job, err := a.startJob(state, kind, spec, jsonx.Array(body["poses"]), "-"+newKey()[:8], func(j *finalJob) {
			if j.status != "done" {
				msg := j.errText
				if msg == "" {
					msg = "已取消出图，可以继续调整"
				}
				r.complete(nil, errors.New(msg))
				return
			}
			r.complete(M{"action": "final", "scene": r.scene, "path": filepath.Join(a.root, filepath.FromSlash(j.file)), "spec": j.spec, "seconds": j.seconds, "kind": j.kind,
				"text": "用户选择直接出成品，已按确认的画面渲染完成。请展示成品，不要再修改或润色。"}, nil)
		})
		if err != nil {
			r.complete(nil, err)
			return nil, err
		}
		r.mu.Lock()
		r.state = state
		r.jobID = jobID0(job["id"])
		r.mu.Unlock()
		return job, nil
	case "final_status", "final_cancel", "final_file":
		if jobID == 0 || jobID0(body["job"]) != jobID {
			return nil, errors.New("该任务不属于这一轮")
		}
	case "load":
		body = M{}
	case "sync":
		if jsonx.Map(body["state"]) == nil {
			return nil, errors.New("同步时缺少面板状态")
		}
		text, _, err := tuning.Describe(panel, base, state, tuning.DescribeOptions{RefPaths: refPaths(r.scene, state)})
		if err != nil {
			return nil, err
		}
		r.mu.Lock()
		if !r.busy {
			r.state = state
		}
		r.mu.Unlock()
		return M{"context": "本轮调整\n" + text}, nil
	case "render":
		body["peek"] = true // 预览不能覆盖别的对话（也不改变默认清晰度）
	case "scene", "pick", "frames", "attach", "ref":
	default:
		return nil, fmt.Errorf("%w：%s", errNoSuchOp, op)
	}
	out, err := a.API(op, body)
	got := jsonx.Map(out)
	if err == nil && op == "load" {
		got["state"], got["scenes"] = state, []any{}
		if jsonx.Equal(r.initial, base) {
			got["first"] = r.preview
		}
	}
	return got, err
}
