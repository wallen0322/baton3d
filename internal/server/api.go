package server

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
)

// API dispatches operations shared by the browser and MCP clients.
func (a *App) API(name string, body M) (any, error) {
	a.mu.Lock()
	current := a.sceneID
	a.mu.Unlock()
	requested := current
	if scene := jsonx.String(body["scene"]); name == "load" && scene != "" {
		requested = scene
	}
	if requested == "" {
		// A new checkout may be running before the agent creates the first scene.
		requested = FirstScene(a.root)
		if requested == "" {
			guide := filepath.Join(a.home, "scenes", "README.md")
			message := fmt.Sprintf("工作区 %s 还没有场景。请按 %s 在工作区 scenes/<id>/ 下创建 .blend 工程和 panel.json。", a.root, guide)
			if name == "load" || name == "get_state" {
				return M{"empty": true, "scenes": []any{}, "workspace": a.root, "guide": guide, "text": message}, nil
			}
			return nil, errors.New(message)
		}
	}
	if requested != current {
		if err := a.use(requested); err != nil {
			return nil, err
		}
	}
	if err := a.CheckPanel(); err != nil {
		return nil, err
	}

	a.mu.Lock()
	if name == "stats" {
		out := M{}
		for k, c := range a.calls {
			out[k] = M{"count": c.count, "seconds_ago": jsonx.RoundTo(time.Since(c.last).Seconds(), 1)}
		}
		a.mu.Unlock()
		return out, nil
	}
	a.calls[name] = callStat{a.calls[name].count + 1, time.Now()}
	panel, base, state := a.panel, a.base, a.state
	a.mu.Unlock()

	sent, hasState := body["state"].(M)
	if hasState && !jsonx.SameKeys(sent, base) {
		// 成品换过一版后，对话里更早的面板还开着，它发来的是上一版的控件
		return nil, fmt.Errorf("这张面板是上一版成品的，现在已经换成“%s”。请用对话里最新的那张面板。", jsonx.String(panel["title"]))
	}
	given := state // 请求里带了状态就用它的，没带用面板现在的
	if len(sent) > 0 {
		given = sent
	}
	needState := func() error {
		if !hasState {
			return errors.New("这个请求少了面板状态（state）")
		}
		return nil
	}

	switch name {
	case "load":
		a.mu.Lock()
		defer a.mu.Unlock()
		worker := a.worker.Status()
		worker["where"] = a.where
		return M{"panel": a.panel, "base": a.base, "state": a.state, "version": a.version, "scene": a.sceneID,
			"scenes": listScenes(a.root), "presets": presets(a.panel), "quality": a.savedQuality(),
			"worker": worker, "problems": a.problems}, nil
	case "scene":
		return a.sceneInfo(sent)
	case "pick":
		return a.pick(given, body["x"], body["y"])
	case "frames":
		return a.frames(given, jsonx.Array(body["poses"]))
	case "render":
		zoom, peek := jsonx.Truthy(body["zoom"]), jsonx.Truthy(body["peek"])
		if !zoom && !peek { // 看局部、看某个机位的真图，都不算“面板调到哪了”
			a.remember(given)
		}
		var quality M
		if !zoom {
			quality = tidyQuality(body["quality"])
		}
		if quality != nil && !peek && jsonx.Truthy(body["keep_quality"]) {
			a.saveQuality(quality) // 自己点“渲染”时用的清晰度才记下来
		}
		out, _, err := a.render(given, body["zoom"], quality)
		if err != nil {
			return nil, err
		}
		if out["context"], err = a.contextText(); err != nil {
			return nil, err
		}
		return out, nil
	case "final_start":
		a.remember(given)
		return a.finalStart(given, jsonx.String(body["kind"]), jsonx.Map(body["spec"]), jsonx.Array(body["poses"]))
	case "final_status":
		return a.finalStatus(jobID(body["job"]), jobID0(body["have"]))
	case "final_cancel":
		a.mu.Lock()
		if a.job != nil && a.job.id == jobID(body["job"]) {
			a.job.cancel = true
		}
		a.mu.Unlock()
		return a.finalStatus(jobID(body["job"]), jobID0(body["have"]))
	case "final_file":
		return a.finalFile(jobID(body["job"]))
	case "attach":
		return a.attach(jsonx.String(body["image"]))
	case "ref":
		return a.refImage(jsonx.String(body["ref"]))
	case "sync":
		if err := needState(); err != nil {
			return nil, err
		}
		a.remember(sent)
		a.mu.Lock()
		defer a.mu.Unlock()
		text, err := a.contextLocked()
		return M{"version": a.version, "context": text}, err
	case "handoff":
		if err := needState(); err != nil {
			return nil, err
		}
		a.remember(sent)
		var poses []any
		if p, ok := body["poses"].([]any); ok {
			poses = p
		}
		return a.handoff(sent, strings.TrimSpace(jsonx.String(body["note"])), poses, jsonx.Truthy(body["brief"]))
	case "get_state":
		a.mu.Lock()
		defer a.mu.Unlock()
		text, summary, err := tuning.Describe(a.panel, a.base, a.state, tuning.DescribeOptions{Scene: a.scene, RefPaths: refPaths(a.sceneID, a.state), Head: true, Rules: true})
		return M{"state": a.state, "base": a.base, "version": a.version, "summary": summary, "text": text}, err
	case "set_state":
		applied, err := a.setState(jsonx.Map(body["changes"]))
		if err != nil {
			return nil, err
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		text, err := a.contextLocked()
		return M{"state": a.state, "version": a.version, "applied": applied, "context": text}, err
	}
	return nil, fmt.Errorf("%w：%s", errNoSuchOp, name)
}

func jobID0(v any) int {
	if f, ok := jsonx.Number(v); ok {
		return int(f)
	}
	return 0
}
