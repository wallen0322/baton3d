// Package web assembles self-contained pages for both MCP Apps and the local browser.
package web

import (
	"embed"
	"os"
	"path/filepath"
	"strings"
)

//go:embed panel/* codex/* dev/host.html vendor/three.min.js vendor/three.LICENSE.txt
var assets embed.FS

// Asset reads a source checkout first so UI edits are visible on refresh.
// Callers supply fixed asset names, never HTTP request paths.
func Asset(root, name string) []byte {
	if b, err := os.ReadFile(filepath.Join(root, "web", filepath.FromSlash(name))); err == nil {
		return b
	}
	b, err := assets.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return b
}

func script(root, name string) string {
	return strings.ReplaceAll(string(Asset(root, name)), "</script", "<\\/script")
}

func Panel(root string) string {
	license := string(Asset(root, "vendor/three.LICENSE.txt"))
	three := "<script>/*!\n" + license + "*/\n" + script(root, "vendor/three.min.js") + "</script>"
	return strings.NewReplacer(
		"<!--THREE-->", three,
		"<!--LOGO-->", string(Asset(root, "panel/logo.svg")),
		"<!--PANEL_CSS-->", string(Asset(root, "panel/panel.css")),
		"<!--PANEL_JS-->", script(root, "panel/panel.js"),
	).Replace(string(Asset(root, "panel/index.html")))
}
