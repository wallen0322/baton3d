package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
)

const (
	uiURI  = "ui://baton3d/panel.html"
	uiMime = "text/html;profile=mcp-app"
	uiExt  = "io.modelcontextprotocol/ui"
)

var uiMeta = M{
	"ui": M{"prefersBorder": false},
}

// 面板可以调用的服务接口
var panelOps = map[string]bool{"load": true, "render": true, "sync": true, "handoff": true, "scene": true, "pick": true,
	"frames": true, "attach": true, "ref": true, "final_start": true, "final_status": true, "final_cancel": true, "final_file": true}

func tool(name, description string, visibility []any, withUI bool, properties M, required ...any) M {
	ui := M{"visibility": visibility}
	meta := M{"ui": ui}
	if withUI {
		ui["resourceUri"] = uiURI
		meta["ui/resourceUri"] = uiURI // 早期写法，有的宿主只认这个
	}
	if name == "open_tuner" && withUI {
		meta["com.google.antigravity/ui"] = M{
			"entrypoints": []any{
				M{"type": "aux_pane", "title": "Baton3D · 三维指挥棒", "hideFloatingComposer": true},
			},
		}
	}
	if properties == nil {
		properties = M{}
	}
	if required == nil {
		required = []any{}
	}
	return M{"name": name, "description": description,
		"inputSchema": M{"type": "object", "properties": properties, "required": required}, "_meta": meta}
}

var (
	forBoth   = []any{"model", "app"}
	forModel  = []any{"model"}
	forPanel  = []any{"app"}
	stateProp = M{"type": "object", "description": "面板的完整状态，键是控件 id"}
)

var tools = []any{
	tool("open_tuner",
		"打开三维场景的调节面板。面板以预览图为主：用户可以调这个场景的参数（颜色、材质、光影等）、在白模里摆机位和挪东西、"+
			"在画面上打标记告诉你在哪里加什么、设运镜，自己点渲染看预览，这个过程不需要你参与。做完或更新了场景后调用它，把面板交给用户。"+
			"用户点“调好了，按这个改”后你会收到一条说明调整方向的消息。scene 可选，用来换一个场景。",
		forBoth, true,
		M{"scene": M{"type": "string", "description": "场景 id（scenes/ 下的文件夹名）。不填就是当前场景"}}),
	tool("get_tuner_state",
		"读取调节面板的当前状态：用户把哪些项从什么调到了什么、想让你添加什么。用户提到自己调过面板而你没有收到说明时使用。",
		forModel, false, nil),
	tool("set_tuner_state",
		"替用户调面板上的项，用于用户只说了感觉（如“更高级一点”“暖一点”）的时候。只改面板数值，不改场景；"+
			"调用后面板会重新显示并自动出预览，用户可以接着微调或恢复。changes 的键是控件 id；滑块给 0~100 的数，选项给选项 id。"+
			"先用 get_tuner_state 看有哪些控件和当前值。",
		forBoth, true,
		M{"changes": M{"type": "object", "description": `要改的项，例如 {"gloss": 80, "backdrop": "light"}`},
			"reason": M{"type": "string", "description": "一句话说明为什么这样调，会显示给用户"}},
		"changes"),
	tool("tuner_api", "面板内部使用：面板向本地服务发的所有请求都走这一个工具，op 是服务的接口名。", forPanel, false,
		M{"op": M{"type": "string"}, "args": M{"type": "object"}}, "op"),
	tool("tuner_load", "面板内部使用：读取面板定义和当前状态。", forPanel, false, nil),
	tool("tuner_render", "面板内部使用：按给定状态出一张预览图。", forPanel, false,
		M{"state": stateProp, "zoom": M{"type": "array", "items": M{"type": "number"}}}),
	tool("tuner_sync", "面板内部使用：保存面板状态。", forPanel, false, M{"state": stateProp}, "state"),
	tool("tuner_handoff", "面板内部使用：整理要交给 AI 的说明并保存随附文件。", forPanel, false,
		M{"state": stateProp, "note": M{"type": "string"}}, "state"),
}

func controlsOverview(loaded M) string {
	lines := []string{}
	state := jsonx.Map(loaded["state"])
	for _, c := range tuning.Controls(jsonx.Map(loaded["panel"])) {
		id, label, v := jsonx.String(c["id"]), jsonx.String(c["label"]), state[jsonx.String(c["id"])]
		switch jsonx.String(c["type"]) {
		case "slider":
			lines = append(lines, fmt.Sprintf("- %s（%s）：滑块 0~100，0 是“%s”，100 是“%s”，现在 %s", id, label, jsonx.String(c["left"]), jsonx.String(c["right"]), tuning.Text(v)))
		case "request":
			lines = append(lines, fmt.Sprintf("- %s（%s）：给用户打标记时用的现成说法，不能预览", id, label))
		case "text":
			lines = append(lines, fmt.Sprintf("- %s（%s）：一行文字，现在“%s”", id, label, tuning.Text(v)))
		default:
			options := []string{}
			for _, o := range jsonx.Array(c["options"]) {
				options = append(options, jsonx.String(jsonx.Map(o)["id"]))
			}
			custom := ""
			if len(tuning.ColourPaths(c)) > 0 {
				custom = " / 或任意颜色 #rrggbb"
			}
			lines = append(lines, fmt.Sprintf("- %s（%s）：%s%s，现在 %s", id, label, strings.Join(options, " / "), custom, tuning.Text(v)))
		}
	}
	return strings.Join(lines, "\n")
}

func toolResult(text string, structured M) M {
	out := M{"content": []any{M{"type": "text", "text": text}}, "isError": false}
	if structured != nil {
		out["structuredContent"] = structured
	}
	return out
}

// forModelResult：给模型看的工具用这个。规范说 structuredContent 只给界面，但实测有的宿主
// 有 structuredContent 时只把它交给模型、不给文字，所以说明文字两边都放。
func (s *mcpServer) forModelResult(text string, extra M) M {
	data := M{"message": text, "host_can_embed_panel": s.hostUI, "host": s.hostName}
	for k, v := range extra {
		data[k] = v
	}
	return toolResult(text, data)
}

var errNoSuchTool = errors.New("没有这个工具")

func (s *mcpServer) callTool(ctx context.Context, name string, args M) (M, error) {
	if s.codex && (name == "preview_scene" || name == "open_tuner" || name == "wait_for_handoff" || name == "render_approved" || (name == "get_tuner_state" && jsonx.String(args["session"]) != "")) {
		return s.callCodex(ctx, name, args)
	}
	switch name {
	case "open_tuner":
		body := M{}
		if scene := jsonx.String(args["scene"]); scene != "" {
			body["scene"] = scene
		}
		loaded, err := s.call("load", body)
		if err != nil {
			return nil, err
		}
		if jsonx.Bool(loaded["empty"]) {
			return s.forModelResult(jsonx.String(loaded["text"]), loaded), nil
		}
		text := fmt.Sprintf("已打开“%s”的调节面板。可调项：\n%s\n\n用户调整和预览时不需要你参与。%s",
			jsonx.String(jsonx.Map(loaded["panel"])["title"]), controlsOverview(loaded), tuning.RulesOneLine)
		if !s.hostUI {
			if s.app == nil {
				text += fmt.Sprintf("\n\n当前宿主不能内嵌显示面板，请让用户在浏览器打开 %s/ 。", s.service)
			} else {
				text += "\n\n当前宿主不能内嵌显示面板。请让用户在终端运行 baton3d，然后在浏览器打开它提示的地址。"
			}
		}
		return s.forModelResult(text, M{"opened": true}), nil
	case "get_tuner_state":
		got, err := s.call("get_state", M{})
		if err != nil {
			return nil, err
		}
		if jsonx.Bool(got["empty"]) {
			return s.forModelResult(jsonx.String(got["text"]), got), nil
		}
		loaded, err := s.call("load", M{})
		if err != nil {
			return nil, err
		}
		return s.forModelResult(jsonx.String(got["text"])+"\n\n全部控件：\n"+controlsOverview(loaded), M{"state": got["state"]}), nil
	case "set_tuner_state":
		changes := jsonx.Map(args["changes"])
		if changes == nil {
			changes = M{}
		}
		got, err := s.call("set_state", M{"changes": changes})
		if err != nil {
			return nil, err
		}
		applied := []string{}
		for _, id := range jsonx.Array(got["applied"]) {
			applied = append(applied, jsonx.String(id))
		}
		what := strings.Join(applied, "、")
		if what == "" {
			what = "没有变化"
		}
		return s.forModelResult(fmt.Sprintf("已调整面板：%s。\n%s", what, jsonx.String(got["context"])),
			M{"applied": got["applied"], "reason": jsonx.String(args["reason"])}), nil
	case "tuner_api":
		op := jsonx.String(args["op"])
		if !panelOps[op] {
			return nil, fmt.Errorf("面板不能调用这个接口：%s", op)
		}
		body := jsonx.Map(args["args"])
		if body == nil {
			body = M{}
		}
		data, err := s.call(op, body)
		if err != nil {
			return nil, err
		}
		return toolResult("ok", data), nil
	case "tuner_load", "tuner_render", "tuner_sync", "tuner_handoff":
		data, err := s.call(strings.TrimPrefix(name, "tuner_"), args)
		if err != nil {
			return nil, err
		}
		return toolResult("ok", data), nil
	}
	return nil, errNoSuchTool
}
