package server

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"baton3d/internal/config"
	"baton3d/internal/jsonx"
	"baton3d/web"
)

// The HTTP identity check needs equality, never a path supplied by another process.
func workspaceID(root string) string {
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	if runtime.GOOS == "windows" {
		root = strings.ToLower(root)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(root))))
}

// LocalPort validates the endpoint before the client sends a request.
func LocalPort(endpoint string) (int, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return 0, errors.New("请使用只含本机地址和端口的 Baton3D 服务地址")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("本机服务端口无效")
	}
	return port, nil
}

// A loopback service must never forward reviews or handoff tokens to another URL.
func LocalRequest(client *http.Client, req *http.Request) (*http.Response, error) {
	local := *client
	local.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return local.Do(req)
}

// CheckEndpoint prevents a stale service from rendering into a different workspace.
// It deliberately avoids loading a scene or starting Blender.
func CheckEndpoint(ctx context.Context, client *http.Client, endpoint, root string) error {
	if _, err := LocalPort(endpoint); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"/api/identity", nil)
	if err != nil {
		return err
	}
	resp, err := LocalRequest(client, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if err != nil {
		return err
	}
	data, _ := jsonx.Decode(raw)
	id := jsonx.Map(data)
	if resp.StatusCode != http.StatusOK || id["name"] != "baton3d" || id["version"] != config.Version {
		return fmt.Errorf("%s 正在运行其他服务或旧版程序，请停止旧服务或更换端口", endpoint)
	}
	if id["workspace_id"] != workspaceID(root) {
		return fmt.Errorf("%s 上的 Baton3D 使用另一个工作目录，请检查 --dir 或更换端口", endpoint)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	body := jsonx.Encode(v)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write(body)
}

func writeHTML(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(body)
}

func NewHandler(app *App, port int) http.Handler {
	return newHandler(app, port, newRounds(app), false)
}

// In isolated Codex sessions, only the in-process MCP client can create or
// collect a review. The browser only needs its two pages and its token-bound API.
type ReviewCall func(context.Context, string, M) (M, error)

func NewReviewHandler(app *App, port int) (http.Handler, ReviewCall) {
	rs := newRounds(app)
	return newHandler(app, port, rs, true), rs.api
}

func newHandler(app *App, port int, rounds *rounds, reviewOnly bool) http.Handler {
	id := workspaceID(app.root)
	hosts := map[string]bool{fmt.Sprintf("127.0.0.1:%d", port): true, fmt.Sprintf("localhost:%d", port): true}
	origins := map[string]bool{fmt.Sprintf("http://127.0.0.1:%d", port): true, fmt.Sprintf("http://localhost:%d", port): true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		defer func() { // 面板定义写错等意外不该把服务带倒
			if p := recover(); p != nil {
				writeJSON(w, 500, M{"error": fmt.Sprint("内部错误：", p)})
			}
		}()
		origin := r.Header.Get("Origin")
		if !hosts[r.Host] || (origin != "" && !origins[origin]) || r.Header.Get("Sec-Fetch-Site") == "cross-site" && strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSON(w, 403, M{"error": "只接受本机页面的请求"})
			return
		}
		path := r.URL.Path
		if reviewOnly && path != "/codex" && path != "/codex/tune" && path != "/api/identity" {
			op, ok := strings.CutPrefix(path, "/api/codex/")
			if !ok || op == "open" || receiverOnly(op) {
				writeJSON(w, http.StatusNotFound, M{"error": "not found"})
				return
			}
		}
		switch {
		case r.Method == http.MethodGet && path == "/api/identity":
			writeJSON(w, http.StatusOK, M{"name": "baton3d", "version": config.Version, "workspace_id": id})
		case r.Method == http.MethodGet && (path == "/codex" || path == "/codex/tune"):
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
			html := string(web.Asset(app.home, "codex/review.html"))
			if path == "/codex/tune" {
				html = web.Panel(app.home)
			}
			writeHTML(w, []byte(strings.Replace(html, "<!--CODEX-->", "<script>"+string(web.Asset(app.home, "codex/client.js"))+"</script>", 1)))
		case r.Method == http.MethodGet && (path == "/" || path == "/panel.html"):
			writeHTML(w, []byte(web.Panel(app.home)))
		case r.Method == http.MethodGet && path == "/dev/host":
			writeHTML(w, web.Asset(app.home, "dev/host.html"))
		case r.Method == http.MethodGet && path == "/api/panel":
			serveAPI(w, app, "load", M{})
		case r.Method == http.MethodPost && strings.HasPrefix(path, "/api/"):
			if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
				writeJSON(w, http.StatusUnsupportedMediaType, M{"error": "请使用 JSON"})
				return
			}
			raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
			if err != nil {
				writeJSON(w, 500, M{"error": "请求太大或没有读完"})
				return
			}
			body := M{}
			if len(strings.TrimSpace(string(raw))) > 0 {
				parsed, err := jsonx.Decode(raw)
				if err != nil {
					writeJSON(w, 500, M{"error": "请求不是合法的 JSON"})
					return
				}
				body = jsonx.Map(parsed)
				if body == nil {
					body = M{}
				}
			}
			if op, ok := strings.CutPrefix(path, "/api/codex/"); ok {
				data, err := rounds.api(r.Context(), op, body)
				respond(w, data, err)
				return
			}
			serveAPI(w, app, path[len("/api/"):], body)
		default:
			writeJSON(w, 404, M{"error": "not found"})
		}
	})
}

func serveAPI(w http.ResponseWriter, app *App, name string, body M) {
	out, err := app.API(name, body)
	if data := jsonx.Map(out); jsonx.Bool(data["empty"]) {
		out = M{"empty": true, "scenes": []any{}, "text": "请在当前工作区的 scenes/<id>/ 目录创建工程和 panel.json。"}
	}
	respond(w, out, err)
}

func respond(w http.ResponseWriter, out any, err error) {
	switch {
	case errors.Is(err, errNoSuchOp):
		writeJSON(w, 404, M{"error": err.Error()})
	case err != nil:
		writeJSON(w, 500, M{"error": err.Error()})
	default:
		writeJSON(w, 200, out)
	}
}
