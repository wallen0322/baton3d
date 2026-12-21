package server

import (
	"fmt"
	"sort"
	"strings"

	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
)

func (a *App) remember(state M) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !jsonx.Equal(state, a.state) {
		a.state = jsonx.Clone(state).(M)
		a.version++
	}
}

// setState：模型用来“替用户动滑块”。只能改面板上已有的、可预览的项。
func (a *App) setState(changes M) ([]any, error) {
	panel, _, state := a.current()
	controls, ids := map[string]M{}, []string{}
	for _, c := range tuning.Controls(panel) {
		if tuning.IsLive(jsonx.String(c["type"])) {
			controls[jsonx.String(c["id"])] = c
			ids = append(ids, jsonx.String(c["id"]))
		}
	}
	next := M{}
	for k, v := range state {
		next[k] = v
	}
	wanted := jsonx.SortedKeys(changes)
	sort.SliceStable(wanted, func(i, j int) bool { return indexOf(ids, wanted[i]) < indexOf(ids, wanted[j]) })
	applied := []any{}
	for _, id := range wanted {
		c, value := controls[id], changes[id]
		if c == nil {
			return nil, fmt.Errorf("没有这个可调项：%s。可用的有：%s", id, strings.Join(ids, "、"))
		}
		switch jsonx.String(c["type"]) {
		case "slider":
			f, ok := jsonx.ParseNumber(value)
			if !ok {
				return nil, fmt.Errorf("%s 是滑块，要给 0~100 的数", id)
			}
			value = float64(jsonx.EvenInt(jsonx.Clamp(f, 0, 100)))
		case "text":
			limit := 40
			if n, ok := jsonx.Number(c["max"]); ok {
				limit = int(n)
			}
			text := []rune(tuning.Text(value))
			if len(text) > limit {
				text = text[:limit]
			}
			value = string(text)
		default:
			known, options := map[string]string{}, []string{}
			for _, o := range jsonx.Array(c["options"]) {
				oid := jsonx.String(jsonx.Map(o)["id"])
				known[oid] = oid
				options = append(options, oid)
			}
			for _, o := range jsonx.Array(c["options"]) {
				known[jsonx.String(jsonx.Map(o)["label"])] = jsonx.String(jsonx.Map(o)["id"])
			}
			if tuning.IsCustomColour(c, value) {
				known[jsonx.String(value)] = strings.ToLower(jsonx.String(value))
			}
			got, ok := known[jsonx.String(value)]
			if _, isText := value.(string); !ok || !isText {
				return nil, fmt.Errorf("%s 没有选项 %v。可选：%s", id, value, strings.Join(options, "、"))
			}
			value = got
		}
		if !jsonx.Equal(next[id], value) {
			applied = append(applied, id)
		}
		next[id] = value
	}
	a.remember(next)
	return applied, nil
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return len(list)
}

// contextLocked：给模型看的简短现状，每次渲染后同步一次。调用前要拿着 a.mu。
func (a *App) contextLocked() (string, error) {
	text, _, err := tuning.Describe(a.panel, a.base, a.state, tuning.DescribeOptions{Scene: a.scene, RefPaths: refPaths(a.sceneID, a.state)})
	if err != nil {
		return "", err
	}
	if len(a.finals) > 0 {
		text += "\n\n用户没有经过你、直接在面板里出过的成品（在本机）：\n- " + strings.Join(a.finals, "\n- ")
	}
	return "调节面板当前状态（用户可能还在调，没点“调好了，按这个改”之前不算确认）：\n" + text, nil
}

func (a *App) contextText() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.contextLocked()
}
