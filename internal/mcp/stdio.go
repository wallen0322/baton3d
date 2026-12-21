package mcp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"baton3d/internal/config"
	"baton3d/internal/jsonx"
	"baton3d/internal/tuning"
	"baton3d/web"
)

type rpcError struct {
	code    int
	message string
}

func (e rpcError) Error() string { return e.message }

func (s *mcpServer) handle(ctx context.Context, method string, params M) (any, error) {
	switch method {
	case "initialize":
		caps := jsonx.Map(params["capabilities"])
		ext := jsonx.Map(jsonx.Map(caps["extensions"])[uiExt])
		s.hostUI = false
		for _, m := range jsonx.Array(ext["mimeTypes"]) {
			s.hostUI = s.hostUI || jsonx.String(m) == uiMime
		}
		info := jsonx.Map(params["clientInfo"])
		name := jsonx.String(info["name"])
		if name == "" {
			name = "?"
		}
		s.hostName = name + " " + jsonx.String(info["version"])
		s.codex = strings.Contains(strings.ToLower(name), "codex")
		instructions := "三维场景的调节面板。场景做好后用 open_tuner 把面板交给用户，用户自己调参数并预览；" + tuning.RulesOneLine
		if s.codex {
			instructions = codexInstructions
			instructions += fmt.Sprintf("\nBaton3D 场景与产出只放在本次工作区 %s。面板规范见 %s。新建场景时在工作区 scenes/<新id>/ 保存独立的 .blend 和 panel.json，使用新目录名作为 scene。", s.root, filepath.Join(s.home, "scenes", "README.md"))
		}
		logf("MCP initialized: embedded=%t codex=%t", s.hostUI, s.codex)
		version := jsonx.String(params["protocolVersion"])
		if version == "" {
			version = "2025-06-18"
		}
		return M{"protocolVersion": version,
			"capabilities": M{"tools": M{}, "resources": M{}},
			"serverInfo":   M{"name": "baton3d", "version": config.Version},
			"instructions": instructions}, nil
	case "ping":
		return M{}, nil
	case "tools/list":
		if s.codex {
			return M{"tools": codexTools()}, nil
		}
		return M{"tools": tools}, nil
	case "resources/list":
		return M{"resources": []any{M{"uri": uiURI, "name": "Baton3D 调节面板", "mimeType": uiMime, "_meta": uiMeta}}}, nil
	case "resources/templates/list":
		return M{"resourceTemplates": []any{}}, nil
	case "prompts/list":
		return M{"prompts": []any{}}, nil
	case "resources/read":
		if jsonx.String(params["uri"]) != uiURI {
			return nil, rpcError{-32601, "没有这个资源"}
		}
		return M{"contents": []any{M{"uri": uiURI, "mimeType": uiMime, "text": web.Panel(s.home), "_meta": uiMeta}}}, nil
	case "tools/call":
		args := jsonx.Map(params["arguments"])
		if args == nil {
			args = M{}
		}
		out, err := s.callTool(ctx, jsonx.String(params["name"]), args)
		if errors.Is(err, errNoSuchTool) {
			return nil, rpcError{-32601, "没有这个工具：" + jsonx.String(params["name"])}
		}
		if err != nil { // 工具执行失败按规范放在结果里，不是协议错误
			return M{"content": []any{M{"type": "text", "text": "出错了：" + err.Error()}}, "isError": true}, nil
		}
		return out, nil
	}
	return nil, rpcError{-32601, "不支持的方法：" + method}
}

func (s *mcpServer) send(v M) {
	s.out.Lock()
	defer s.out.Unlock()
	os.Stdout.Write(append(jsonx.Encode(v), '\n'))
}

func (s *mcpServer) answer(ctx context.Context, msg M) {
	defer func() {
		if p := recover(); p != nil {
			s.send(M{"jsonrpc": "2.0", "id": msg["id"], "error": M{"code": -32603, "message": fmt.Sprint("内部错误：", p)}})
		}
	}()
	params := jsonx.Map(msg["params"])
	result, err := s.handle(ctx, jsonx.String(msg["method"]), params)
	var rpc rpcError
	switch {
	case errors.As(err, &rpc):
		s.send(M{"jsonrpc": "2.0", "id": msg["id"], "error": M{"code": rpc.code, "message": rpc.message}})
	case err != nil:
		s.send(M{"jsonrpc": "2.0", "id": msg["id"], "error": M{"code": -32603, "message": err.Error()}})
	default:
		s.send(M{"jsonrpc": "2.0", "id": msg["id"], "result": result})
	}
}

// runMCP：读到输入流关闭为止。工具调用排成一队按来的先后一个个做（出图慢），
// 其余的（握手、列工具、ping）当场回，这样出图的时候宿主问一句“还在吗”也有人答。
func Run(root, home, scene string, isolated bool) {
	s := &mcpServer{root: root, home: home, isolated: isolated, scene: scene, service: strings.TrimRight(config.Env("http://127.0.0.1:8770", "BATON3D_SERVICE_URL", "BRIDGE_SERVICE_URL"), "/"),
		http: &http.Client{Timeout: 1000 * time.Second}}
	queue, idle := make(chan M, 4096), make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	var waiting sync.WaitGroup
	var pending sync.Map
	go func() {
		for msg := range queue {
			s.answer(context.Background(), msg)
		}
		close(idle)
	}()
	reader := bufio.NewReaderSize(os.Stdin, 1<<16)
	for {
		line, err := reader.ReadBytes('\n') // 带图的请求一行有几兆，所以不设上限
		if raw := bytes.TrimSpace(line); len(raw) > 0 {
			parsed, bad := jsonx.Decode(raw)
			msg := jsonx.Map(parsed)
			switch {
			case bad != nil || msg == nil:
				s.send(M{"jsonrpc": "2.0", "id": nil, "error": M{"code": -32700, "message": "Parse error"}})
			case jsonx.String(msg["method"]) == "notifications/cancelled":
				if stop, ok := pending.Load(string(jsonx.Encode(jsonx.Map(msg["params"])["requestId"]))); ok {
					stop.(context.CancelFunc)()
				}
			case msg["id"] == nil: // 通知，不回复
			case s.codex && jsonx.String(msg["method"]) == "tools/call" && jsonx.String(jsonx.Map(msg["params"])["name"]) == "wait_for_handoff":
				req, stop := context.WithCancel(ctx)
				key := string(jsonx.Encode(msg["id"]))
				pending.Store(key, stop)
				waiting.Add(1)
				go func() {
					defer waiting.Done()
					defer pending.Delete(key)
					defer stop()
					s.answer(req, msg)
				}()
			case jsonx.String(msg["method"]) == "tools/call":
				queue <- msg
			default:
				s.answer(ctx, msg)
			}
		}
		if err != nil {
			break
		}
	}
	cancel()
	waiting.Wait()
	close(queue)
	<-idle
	if s.listener != nil {
		s.listener.Close()
	}
	if s.app != nil {
		s.app.Close()
	}
}
