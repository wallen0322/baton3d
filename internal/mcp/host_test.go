package mcp

import (
	"context"
	"testing"

	"baton3d/internal/jsonx"
)

func TestCodexOnly(t *testing.T) {
	for _, name := range []string{"Claude Desktop", "Antigravity", "codex-mcp-client", "other"} {
		t.Run(name, func(t *testing.T) {
			s := &mcpServer{}
			ctx := context.Background()
			_, err := s.handle(ctx, "initialize", M{"clientInfo": M{"name": name}})
			if err != nil {
				t.Fatal(err)
			}
			reply, err := s.handle(ctx, "tools/list", nil)
			if err != nil {
				t.Fatal(err)
			}
			list := jsonx.Array(jsonx.Map(reply)["tools"])
			if name != "codex-mcp-client" {
				if !jsonx.Equal(list, tools) || len(list) != 8 {
					t.Fatal("旧宿主工具有变化")
				}
				if jsonx.Map(jsonx.Map(list[0])["_meta"])["com.google.antigravity/ui"] == nil {
					t.Fatal("丢失反重力入口")
				}
				return
			}
			found := map[string]bool{}
			for _, item := range list {
				found[jsonx.String(jsonx.Map(item)["name"])] = true
			}
			for _, op := range []string{"preview_scene", "open_tuner", "wait_for_handoff", "render_approved", "get_tuner_state", "set_tuner_state"} {
				if !found[op] {
					t.Fatal(op)
				}
			}
			if found["tuner_api"] {
				t.Fatal("暴露了内部工具")
			}
		})
	}
}
