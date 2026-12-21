package server

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
)

// 正在出或刚出完的成品。一次只出一个。
type finalJob struct {
	id           int
	kind         string // image / video
	status       string // running / done / cancelled / error
	name         string
	done, total  int
	started      time.Time
	spec         M
	cancel       bool
	view         string // 最新一帧的小图，给面板看进度
	viewNo       int
	file         string
	bytes        int64
	errText      string
	seconds      any
	frameSeconds []float64
}

// ---------- 直接出成品：面板里能预览的改动，不经过 AI，按成品规格出图或出运镜视频 ----------
// 出图慢（一段视频要几分钟），所以放到后台做，面板隔一会儿来问一次进度。

func tidyFinal(spec M) M {
	pick := func(key string, def, lo, hi float64) int {
		v, ok := jsonx.ParseNumber(spec[key])
		if !ok {
			v = def
		}
		return int(jsonx.Clamp(math.Trunc(v), lo, hi))
	}
	height := pick("height", 1080, 240, 2160) / 2 * 2
	width := jsonx.EvenInt(float64(height)*finalRes[0]/finalRes[1]/2.0) * 2
	return M{"width": width, "height": height, "samples": pick("samples", 128, 4, 1024), "fps": pick("fps", 24, 8, 30)}
}

func (a *App) finalStart(state M, kind string, spec M, poses []any) (M, error) {
	return a.startJob(state, kind, spec, poses, "", nil)
}

func (a *App) startJob(state M, kind string, spec M, poses []any, suffix string, finish func(*finalJob)) (M, error) {
	a.mu.Lock()
	if a.job != nil && a.job.status == "running" {
		a.mu.Unlock()
		return nil, errors.New("上一个成品还在出，等它出完或者先取消。")
	}
	if kind == "video" {
		if len(poses) < 2 || len(poses) > 900 {
			a.mu.Unlock()
			return nil, errors.New("出视频需要先设运镜（2 到 900 帧）")
		}
	} else if kind != "image" {
		a.mu.Unlock()
		return nil, fmt.Errorf("不认识的成品类型：%s", kind)
	}
	a.jobSeq++
	job := &finalJob{id: a.jobSeq, kind: kind, status: "running", total: 1, started: time.Now(), spec: tidyFinal(spec),
		name: fmt.Sprintf("%s-%s%s", a.sceneID, stamp(), suffix)}
	if kind == "video" {
		job.total = len(poses)
	}
	a.job = job
	panel := a.panel
	a.mu.Unlock()
	go func() {
		a.finalRun(job, panel, jsonx.Clone(state).(M), poses)
		if finish != nil {
			finish(job)
		}
	}()
	return a.finalStatus(job.id, 0)
}

func (a *App) finalRun(job *finalJob, panel, state M, poses []any) {
	fail := func(err error) {
		a.mu.Lock()
		job.errText, job.status = err.Error(), "error"
		a.mu.Unlock()
	}
	cancelled := func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		if job.cancel {
			job.status = "cancelled"
		}
		return job.cancel
	}
	q, name := job.spec, job.name
	values, err := tuning.Resolve(panel, state)
	if err != nil {
		fail(err)
		return
	}
	stage := jsonx.Map(state[tuning.StageKey])
	request := func(extra M) M {
		msg := M{"cmd": "final", "values": values, "width": q["width"], "height": q["height"], "samples": q["samples"], "view_height": 720}
		for k, v := range extra {
			msg[k] = v
		}
		return msg
	}
	if err := os.MkdirAll(filepath.Join(a.root, "output", "final"), 0o755); err != nil {
		fail(err)
		return
	}
	keep := func(rel, b64 string) error {
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return errors.New("渲染机传回来的文件读不出来")
		}
		if err := os.WriteFile(filepath.Join(a.root, filepath.FromSlash(rel)), raw, 0o644); err != nil {
			return err
		}
		a.mu.Lock()
		job.file, job.bytes = rel, int64(len(raw))
		a.mu.Unlock()
		return nil
	}
	const long = 3600 * time.Second

	if job.kind == "image" {
		rel := fmt.Sprintf("output/final/%s.png", name)
		r, err := a.worker.Call(request(M{"stage": stage, "out": rel, "want_file": true}), long)
		if err == nil {
			err = keep(rel, jsonx.String(r["file_b64"]))
		}
		if err != nil {
			fail(err)
			return
		}
		a.mu.Lock()
		job.view, job.viewNo, job.done = "data:image/jpeg;base64,"+jsonx.String(r["view_b64"]), 1, 1
		a.mu.Unlock()
	} else {
		for i, pose := range poses {
			if cancelled() {
				return
			}
			t0 := time.Now()
			shot := M{}
			for k, v := range stage {
				shot[k] = v
			}
			shot["camera"] = pose
			r, err := a.worker.Call(request(M{"stage": shot, "out": fmt.Sprintf("output/final/%s/frames/%04d.jpg", name, i+1)}), long)
			if err != nil {
				fail(err)
				return
			}
			a.mu.Lock()
			job.frameSeconds = append(job.frameSeconds, time.Since(t0).Seconds())
			if len(job.frameSeconds) > 12 {
				job.frameSeconds = job.frameSeconds[len(job.frameSeconds)-12:]
			}
			job.view, job.viewNo, job.done = "data:image/jpeg;base64,"+jsonx.String(r["view_b64"]), i+1, i+1
			a.mu.Unlock()
		}
		if cancelled() {
			return
		}
		rel := fmt.Sprintf("output/final/%s.mp4", name)
		r, err := a.worker.Call(M{"cmd": "encode", "frames": fmt.Sprintf("output/final/%s/frames", name), "fps": q["fps"],
			"out": fmt.Sprintf("output/final/%s/%s.mp4", name, name), "want_file": true}, long)
		if err == nil {
			err = keep(rel, jsonx.String(r["file_b64"]))
		}
		if err != nil {
			fail(err)
			return
		}
	}
	a.mu.Lock()
	job.seconds = jsonx.RoundTo(time.Since(job.started).Seconds(), 1)
	job.status = "done"
	what := "成品图"
	if job.kind == "video" {
		what = fmt.Sprintf("运镜视频（%d 帧，%d 帧/秒）", job.total, q["fps"])
	}
	a.finals = append(a.finals, fmt.Sprintf("%s %s，%d×%d，%d 采样", what, job.file, q["width"], q["height"], q["samples"]))
	if len(a.finals) > 5 {
		a.finals = a.finals[len(a.finals)-5:]
	}
	a.mu.Unlock()
}

func jobID(v any) int {
	if f, ok := jsonx.Number(v); ok {
		return int(f)
	}
	return -1
}

func (a *App) finalStatus(id, have int) (M, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	job := a.job
	if job == nil || job.id != id {
		return nil, errors.New("这个成品任务已经不在了（服务可能重启过）")
	}
	out := M{"id": job.id, "kind": job.kind, "status": job.status, "done": job.done, "total": job.total, "file": nil,
		"bytes": job.bytes, "error": nil, "seconds": job.seconds, "spec": job.spec, "view_no": job.viewNo,
		"elapsed": jsonx.RoundTo(time.Since(job.started).Seconds(), 1), "left": nil, "where": a.where, "path": nil, "remote": nil}
	if job.errText != "" {
		out["error"] = job.errText
	}
	if job.file != "" {
		out["file"], out["path"] = job.file, filepath.Join(a.root, filepath.FromSlash(job.file))
	}
	if job.kind == "video" {
		out["remote"] = "output/final/" + job.name
	}
	if job.status == "running" && len(job.frameSeconds) > 0 {
		sum := 0.0
		for _, s := range job.frameSeconds {
			sum += s
		}
		out["left"] = jsonx.EvenInt(sum/float64(len(job.frameSeconds))*float64(job.total-job.done) + 2)
	}
	if job.view != "" && job.viewNo != have {
		out["view"] = job.view
	}
	if job.status == "done" {
		text, err := a.contextLocked()
		if err != nil {
			return nil, err
		}
		out["context"] = text
	}
	return out, nil
}

// finalFile：把出好的视频交给面板播。太大的不传，面板只显示存在哪。
func (a *App) finalFile(id int) (M, error) {
	a.mu.Lock()
	job := a.job
	if job == nil || job.id != id || job.status != "done" || job.kind != "video" {
		a.mu.Unlock()
		return nil, errors.New("没有可以播放的成品视频")
	}
	file, size := job.file, job.bytes
	a.mu.Unlock()
	if size > 12*1024*1024 {
		return M{"too_big": true, "bytes": size}, nil
	}
	raw, err := os.ReadFile(filepath.Join(a.root, filepath.FromSlash(file)))
	if err != nil {
		return nil, err
	}
	return M{"video": "data:video/mp4;base64," + base64.StdEncoding.EncodeToString(raw)}, nil
}
