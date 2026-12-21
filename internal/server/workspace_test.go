package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Synthetic contracts exercise the state machine without loading any user projects.
func writeTestPanel(t *testing.T, root, id string) {
	t.Helper()
	dir := filepath.Join(root, "scenes", id)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	const panel = `{
		"title":"Test","blend":"scenes/test/scene.blend",
		"controls":[
			{"id":"color","type":"choice","default":"blue","options":[{"id":"blue"},{"id":"terracotta"}]},
			{"id":"brightness","type":"slider","default":50}
		]
	}`
	if err := os.WriteFile(filepath.Join(dir, "panel.json"), []byte(panel), 0644); err != nil {
		t.Fatal(err)
	}
}

func testWorkspace(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTestPanel(t, root, "first")
	writeTestPanel(t, root, "second")
	return root
}

func TestEmptyWorkspace(t *testing.T) {
	root := t.TempDir()
	t.Setenv("BATON3D_BLENDER", filepath.Join(root, "missing-blender"))
	app, err := New(root, false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	for _, op := range []string{"load", "get_state"} {
		out, err := app.API(op, M{})
		if err != nil || out.(M)["empty"] != true || out.(M)["workspace"] != root {
			t.Fatalf("%s: %v %v", op, out, err)
		}
	}
	if _, err := newRounds(app).open(M{}); err == nil || !strings.Contains(err.Error(), "panel.json") {
		t.Fatalf("empty review: %v", err)
	}
	writeTestPanel(t, root, "created")
	// Discovery must work without restarting. A failed Blender probe must be retried.
	for i := 0; i < 2; i++ {
		if _, err := app.API("load", M{}); err == nil || !strings.Contains(err.Error(), "missing-blender") || app.sceneID != "created" {
			t.Fatalf("attempt %d: %s %v", i, app.sceneID, err)
		}
	}
}
