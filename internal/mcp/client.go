// Package mcp serves the stdio MCP protocol and host-specific tuning tools.
package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"

	"baton3d/internal/config"
	"baton3d/internal/jsonx"
	"baton3d/internal/server"
)

type M = jsonx.Object

type mcpServer struct {
	root     string
	home     string
	isolated bool
	service  string
	scene    string
	http     *http.Client

	app *server.App // 本地服务没开时，自己带的那一份

	hostUI   bool // 宿主能不能把面板显示在对话里
	hostName string
	codex    bool
	listener net.Listener
	reviewMu sync.RWMutex
	review   server.ReviewCall

	out sync.Mutex
}

func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "[baton3d] "+format+"\n", args...)
}

func (s *mcpServer) post(ctx context.Context, name string, body M) (M, error) {
	if s.isolated {
		s.reviewMu.RLock()
		call := s.review
		s.reviewMu.RUnlock()
		op, ok := strings.CutPrefix(name, "codex/")
		if !ok || call == nil {
			return nil, errors.New("请先在当前会话打开本轮预览")
		}
		return call(ctx, op, body)
	}
	if err := server.CheckEndpoint(ctx, s.http, s.service, s.root); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.service+"/api/"+name, bytes.NewReader(jsonx.Encode(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.LocalRequest(s.http, req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	parsed, _ := jsonx.Decode(raw)
	if resp.StatusCode != 200 {
		if text := jsonx.String(jsonx.Map(parsed)["error"]); text != "" {
			return nil, errors.New(text)
		}
		return nil, fmt.Errorf("本地服务回了 %d", resp.StatusCode)
	}
	if jsonx.Map(parsed) == nil {
		return nil, errors.New("本地服务返回的 JSON 无效")
	}
	return jsonx.Map(parsed), nil
}

func (s *mcpServer) call(name string, body M) (M, error) {
	if s.app == nil && !s.isolated {
		data, err := s.post(context.Background(), name, body)
		if err == nil {
			return data, nil
		}
		var dial *net.OpError
		if !errors.As(err, &dial) || dial.Op != "dial" {
			return nil, err
		}
		// 本地服务没开，自己带一份
		logf("%s 连不上，在本进程里启动 Blender", s.service)
	}
	if s.app == nil {
		app, err := server.NewWorkspace(s.root, s.home, config.Env("", "BATON3D_REMOTE", "BRIDGE_REMOTE") == "1", s.scene)
		if err != nil {
			return nil, err
		}
		s.app = app
	}
	out, err := s.app.API(name, body)
	if err != nil {
		return nil, err
	}
	m, _ := out.(M)
	return m, nil
}
