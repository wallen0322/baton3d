package server

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
)

// ---------- 标记的参考图：存在本机 output/refs/<场景>/，状态里只记文件名 ----------

var refName = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9]{1,4}\.(jpg|png|webp)$`)

var refKinds = []struct{ magic, ext, mime string }{
	{"\xff\xd8\xff", "jpg", "image/jpeg"}, {"\x89PNG\r\n\x1a\n", "png", "image/png"}, {"RIFF", "webp", "image/webp"},
}

func stamp() string { return time.Now().Format("20060102-150405") }

func (a *App) refsDir(scene string) string { return filepath.Join(a.root, "output", "refs", scene) }

func refPaths(scene string, state M) map[string]string {
	out := map[string]string{}
	for _, p := range jsonx.Array(jsonx.Map(state[tuning.StageKey])["pins"]) {
		if name := jsonx.String(jsonx.Map(p)["ref"]); name != "" {
			out[name] = fmt.Sprintf("output/refs/%s/%s", scene, name)
		}
	}
	return out
}

func (a *App) attach(dataURL string) (M, error) {
	head, b64, _ := strings.Cut(dataURL, ",")
	if !strings.HasPrefix(head, "data:image/") || !strings.Contains(head, ";base64") {
		return nil, errors.New("参考图需要是一张图片")
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, errors.New("参考图需要是一张图片")
	}
	if len(raw) > 6*1024*1024 {
		return nil, errors.New("参考图太大了，请换一张小一点的")
	}
	ext := ""
	for _, k := range refKinds {
		if strings.HasPrefix(string(raw[:min(len(raw), 16)]), k.magic) {
			ext = k.ext
			break
		}
	}
	if ext == "" || (ext == "webp" && (len(raw) < 12 || string(raw[8:12]) != "WEBP")) {
		return nil, errors.New("只支持 JPG、PNG、WebP 图片")
	}
	a.mu.Lock()
	scene := a.sceneID
	a.mu.Unlock()
	dir := a.refsDir(scene)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	now, n := stamp(), 1
	name := fmt.Sprintf("%s-%d.%s", now, n, ext)
	for {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			break
		}
		n++
		name = fmt.Sprintf("%s-%d.%s", now, n, ext)
	}
	if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
		return nil, err
	}
	return M{"ref": name, "path": fmt.Sprintf("output/refs/%s/%s", scene, name)}, nil
}

func (a *App) refImage(name string) (M, error) {
	if !refName.MatchString(name) {
		return nil, errors.New("没有这张参考图")
	}
	a.mu.Lock()
	scene := a.sceneID
	a.mu.Unlock()
	raw, err := os.ReadFile(filepath.Join(a.refsDir(scene), name))
	if err != nil {
		return nil, fmt.Errorf("这张参考图已经不在了：%s", name)
	}
	mime := map[string]string{"jpg": "image/jpeg", "png": "image/png", "webp": "image/webp"}[name[strings.LastIndex(name, ".")+1:]]
	return M{"image": fmt.Sprintf("data:%s;base64,%s", mime, base64.StdEncoding.EncodeToString(raw))}, nil
}

// handoff：整理要交给 AI 的话，连同预览图、全部数值、工程副本一起存成一个文件夹。这个文件夹就是一次交接的全部材料。
func (a *App) handoff(state M, note string, poses []any, brief bool) (M, error) {
	return a.saveHandoff(state, note, poses, brief, stamp())
}

func (a *App) saveHandoff(state M, note string, poses []any, brief bool, name string) (M, error) {
	a.mu.Lock()
	panel, base, scene := a.panel, a.base, a.sceneID
	a.mu.Unlock()
	rel := "output/handoff/" + name
	folder := filepath.Join(a.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, err
	}
	// 标记带的参考图抄一份进来
	copies, extra := map[string]string{}, ""
	for i, p := range jsonx.Array(jsonx.Map(state[tuning.StageKey])["pins"]) {
		name := jsonx.String(jsonx.Map(p)["ref"])
		if name == "" || !refName.MatchString(name) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(a.refsDir(scene), name))
		if err != nil {
			continue
		}
		copies[name] = fmt.Sprintf("%s/pin%d_ref.%s", rel, i+1, name[strings.LastIndex(name, ".")+1:])
		if err := os.WriteFile(filepath.Join(a.root, filepath.FromSlash(copies[name])), raw, 0o644); err != nil {
			return nil, err
		}
		extra += fmt.Sprintf("\n- 标记 %d 的参考图 %s（在本机）", i+1, copies[name])
	}
	info, err := a.sceneInfo(nil)
	if err != nil {
		return nil, err
	}
	text, summary, err := tuning.Describe(panel, base, state, tuning.DescribeOptions{Note: note, Scene: info, RefPaths: copies, Head: true, Rules: !brief})
	if err != nil {
		return nil, err
	}
	_, b64, err := a.render(state, nil, nil) // 重新出一张，保证随附的预览图和回传的状态是同一组参数
	if err != nil {
		return nil, err
	}
	preview, _ := base64.StdEncoding.DecodeString(b64)
	if err := os.WriteFile(filepath.Join(folder, "preview.jpg"), preview, 0o644); err != nil {
		return nil, err
	}
	values, err := tuning.Resolve(panel, state)
	if err != nil {
		return nil, err
	}
	if poses == nil {
		poses = []any{}
	}
	if _, err := a.worker.Call(M{"cmd": "save", "values": values, "stage": state[tuning.StageKey], "poses": poses,
		"out": rel + "/scene_user.blend"}, 120*time.Second); err != nil {
		return nil, err
	}
	// 随附的材料压成一行；参考图各占一行（要模型逐张打开看）
	text += fmt.Sprintf("\n\n材料：%s/（preview.jpg 预览、state.json 全部数值；工程 scene_user.blend 在渲染机同一路径，%s）", rel, a.where) + extra
	record := M{"scene_id": panel["scene_id"], "blend": panel["blend"], "status": "direction_confirmed_not_final",
		"base_state": base, "state": state, "summary": summary, "values": values}
	if err := os.WriteFile(filepath.Join(folder, "state.json"), jsonx.Indent(record), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(folder, "feedback.md"), []byte(text+"\n"), 0o644); err != nil {
		return nil, err
	}
	return M{"text": text, "folder": rel}, nil
}
