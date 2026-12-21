package tuning

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	"baton3d/internal/jsonx"
)

var rules = []string{
	"约定：",
	"1. 成品要和随附的预览图是同一个感觉，方向不能变。",
	"2. 可以按专业标准润色光影、材质和画面的协调，但改了什么请用一句话说明。",
	"3. 我没动的项默认不动，除非为了整体协调必须调整。",
	"4. 如果我说“就按我调的来”，则严格按随附参数应用，不做润色。",
}

// 同样的约定，写进工具说明里的一句话版本（模型每个会话都看得到，就不用每次交接都重复）
const RulesOneLine = "用户把调整交回来后：沿这个方向做整体优化，出一版新的成品和新的面板；成品要和随附的预览图是同一个感觉；" +
	"没动的项默认不动，除非为了整体协调必须调；可以按专业标准润色，改了什么用一句话说明；" +
	"用户说“就按我调的来”时，严格按 state.json 里的数值应用，不润色。"

var quotedName = regexp.MustCompile(`\["([^"]+)"\]`)

// propName：属性路径 -> 三维软件里的叫法，尽量短。例：…nodes["Principled BSDF"].inputs["Coat Weight"]… -> Coat Weight
func propName(path string) string {
	names := []string{}
	for _, m := range quotedName.FindAllStringSubmatch(path, -1) {
		names = append(names, m[1])
	}
	tail := path[strings.LastIndex(path, ".")+1:]
	if tail == "default_value" && len(names) > 0 {
		last := names[len(names)-1]
		if strings.Contains(path, `.inputs["`) && len(names) >= 2 {
			if strings.HasPrefix(names[len(names)-2], "Principled") {
				return last
			}
			return names[len(names)-2] + " " + last
		}
		return strings.TrimPrefix(last, "P_")
	}
	root := path
	if i := strings.Index(path, "["); i >= 0 {
		root = path[:i]
	}
	if root == "scenes" || root == "cameras" || root == "worlds" || len(names) == 0 {
		return tail
	}
	return names[len(names)-1] + " " + tail
}

func numWords(v float64) string {
	if math.Abs(v) < 0.0005 {
		return "0"
	}
	return fmt.Sprintf("%.3g", v)
}

// realValues：滑块从 a 调到 b，背后的属性实际从多少变到多少。给做三维的看，比面板刻度准。
func realValues(c M, a, b float64) string {
	const most = 3
	out := []string{}
	for _, x := range jsonx.Array(c["bind"]) {
		bind := jsonx.Map(x)
		if !jsonx.IsNumber(bind["from"]) {
			continue
		}
		from := jsonx.Float(lerp(bind["from"], bind["to"], jsonx.Clamp(a, 0, 100)/100.0))
		to := jsonx.Float(lerp(bind["from"], bind["to"], jsonx.Clamp(b, 0, 100)/100.0))
		out = append(out, fmt.Sprintf("%s %s → %s", propName(jsonx.String(bind["path"])), numWords(from), numWords(to)))
	}
	if len(out) == 0 {
		return ""
	}
	more := ""
	if len(out) > most {
		more = fmt.Sprintf(" 等 %d 项", len(out))
		out = out[:most]
	}
	return "（" + strings.Join(out, "，") + more + "）"
}

type DescribeOptions struct {
	Note     string
	Scene    M                 // 工程里成品的机位等信息，用来说相对变化
	RefPaths map[string]string // 参考图文件名 -> 给 AI 看的路径
	Head     bool              // 带开头那句“照这个改一版”
	Rules    bool              // 把约定写在后面（模型看不到工具说明时才需要，比如是复制粘贴过去的）
}

// Describe：把“从什么调到什么”翻译成交给 AI 的一段话。返回文本和结构化摘要。
func Describe(panel, base, state M, o DescribeOptions) (string, M, error) {
	changed, kept, requests := []string{}, 0, []string{}
	sumChanged, sumKept, sumRequests := []any{}, []any{}, []any{}
	for _, c := range Controls(panel) {
		id, label := jsonx.String(c["id"]), jsonx.String(c["label"])
		if jsonx.String(c["type"]) == "request" {
			for _, item := range jsonx.Array(state[id]) {
				requests = append(requests, jsonx.String(item))
				sumRequests = append(sumRequests, item)
			}
			continue
		}
		if jsonx.Equal(state[id], base[id]) {
			kept++
			sumKept = append(sumKept, id)
			continue
		}
		entry := M{"id": id, "from": base[id], "to": state[id]}
		switch jsonx.String(c["type"]) {
		case "slider":
			from, to := jsonx.Float(base[id]), jsonx.Float(state[id])
			toward := jsonx.String(c["left"])
			if to > from {
				toward = jsonx.String(c["right"])
			}
			changed = append(changed, fmt.Sprintf("- %s %d → %d，偏“%s”%s", label, int(from), int(to), toward, realValues(c, from, to)))
			entry["toward"] = toward
		case "text":
			changed = append(changed, fmt.Sprintf("- %s：“%s” → “%s”", label, Text(base[id]), Text(state[id])))
		default:
			a, err := choiceLabel(c, base[id])
			if err != nil {
				return "", nil, err
			}
			b, err := choiceLabel(c, state[id])
			if err != nil {
				return "", nil, err
			}
			changed = append(changed, fmt.Sprintf("- %s：%s → %s", label, a, b))
		}
		sumChanged = append(sumChanged, entry)
	}
	summary := M{"changed": sumChanged, "kept": sumKept, "requests": sumRequests, "note": nil}
	if o.Note != "" {
		summary["note"] = o.Note
	}

	values, err := Resolve(panel, state)
	if err != nil {
		return "", nil, err
	}
	stage := jsonx.Map(state[StageKey])
	stageLines, stageSummary := describeStage(panel, stage, o.Scene, HiddenThings(panel, values, stage), o.RefPaths)
	summary["stage"] = stageSummary

	lines := append([]string{}, changed...)
	if len(changed) == 0 {
		lines = append(lines, "面板上的参数没有改。")
	} else if kept > 0 {
		lines = append(lines, fmt.Sprintf("其余 %d 项参数没动。", kept))
	}
	lines = append(lines, stageLines...)
	if len(requests) > 0 {
		lines = append(lines, "", "请添加（面板预览不了，要你来做）：")
		for _, r := range requests {
			lines = append(lines, "- "+r)
		}
	}
	if o.Note != "" {
		lines = append(lines, "", "补充："+o.Note)
	}
	if o.Head {
		// 开头就说清楚：这是方向，不是要照抄的数值。模型没留意工具说明时也不会机械照搬
		head := "这是我在面板里试出来的方向，照这个改一版。数值只是方向，不用照抄：按实际效果整体优化，改了什么告诉我一句。"
		if len(changed) > 0 {
			head += "（滑块是面板刻度 0~100，括号里是实际属性值）"
		}
		lines = append([]string{head}, lines...)
	}
	if o.Rules {
		lines = append(append(lines, ""), rules...)
	}
	return strings.Join(lines, "\n"), summary, nil
}
