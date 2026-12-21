package server

import (
	"errors"
	"fmt"
	"math"
	"time"

	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
)

// sceneInfo：成品的机位、可摆放的东西、白模网格。带 state 时白模按这组参数取（颜色、文字、道具显隐会影响形状）。
func (a *App) sceneInfo(state M) (M, error) {
	a.mu.Lock()
	panel, id := a.panel, a.sceneID
	a.mu.Unlock()
	var values tuning.Values
	if len(state) > 0 {
		var err error
		if values, err = tuning.Resolve(panel, state); err != nil {
			return nil, err
		}
	}
	key := values.CacheKey()
	a.mu.Lock()
	if a.scene != nil && a.sceneKey == key {
		defer a.mu.Unlock()
		return a.scene, nil
	}
	a.mu.Unlock()
	got, err := a.worker.Call(M{"cmd": "scene", "values": values}, 120*time.Second)
	if err != nil {
		return nil, err
	}
	delete(got, "id")
	delete(got, "ok")
	a.mu.Lock()
	if a.sceneID == id {
		a.scene, a.sceneKey = got, key
	}
	a.mu.Unlock()
	return got, nil
}

func numbers(v any) ([]float64, bool) {
	one := func(x any) (float64, bool) {
		if b, ok := x.(bool); ok {
			if b {
				return 1, true
			}
			return 0, true
		}
		return jsonx.Number(x)
	}
	if list, ok := v.([]any); ok {
		out := []float64{}
		for _, x := range list {
			f, ok := one(x)
			if !ok {
				return nil, false
			}
			out = append(out, f)
		}
		return out, true
	}
	f, ok := one(v)
	return []float64{f}, ok
}

// checkPanel：每个场景核对一次。面板里的路径都能解析，且面板默认值就是工程现在的样子。
func (a *App) CheckPanel() error {
	a.checkMu.Lock()
	defer a.checkMu.Unlock()
	a.mu.Lock()
	if a.checked {
		a.mu.Unlock()
		return nil
	}
	panel, base, epoch := a.panel, a.base, a.sceneEpoch
	a.mu.Unlock()

	want, err := tuning.Resolve(panel, base)
	if err != nil {
		return err
	}
	got, err := a.worker.Call(M{"cmd": "probe", "paths": want.SortedPaths()}, 120*time.Second)
	if err != nil {
		return err
	}
	problems := []any{}
	errs, values := jsonx.Map(got["errors"]), jsonx.Map(got["values"])
	for _, path := range jsonx.SortedKeys(errs) {
		problems = append(problems, fmt.Sprintf("路径无法解析：%s（%s）", path, jsonx.String(errs[path])))
	}
	for _, path := range jsonx.SortedKeys(values) {
		value, wanted := values[path], want.Get(path)
		_, s1 := value.(string)
		_, s2 := wanted.(string)
		if s1 || s2 {
			if !jsonx.Equal(value, wanted) {
				problems = append(problems, "工程里的文字和面板默认值不一致："+path)
			}
			continue
		}
		x, _ := numbers(value)
		y, _ := numbers(wanted)
		for i := 0; i < len(x) && i < len(y); i++ {
			if math.Abs(x[i]-y[i]) > 1e-3 {
				problems = append(problems, "工程里的值和面板默认值不一致："+path)
				break
			}
		}
	}
	a.mu.Lock()
	if a.sceneEpoch == epoch {
		a.problems = problems
		a.checked = true
	}
	a.mu.Unlock()
	return nil
}

func (a *App) pick(state M, x, y any) (M, error) {
	fx, ok1 := jsonx.ParseNumber(x)
	fy, ok2 := jsonx.ParseNumber(y)
	if !ok1 || !ok2 {
		return nil, errors.New("点的位置不对")
	}
	r, err := a.worker.Call(M{"cmd": "pick", "stage": state[tuning.StageKey], "x": fx, "y": fy}, 120*time.Second)
	if err != nil {
		return nil, err
	}
	return M{"hit": r["hit"], "object": r["object"], "thing": r["thing"], "point": r["point"]}, nil
}
