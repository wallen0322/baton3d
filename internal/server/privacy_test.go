package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewBrowserAndReceiverAreSeparate(t *testing.T) {
	root := t.TempDir()
	app, err := New(root, false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h, call := NewReviewHandler(app, 8771)
	for _, path := range []string{"/", "/api/panel", "/api/load", "/dev/host",
		"/api/codex/open", "/api/codex/inspect", "/api/codex/wait", "/api/codex/ack", "/api/codex/approve"} {
		method := http.MethodPost
		if path == "/" || path == "/api/panel" || path == "/dev/host" {
			method = http.MethodGet
		}
		req := httptest.NewRequest(method, "http://127.0.0.1:8771"+path, nil)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	// The MCP receiver can still open a review and get a useful empty-project message.
	if _, err := call(context.Background(), "open", M{}); err == nil || !strings.Contains(err.Error(), "panel.json") {
		t.Fatalf("in-process review: %v", err)
	}
}

func TestHTTPPrivacy(t *testing.T) {
	root := filepath.Join(t.TempDir(), "private-workspace-name")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	app, err := New(root, false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	h := NewHandler(app, 8770)
	for _, path := range []string{"/api/identity", "/api/panel"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost:8770"+path, nil))
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "private-workspace-name") {
			t.Fatalf("unexpected workspace disclosure at %s", path)
		}
	}
	for _, media := range []string{"", "text/plain", "application/json-other"} {
		req := httptest.NewRequest("POST", "http://localhost:8770/api/load", nil)
		req.Header.Set("Content-Type", media)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnsupportedMediaType {
			t.Errorf("media type %q: %d", media, w.Code)
		}
	}
}

func TestLocalEndpointPolicy(t *testing.T) {
	for _, host := range []string{"https://example.org:8770", "http://0.0.0.0:8770", "http://localhost:0", "http://localhost:8770/path", "http://user@localhost:8770"} {
		if _, err := LocalPort(host); err == nil {
			t.Errorf("accepted %q", host)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/identity" {
			t.Error("followed a redirect")
			return
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	if err := CheckEndpoint(context.Background(), srv.Client(), srv.URL, t.TempDir()); err == nil {
		t.Fatal("accepted redirect")
	}
}

func TestSceneFileIsWorkspaceRelative(t *testing.T) {
	root := testWorkspace(t)
	for _, name := range []string{"../elsewhere.blend", "/outside.blend", "C:/another/scene.blend", "scenes/first/other.txt"} {
		if err := os.WriteFile(filepath.Join(root, "scenes", "first", "panel.json"), []byte(`{"blend":"`+name+`"}`), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := New(root, false, "first"); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}
