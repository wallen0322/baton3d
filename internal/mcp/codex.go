package mcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"baton3d/internal/config"
	"baton3d/internal/jsonx"
	"baton3d/internal/server"
)

const codexInstructions = "三维场景做好后先调用 preview_scene 展示初版和本轮链接，不自动打开调参面板。用户明确要自己调时才直接调用 open_tuner。" +
	"展示链接后保持当前任务，用返回的 session 调用 wait_for_handoff，waiting 表示还在调，请继续等，用户取消或改变要求时停止。" +
	"只有 action 为 handoff 或 revise 时才按本轮材料修改。final 直接展示成品，不要再润色。用户在聊天里明确要原样出成品时可用 render_approved。"

func codexTools() []any {
	scene := M{"scene": M{"type": "string", "description": "场景文件夹名。独立修订版 output/codex/<名称>/panel.json 用 codex-<名称> 打开。"}}
	session := M{"type": "string", "description": "本轮返回的 session，只给工具，不放在页面链接里"}
	after := M{"type": "integer", "minimum": 0, "description": "同一页面继续接收时填上次返回的 revision，首次留空"}
	list := []any{
		tool("preview_scene", "先给用户看完整初版。返回图片和三个选择的本轮网址。展示网址后立即等待交接。", forModel, false, scene),
		tool("open_tuner", "用户明确要自己调整时使用。打开返回的本轮网址并立即等待交接。", forModel, false, scene),
		tool("wait_for_handoff", "等待本轮页面的选择，不阻塞渲染。若返回 waiting，继续用相同 session 等待，不重复打开面板。", forModel, false,
			M{"session": session, "after": after, "seconds": M{"type": "integer", "minimum": 1, "maximum": 45, "default": 40}}, "session"),
		tool("render_approved", "用户明确要求原样出图时，按本轮确认的画面直接出 PNG。成功启动后继续用同一 session 等待成品。", forModel, false,
			M{"session": session, "after": after, "height": M{"type": "integer", "enum": []any{1080, 2160}, "default": 1080}}, "session"),
	}
	list = append(list, tool("get_tuner_state", "查看本轮的调整草稿，尚未交接时不能据此开工。省略 session 读取场景预设。", forModel, false, M{"session": session}),
		tool("set_tuner_state", "预设下一次 open_tuner 打开时的参数，不覆盖用户正在调的页面。", forModel, false, M{"changes": M{"type": "object"}, "reason": M{"type": "string"}}, "changes"))
	return list
}

// Codex 没有内嵌宿主时，必须有浏览器可访问的服务。只允许在本机回环地址按需启动。
func (s *mcpServer) serveLocal() error {
	port, err := server.LocalPort(s.service)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil && s.isolated {
		listener, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		return err
	}
	port = listener.Addr().(*net.TCPAddr).Port
	s.service = fmt.Sprintf("http://127.0.0.1:%d", port)
	if s.app == nil {
		s.app, err = server.NewWorkspace(s.root, s.home, config.Env("", "BATON3D_REMOTE", "BRIDGE_REMOTE") == "1", s.scene)
		if err != nil {
			listener.Close()
			return err
		}
	}
	s.listener = listener
	var handler http.Handler
	if s.isolated {
		s.reviewMu.Lock()
		handler, s.review = server.NewReviewHandler(s.app, port)
		s.reviewMu.Unlock()
	} else {
		handler = server.NewHandler(s.app, port)
	}
	httpServer := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := httpServer.Serve(listener); err != nil && !errors.Is(err, net.ErrClosed) {
			logf("本机服务：%v", err)
		}
	}()
	return nil
}

func (s *mcpServer) openRound(ctx context.Context, scene string, tune bool) (M, error) {
	if s.isolated && s.listener == nil {
		if err := s.serveLocal(); err != nil {
			return nil, err
		}
	}
	body := M{"scene": scene, "tune": tune}
	data, err := s.post(ctx, "codex/open", body)
	var dial *net.OpError
	if !s.isolated && errors.As(err, &dial) && dial.Op == "dial" {
		if err := s.serveLocal(); err != nil {
			return nil, err
		}
		data, err = s.post(ctx, "codex/open", body)
	}
	if err != nil {
		return nil, err
	}
	data["url"] = s.service + jsonx.String(data["path"])
	delete(data, "path")
	return data, nil
}

func (s *mcpServer) receive(ctx context.Context, key string, seconds float64, after int) (M, error) {
	if key == "" {
		return nil, errors.New("缺少本轮 session")
	}
	out, err := s.post(ctx, "codex/wait", M{"session": key, "after": after, "seconds": jsonx.Clamp(seconds, 1, 45)})
	if err != nil {
		return nil, err
	}
	switch jsonx.String(out["action"]) {
	case "waiting":
		out["text"] = "还在等待。使用同一 session 继续 wait_for_handoff，别重新打开页面。"
	case "received":
		out["text"] = "这一轮已经接收过了，无需重复处理。"
	case "handoff", "revise", "final", "cancelled":
		// 长轮询返回的数据已完整解码，才让页面显示“已收到”。
		ack, err := s.post(ctx, "codex/ack", M{"session": key, "revision": out["revision"]})
		if err != nil {
			return nil, err
		}
		if !jsonx.Bool(ack["received"]) {
			return M{"action": "received", "text": "这轮已经被接收，无需再次处理。"}, nil
		}
	default:
		return nil, errors.New("收到了未知的交接结果")
	}
	return out, nil
}

func (s *mcpServer) callCodex(ctx context.Context, name string, args M) (M, error) {
	switch name {
	case "get_tuner_state":
		got, err := s.post(ctx, "codex/inspect", M{"session": args["session"]})
		if err != nil {
			return nil, err
		}
		return s.forModelResult(jsonx.String(got["text"]), got), nil
	case "preview_scene", "open_tuner":
		data, err := s.openRound(ctx, jsonx.String(args["scene"]), name == "open_tuner")
		if err != nil {
			return nil, err
		}
		img := strings.TrimPrefix(jsonx.String(data["image"]), "data:image/jpeg;base64,")
		delete(data, "image")
		text := fmt.Sprintf("在对话里展示「%s」初版图片 %s 和本轮链接 %s ，随后立即调用 wait_for_handoff。工具参数 session=%s 仅供工具使用，不要展示给用户。", data["title"], data["preview_path"], data["url"], data["session"])
		out := s.forModelResult(text, data)
		out["content"] = append(jsonx.Array(out["content"]), M{"type": "image", "mimeType": "image/jpeg", "data": img})
		return out, nil
	case "render_approved":
		h := jsonx.FloatOr(args, "height", 1080)
		if h != 1080 && h != 2160 {
			return nil, errors.New("请选择 1080p 或 4K")
		}
		got, err := s.post(ctx, "codex/approve", M{"session": args["session"], "height": h, "revision": args["after"]})
		if err != nil {
			return nil, err
		}
		return s.forModelResult("已开始原样出图，请用同一 session 调用 wait_for_handoff 接收结果。", M{"job": got["id"]}), nil
	default:
		got, err := s.receive(ctx, jsonx.String(args["session"]), jsonx.FloatOr(args, "seconds", 40), int(jsonx.Float(args["after"])))
		if err != nil {
			return nil, err
		}
		text := jsonx.String(got["text"])
		if path := jsonx.String(got["path"]); path != "" {
			text += "\n本机路径 " + path
		}
		return s.forModelResult(text, got), nil
	}
}

// 已经打开的聊天可能还没有重新加载 MCP 工具。命令行与工具走同一条交接通道。
func RunRound(root, mode string, port int, scene, key string, after int) error {
	s := &mcpServer{root: root, service: fmt.Sprintf("http://127.0.0.1:%d", port), http: &http.Client{Timeout: 180 * time.Second}}
	ctx := context.Background()
	if mode != "wait" {
		out, err := s.post(ctx, "codex/open", M{"scene": scene, "tune": mode == "tune"})
		if err != nil {
			return fmt.Errorf("请先启动本机 Baton3D 服务（端口 %d）：%w", port, err)
		}
		key = jsonx.String(out["session"])
		fmt.Println(string(jsonx.Encode(M{"url": s.service + jsonx.String(out["path"]), "session": key, "title": out["title"], "preview_path": out["preview_path"]})))
	}
	for {
		got, err := s.receive(ctx, key, 40, after)
		if err != nil {
			return err
		}
		if got["action"] != "waiting" {
			fmt.Println(string(jsonx.Encode(got)))
			return nil
		}
	}
}
