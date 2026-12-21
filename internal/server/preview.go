package server

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"time"

	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
)

// ---------- 预览清晰度：几档现成的，也可以自定义。选了哪档记在本机，下次打开还是它 ----------

var qualities = []any{
	M{"id": "480p", "label": "480p", "height": 480, "samples": 32},
	M{"id": "720p", "label": "720p", "height": 720, "samples": 48},
	M{"id": "1080p", "label": "1080p", "height": 1080, "samples": 64},
	M{"id": "4k", "label": "4K", "height": 2160, "samples": 96},
}

func tidyQuality(q any) M {
	m := jsonx.Map(q)
	height, ok1 := jsonx.ParseNumber(m["height"])
	samples, ok2 := jsonx.ParseNumber(m["samples"])
	if !ok1 || !ok2 {
		return nil
	}
	return M{"height": int(jsonx.Clamp(height, 240, 2160)), "samples": int(jsonx.Clamp(samples, 4, 512))}
}

// presets：面板定义里写了 preview_presets 就用它的（场景轻重、机器强弱不同时可以自己配），没写用上面这几档。
func presets(panel M) any {
	if jsonx.Truthy(panel["preview_presets"]) {
		return panel["preview_presets"]
	}
	return qualities
}

func (a *App) prefsPath() string { return filepath.Join(a.root, "output", "prefs.json") }

func (a *App) savedQuality() M {
	raw, err := os.ReadFile(a.prefsPath())
	if err != nil {
		return nil
	}
	prefs, err := jsonx.Decode(raw)
	if err != nil {
		return nil
	}
	return tidyQuality(jsonx.Map(prefs)["quality"])
}

func (a *App) saveQuality(quality M) {
	if jsonx.Equal(quality, a.savedQuality()) {
		return
	}
	os.MkdirAll(filepath.Dir(a.prefsPath()), 0o755)
	os.WriteFile(a.prefsPath(), jsonx.Encode(M{"quality": quality}), 0o644)
}

func (a *App) render(state M, zoom any, quality M) (M, string, error) {
	t0 := time.Now()
	panel, _, _ := a.current()
	values, err := tuning.Resolve(panel, state)
	if err != nil {
		return nil, "", err
	}
	msg := M{"cmd": "render", "values": values, "stage": state[tuning.StageKey]}
	var crop any
	if z := jsonx.Array(zoom); len(z) >= 2 {
		size := jsonx.Array(jsonx.Map(panel["zoom"])["size"])
		if len(size) < 2 {
			return nil, "", errors.New("这个场景的面板定义里没有写看局部的大小（zoom.size）")
		}
		zw, zh := jsonx.Float(size[0])/finalRes[0], jsonx.Float(size[1])/finalRes[1]
		x := math.Min(math.Max(jsonx.Float(z[0])-zw/2, 0), 1-zw)
		y := math.Min(math.Max(jsonx.Float(z[1])-zh/2, 0), 1-zh)
		crop = []any{jsonx.RoundTo(x, 4), jsonx.RoundTo(y, 4), jsonx.RoundTo(zw, 4), jsonx.RoundTo(zh, 4)}
		msg["crop"], msg["samples"] = crop, jsonx.Map(panel["zoom"])["samples"]
	} else if quality != nil {
		msg["scale"], msg["samples"] = float64(quality["height"].(int))/finalRes[1], quality["samples"]
	} else {
		msg["scale"], msg["samples"] = jsonx.Map(panel["preview"])["scale"], jsonx.Map(panel["preview"])["samples"]
	}
	r, err := a.worker.Call(msg, 120*time.Second)
	if err != nil {
		return nil, "", err
	}
	b64 := jsonx.String(r["image_b64"])
	return M{"image": "data:image/jpeg;base64," + b64, "crop": crop,
		"hidden":         tuning.HiddenThings(panel, values, jsonx.Map(state[tuning.StageKey])),
		"render_seconds": r["render_seconds"], "total_seconds": jsonx.RoundTo(time.Since(t0).Seconds(), 3)}, b64, nil
}

// frames：运镜小样。每个机位出一张小图，页面连起来播。
func (a *App) frames(state M, poses []any) (M, error) {
	t0 := time.Now()
	if len(poses) < 2 || len(poses) > 120 {
		return nil, errors.New("运镜小样需要 2 到 120 个机位")
	}
	panel, _, _ := a.current()
	values, err := tuning.Resolve(panel, state)
	if err != nil {
		return nil, err
	}
	r, err := a.worker.Call(M{"cmd": "frames", "values": values, "stage": state[tuning.StageKey], "poses": poses,
		"scale": 0.25, "samples": 12}, 900*time.Second)
	if err != nil {
		return nil, err
	}
	frames := []any{}
	for _, f := range jsonx.Array(r["frames"]) {
		frames = append(frames, "data:image/jpeg;base64,"+jsonx.String(f))
	}
	return M{"frames": frames, "total_seconds": jsonx.RoundTo(time.Since(t0).Seconds(), 2)}, nil
}
