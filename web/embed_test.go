package web

import (
	"strings"
	"testing"
)

func TestSelfContainedPanel(t *testing.T) {
	embedded := Panel(t.TempDir())
	if embedded != Panel("..") {
		t.Fatal("embedded assets do not match the source tree")
	}
	for _, required := range []string{"window.__tuner", "ui/update-model-context", "ui/message", "Copyright 2010-2021 Three.js Authors", "reload-scenes"} {
		if !strings.Contains(embedded, required) {
			t.Errorf("missing %q", required)
		}
	}
	for _, unresolved := range []string{"<!--PANEL_", "<!--LOGO-->", "<!--THREE-->", "<script src="} {
		if strings.Contains(embedded, unresolved) {
			t.Errorf("unresolved %q", unresolved)
		}
	}
}
