// Package tuning maps a panel contract to Blender properties and a human-readable handoff.
package tuning

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"baton3d/internal/jsonx"
)

type M = jsonx.Object

const StageKey = "_stage"

var liveTypes = map[string]bool{"slider": true, "choice": true, "swatches": true, "text": true}

var easeNames = map[string]string{"linear": "匀速", "inout": "缓入缓出", "out": "先快后慢", "in": "先慢后快"}

// ---------- 状态和属性值 ----------

func Controls(panel M) []M {
	out := []M{}
	for _, c := range jsonx.Array(panel["controls"]) {
		out = append(out, jsonx.Map(c))
	}
	return out
}

func defaultStage() M {
	return M{"camera": nil, "things": M{}, "light_turn": 0.0, "pins": []any{}, "shots": nil}
}

func DefaultState(panel M) M {
	state := M{}
	for _, c := range Controls(panel) {
		if jsonx.String(c["type"]) == "request" {
			state[jsonx.String(c["id"])] = []any{}
		} else {
			state[jsonx.String(c["id"])] = jsonx.Clone(c["default"])
		}
	}
	state[StageKey] = defaultStage()
	return state
}

// mix：a + (b-a)*t。乘完先落成一个 float64 再加，不让编译器把乘和加并成一步（并了以后末位会和别处算的不一样）。
func mix(a, b, t float64) float64 {
	step := float64((b - a) * t)
	return a + step
}

func lerp(a, b any, t float64) any {
	if la, ok := a.([]any); ok {
		lb := jsonx.Array(b)
		out := []any{}
		for i := 0; i < len(la) && i < len(lb); i++ {
			out = append(out, mix(jsonx.Float(la[i]), jsonx.Float(lb[i]), t))
		}
		return out
	}
	return mix(jsonx.Float(a), jsonx.Float(b), t)
}

func option(control M, id any) (M, error) {
	if name, ok := id.(string); ok {
		for _, o := range jsonx.Array(control["options"]) {
			if jsonx.String(jsonx.Map(o)["id"]) == name {
				return jsonx.Map(o), nil
			}
		}
	}
	return nil, fmt.Errorf("控件 %v 没有选项 %v", control["id"], id)
}

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func isColour(v any) bool {
	list, ok := v.([]any)
	if !ok || (len(list) != 3 && len(list) != 4) {
		return false
	}
	for _, x := range list {
		if !jsonx.IsNumber(x) {
			return false
		}
	}
	return true
}

// ColourPaths：这个色块控件能不能让用户自己取色。每个选项都只是把同一个“颜色”属性设成某个颜色时才行，返回这个属性路径。
// 一个选项同时改几样东西的，不知道自定义色该给谁，所以不行。
func ColourPaths(control M) []string {
	if jsonx.String(control["type"]) != "swatches" {
		return nil
	}
	if custom, ok := control["custom"].(bool); ok && !custom {
		return nil
	}
	var keys []string
	for i, o := range jsonx.Array(control["options"]) {
		set := jsonx.Map(jsonx.Map(o)["set"])
		var ks []string
		for _, k := range jsonx.SortedKeys(set) {
			if isColour(set[k]) {
				ks = append(ks, k)
			}
		}
		if len(ks) != 1 || len(set) != 1 || (i > 0 && ks[0] != keys[0]) {
			return nil
		}
		keys = ks
	}
	return keys
}

func IsCustomColour(control M, value any) bool {
	s, ok := value.(string)
	return ok && hexColour.MatchString(s) && len(ColourPaths(control)) > 0
}

// hexToLinear：屏幕上取的颜色（sRGB）换成渲染器里的线性值。
func hexToLinear(value string, size int) []any {
	out := []any{}
	for _, i := range []int{1, 3, 5} {
		n, _ := strconv.ParseInt(value[i:i+2], 16, 32)
		c := float64(n) / 255.0
		if c <= 0.04045 {
			c = c / 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		out = append(out, jsonx.RoundTo(c, 4))
	}
	if size == 4 {
		out = append(out, 1.0)
	}
	return out
}

func choiceLabel(control M, value any) (string, error) {
	if IsCustomColour(control, value) {
		return "自定义色 " + strings.ToUpper(jsonx.String(value)), nil
	}
	o, err := option(control, value)
	if err != nil {
		return "", err
	}
	return jsonx.String(o["label"]), nil
}

// Resolve：从完整状态算出全部属性，不做增量。舞台部分不走属性路径，由工作进程单独处理。
func Resolve(panel, state M) (Values, error) {
	var values Values
	for _, c := range Controls(panel) {
		id := jsonx.String(c["id"])
		switch jsonx.String(c["type"]) {
		case "slider":
			t := jsonx.Clamp(jsonx.Float(state[id]), 0, 100) / 100.0
			for _, b := range jsonx.Array(c["bind"]) {
				bind := jsonx.Map(b)
				values.set(jsonx.String(bind["path"]), lerp(bind["from"], bind["to"], t))
			}
		case "choice", "swatches":
			if IsCustomColour(c, state[id]) {
				first := jsonx.Map(jsonx.Map(jsonx.Array(c["options"])[0])["set"])
				for _, path := range ColourPaths(c) {
					values.set(path, hexToLinear(jsonx.String(state[id]), len(jsonx.Array(first[path]))))
				}
			} else {
				o, err := option(c, state[id])
				if err != nil {
					return values, err
				}
				set := jsonx.Map(o["set"])
				for _, path := range keysOf(set) {
					values.set(path, set[path])
				}
			}
		case "text":
			values.set(jsonx.String(c["path"]), Text(state[id]))
		}
	}
	return values, nil
}

func Text(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if f, ok := jsonx.Number(v); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

func IsLive(kind string) bool { return liveTypes[kind] }
