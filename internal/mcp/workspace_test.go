package mcp

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"baton3d/internal/jsonx"
	"baton3d/internal/server"
)

func TestIndependentWorkspace(t *testing.T) {
	home, workspace := t.TempDir(), t.TempDir()
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	endpoint := "http://" + busy.Addr().String()
	s := &mcpServer{root: workspace, home: home, isolated: true, service: endpoint, http: &http.Client{Timeout: 2 * time.Second}}
	ctx := context.Background()
	init, err := s.handle(ctx, "initialize", M{"clientInfo": M{"name": "codex-mcp-client"}})
	if err != nil || !strings.Contains(jsonx.String(jsonx.Map(init)["instructions"]), workspace) {
		t.Fatal(init, err)
	}
	got, err := s.callTool(ctx, "get_tuner_state", M{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.app.Close()
	info := jsonx.Map(got["structuredContent"])
	if info["workspace"] != workspace || info["guide"] != filepath.Join(home, "scenes", "README.md") || info["empty"] != true {
		t.Fatal(info)
	}
	if err = s.serveLocal(); err != nil {
		t.Fatal(err)
	}
	defer s.listener.Close()
	if s.service == endpoint {
		t.Fatal("unexpected shared listener")
	}
	if err = server.CheckEndpoint(ctx, s.http, s.service, workspace); err != nil {
		t.Fatal(err)
	}
	if err = server.CheckEndpoint(ctx, s.http, s.service, home); err == nil {
		t.Fatal("accepted the installation as the project")
	}
}
