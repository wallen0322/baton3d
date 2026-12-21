package tuning

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"baton3d/internal/jsonx"
)

func thingChanged(t M) bool {
	if len(t) == 0 {
		return false
	}
	return math.Abs(jsonx.FloatOr(t, "dx", 0)) > 1e-4 || math.Abs(jsonx.FloatOr(t, "dy", 0)) > 1e-4 || math.Abs(jsonx.FloatOr(t, "dz", 0)) > 1e-4 ||
		math.Abs(jsonx.FloatOr(t, "turn", 0)) > 0.5 || math.Abs(jsonx.FloatOr(t, "scale", 1)-1) > 0.005 || jsonx.Truthy(t["hidden"])
}

// AllThings：摆放的全部单位。每样东西本身，加上它能拆出来的各个部分。部分的 id 是“东西.部分”，带 parent。
// 一样东西默认整体动；点“拆开”后，改成它的各个部分各自动（状态里的 split 记着哪些拆开了）。
func AllThings(panel M) []M {
	out := []M{}
	for _, t := range jsonx.Array(panel["things"]) {
		thing := jsonx.Map(t)
		out = append(out, M{"id": thing["id"], "label": thing["label"], "objects": thing["objects"]})
	}
	for _, t := range jsonx.Array(panel["things"]) {
		thing := jsonx.Map(t)
		for _, p := range jsonx.Array(thing["parts"]) {
			part := jsonx.Map(p)
			out = append(out, M{"id": jsonx.String(thing["id"]) + "." + jsonx.String(part["id"]), "label": part["label"],
				"objects": part["objects"], "parent": thing["id"]})
		}
	}
	return out
}

var hideRender = regexp.MustCompile(`^objects\["([^"]+)"\]\.hide_render$`)

// HiddenThings：现在画面里看不到的“东西”。在摆放里拿掉的，或者被面板选项整个隐藏的。
func HiddenThings(panel M, values Values, stage M) []any {
	off := map[string]bool{}
	for path, v := range values.m {
		if b, ok := v.(bool); ok && b {
			if m := hideRender.FindStringSubmatch(path); m != nil {
				off[m[1]] = true
			}
		}
	}
	out := []any{}
	things := jsonx.Map(stage["things"])
	for _, t := range AllThings(panel) {
		objects := jsonx.Array(t["objects"])
		all := len(objects) > 0
		for _, n := range objects {
			if !off[jsonx.String(n)] {
				all = false
			}
		}
		if jsonx.Truthy(jsonx.Map(things[jsonx.String(t["id"])])["hidden"]) || all {
			out = append(out, t["id"])
		}
	}
	return out
}

// thingOrder：状态里摆放过的东西，按面板里列出的先后排（面板里没有的排最后，按名字）。
func thingOrder(panel M, things M) []string {
	seen, out := map[string]bool{}, []string{}
	for _, t := range AllThings(panel) {
		id := jsonx.String(t["id"])
		if _, ok := things[id]; ok && !seen[id] {
			out = append(out, id)
			seen[id] = true
		}
	}
	rest := []string{}
	for id := range things {
		if !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// ---------- 把调整写成话 ----------

func fmtVec(v any) string {
	parts := []string{}
	for _, x := range jsonx.Array(v) {
		parts = append(parts, fmt.Sprintf("%.3f", jsonx.Float(x)))
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

// polar：机位相对它看向的那个点。距离、水平方位角、俯角（度）。
func polar(cam M) (dist, az, el float64) {
	pos, target := jsonx.Array(cam["pos"]), jsonx.Array(cam["target"])
	var d [3]float64
	for i := 0; i < 3 && i < len(pos) && i < len(target); i++ {
		d[i] = jsonx.Float(pos[i]) - jsonx.Float(target[i])
	}
	dist = math.Sqrt(float64(d[0]*d[0]) + float64(d[1]*d[1]) + float64(d[2]*d[2]))
	if dist == 0 {
		dist = 1e-9
	}
	return dist, math.Atan2(d[1], d[0]) * 180 / math.Pi, math.Asin(jsonx.Clamp(d[2]/dist, -1, 1)) * 180 / math.Pi
}

func pyMod(a, b float64) float64 {
	m := math.Mod(a, b)
	if m < 0 {
		m += b
	}
	return m
}

func poseWords(p M) string {
	return fmt.Sprintf("位置 %s，看向 %s，焦段 %.0f mm", fmtVec(p["pos"]), fmtVec(p["target"]), jsonx.Float(p["lens"]))
}

func cameraWords(cam, baseCam M) string {
	line := poseWords(cam)
	if len(baseCam) == 0 {
		return line
	}
	d0, a0, e0 := polar(baseCam)
	d1, a1, e1 := polar(cam)
	lens, lens0 := jsonx.Float(cam["lens"]), jsonx.Float(baseCam["lens"])
	words := []string{}
	size := (lens / d1) / (lens0 / d0) // 主体在画面里的大小：焦段越长越大，离得越远越小
	if math.Abs(size-1) > 0.04 {
		how := "缩小"
		if size > 1 {
			how = "放大"
		}
		words = append(words, fmt.Sprintf("主体在画面里%s了约 %d%%", how, jsonx.EvenInt(math.Abs(size-1)*100)))
	}
	turn := pyMod(a1-a0+180, 360) - 180
	if math.Abs(turn) > 2 {
		side := "左"
		if turn > 0 {
			side = "右"
		}
		words = append(words, fmt.Sprintf("绕主体向%s转了约 %d°", side, jsonx.EvenInt(math.Abs(turn))))
	}
	if math.Abs(e1-e0) > 2 {
		how := "降低"
		if e1 > e0 {
			how = "升高"
		}
		words = append(words, fmt.Sprintf("机位%s，俯角 %d° → %d°", how, jsonx.EvenInt(e0), jsonx.EvenInt(e1)))
	}
	if math.Abs(lens-lens0) > 1 {
		what := "更广：近大远小更明显、背景更清楚"
		if lens > lens0 {
			what = "更长：透视更平、背景更虚"
		}
		words = append(words, fmt.Sprintf("焦段 %.0f → %.0f mm（%s）", lens0, lens, what))
	}
	t1, t0 := jsonx.Array(cam["target"]), jsonx.Array(baseCam["target"])
	shift := 0.0
	for i := 0; i < 3 && i < len(t1) && i < len(t0); i++ {
		shift += float64((jsonx.Float(t1[i]) - jsonx.Float(t0[i])) * (jsonx.Float(t1[i]) - jsonx.Float(t0[i])))
	}
	shift = math.Sqrt(shift)
	if shift > 0.01 {
		words = append(words, fmt.Sprintf("画面中心平移了约 %.0f cm", shift*100))
	}
	if len(words) == 0 {
		return line
	}
	return strings.Join(words, "、") + "。" + line
}

// shotSegments：运镜的每一段。时长、节奏、叠加了哪些运动。旧格式（整条路线一个时长）也认。
func shotSegments(shots M) []M {
	n := len(jsonx.Array(shots["points"])) - 1
	segs := jsonx.Array(shots["segs"])
	out := []M{}
	if len(segs) > 0 && len(segs) == n {
		for _, g := range segs {
			out = append(out, jsonx.Map(g))
		}
		return out
	}
	each := jsonx.FloatOr(shots, "seconds", 4) / float64(n)
	ease := "linear"
	if n == 1 {
		ease = "inout"
		if e, ok := shots["ease"]; ok {
			ease = jsonx.String(e)
		}
	}
	for i := 0; i < n; i++ {
		out = append(out, M{"seconds": each, "ease": ease, "moves": []any{}, "custom": true})
	}
	return out
}

func tally(moves []any) (text string, kinds int) {
	order, count := []string{}, map[string]int{}
	for _, m := range moves {
		name := jsonx.String(m)
		if count[name] == 0 {
			order = append(order, name)
		}
		count[name]++
	}
	parts := []string{}
	for _, name := range order {
		if count[name] > 1 {
			name += fmt.Sprintf(" ×%d", count[name])
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, "、"), len(order)
}

func samePose(a, b M) bool {
	pa, pb := append(append([]any{}, jsonx.Array(a["pos"])...), jsonx.Array(a["target"])...), append(append([]any{}, jsonx.Array(b["pos"])...), jsonx.Array(b["target"])...)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if math.Abs(jsonx.Float(pa[i])-jsonx.Float(pb[i])) >= 0.002 {
			return false
		}
	}
	return math.Abs(jsonx.Float(a["lens"])-jsonx.Float(b["lens"])) < 0.2
}

func contains(list []any, id string) bool {
	for _, x := range list {
		if jsonx.String(x) == id {
			return true
		}
	}
	return false
}

// describeStage：舞台部分的说明。返回若干行文字和结构化摘要。refPaths：参考图文件名 -> 给 AI 看的路径。
func describeStage(panel, stage, scene M, hidden []any, refPaths map[string]string) ([]string, M) {
	things := AllThings(panel)
	labels := map[string]string{}
	for _, t := range things {
		labels[jsonx.String(t["id"])] = jsonx.String(t["label"])
	}
	label := func(id string) string {
		if name, ok := labels[id]; ok {
			return name
		}
		return id
	}
	lines, summary := []string{}, M{}
	baseCam := jsonx.Map(scene["camera"])

	if cam := jsonx.Map(stage["camera"]); len(cam) > 0 {
		lines = append(lines, "", "机位（重新摆过，以这个构图为准）：", "- "+cameraWords(cam, baseCam))
		summary["camera"] = cam
	}

	moved := []string{}
	for _, id := range jsonx.Array(stage["split"]) { // 拆开了的东西：下面按它的各个部分分别写
		names := []string{}
		for _, t := range things {
			if p, ok := t["parent"]; ok && jsonx.String(p) == jsonx.String(id) {
				names = append(names, jsonx.String(t["label"]))
			}
		}
		if len(names) > 0 {
			moved = append(moved, fmt.Sprintf("- “%s”拆开了，%s各自摆放", label(jsonx.String(id)), strings.Join(names, "、")))
		}
	}
	if len(moved) > 0 {
		summary["split"] = stage["split"]
	}
	placed, changed := jsonx.Map(stage["things"]), M{}
	for _, id := range thingOrder(panel, placed) {
		t := jsonx.Map(placed[id])
		if !thingChanged(t) {
			continue
		}
		changed[id] = t
		if jsonx.Truthy(t["hidden"]) {
			moved = append(moved, fmt.Sprintf("- %s：去掉", label(id)))
			continue
		}
		parts := []string{}
		if math.Abs(jsonx.FloatOr(t, "dx", 0)) > 1e-4 || math.Abs(jsonx.FloatOr(t, "dy", 0)) > 1e-4 {
			parts = append(parts, fmt.Sprintf("平移 X %+.1f cm、Y %+.1f cm", jsonx.FloatOr(t, "dx", 0)*100, jsonx.FloatOr(t, "dy", 0)*100))
		}
		if dz := jsonx.FloatOr(t, "dz", 0); math.Abs(dz) > 1e-4 {
			how := "放低"
			if dz > 0 {
				how = "抬高"
			}
			parts = append(parts, fmt.Sprintf("%s %.1f cm", how, math.Abs(dz)*100))
		}
		if turn := jsonx.FloatOr(t, "turn", 0); math.Abs(turn) > 0.5 {
			parts = append(parts, fmt.Sprintf("原地转 %+.0f°", turn))
		}
		if scale := jsonx.FloatOr(t, "scale", 1); math.Abs(scale-1) > 0.005 {
			parts = append(parts, fmt.Sprintf("大小 %d%%", jsonx.EvenInt(scale*100)))
		}
		moved = append(moved, fmt.Sprintf("- %s：%s", label(id), strings.Join(parts, "，")))
	}
	if len(moved) > 0 {
		lines = append(append(lines, "", "摆放（厘米，Z 朝上）："), moved...)
		summary["things"] = changed
	}

	if turn := jsonx.Float(stage["light_turn"]); math.Abs(turn) > 0.5 {
		lines = append(lines, "", fmt.Sprintf("灯光：整组灯绕主体转 %+.0f°（俯视逆时针为正）。", turn))
		summary["light_turn"] = stage["light_turn"]
	}

	if pins := jsonx.Array(stage["pins"]); len(pins) > 0 {
		lines = append(lines, "", "标记（画面上点的位置和要求，面板预览不了，要你来做）：")
		for i, p := range pins {
			pin := jsonx.Map(p)
			on := jsonx.String(pin["on"])
			var where string
			switch {
			case jsonx.Truthy(pin["world"]):
				where = "在台面上"
				if on != "" {
					where = fmt.Sprintf("在“%s”上", label(on))
				}
				where += fmt.Sprintf("，坐标 %s 米", fmtVec(pin["world"]))
				if on != "" && contains(hidden, on) {
					where += "（它现在被隐藏了，做之前先确认这条还要不要）"
				} else if on != "" && thingChanged(jsonx.Map(placed[on])) {
					where += "（成品里的原位置；它被挪过，标记跟着它走）"
				}
			case jsonx.String(pin["kind"]) == "look":
				where = "针对整个画面的材质和质感"
				if on != "" {
					where = fmt.Sprintf("针对“%s”的材质和质感", label(on))
				}
			default:
				where = "位置不限"
			}
			ref := jsonx.String(pin["ref"])
			if ref != "" {
				shown := ref
				if path, ok := refPaths[ref]; ok {
					shown = path
				}
				where += fmt.Sprintf("。参考图：%s（请打开看，要的是图里的样子）", shown)
			}
			text := jsonx.String(pin["text"])
			if text == "" {
				switch {
				case ref != "" && jsonx.String(pin["kind"]) == "look":
					text = "材质照参考图来"
				case ref != "":
					text = "照参考图来"
				default:
					text = "（没写说明）"
				}
			}
			lines = append(lines, fmt.Sprintf("- 标记 %d：%s。%s", i+1, text, where))
		}
		summary["pins"] = stage["pins"]
	}

	if shots := jsonx.Map(stage["shots"]); len(jsonx.Array(shots["points"])) >= 2 {
		pts := jsonx.Array(shots["points"])
		n := len(pts)
		segs := shotSegments(shots)
		total := 0.0
		for _, g := range segs {
			total += jsonx.Float(g["seconds"])
		}
		lines = append(lines, "", fmt.Sprintf("运镜（连续 %d 段，共 %.1f 秒；同一段里的运动同时进行，镜头绕看向点走弧线）：", len(segs), total))
		name := func(i int) string {
			if i == 0 {
				return "起点"
			}
			if i == n-1 {
				return "落点"
			}
			return fmt.Sprintf("机位 %d", i)
		}
		lines = append(lines, "- 起点："+poseWords(jsonx.Map(pts[0])))
		for k, g := range segs {
			moves, kinds := tally(jsonx.Array(g["moves"]))
			var what string
			switch {
			case moves != "" && jsonx.Truthy(g["custom"]):
				what = fmt.Sprintf("叠加了%s，之后又手动调过机位（以这里的位置为准）", moves)
			case moves != "" && kinds > 1:
				what = "同时" + moves
			case moves != "":
				what = moves
			case samePose(jsonx.Map(pts[k]), jsonx.Map(pts[k+1])):
				what = "镜头停住不动"
			default:
				what = "手动摆的"
			}
			if turn, ok := jsonx.Number(g["daz"]); ok && math.Abs(turn) > 0.02 {
				side := "往左"
				if turn > 0 {
					side = "往右"
				}
				what += fmt.Sprintf("（绕主体%s转共 %.0f°）", side, math.Abs(turn*180/math.Pi))
			}
			ease, ok := easeNames[jsonx.String(g["ease"])]
			if !ok {
				ease = "缓入缓出"
			}
			lines = append(lines, fmt.Sprintf("- 第 %d 段（%s → %s）：%s，%.1f 秒，%s。到%s：%s",
				k+1, name(k), name(k+1), what, jsonx.Float(g["seconds"]), ease, name(k+1), poseWords(jsonx.Map(pts[k+1]))))
		}
		summary["shots"] = shots
	}
	return lines, summary
}
