package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"baton3d/internal/jsonx"
	"baton3d/web"
)

func testRound(t *testing.T, rs *rounds) *round {
	t.Helper()
	r := &round{scene: "first", title: "测试", epoch: rs.app.sceneEpoch, state: rs.app.base, initial: rs.app.base}
	if err := rs.add(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRoundIsolationAndReceipt(t *testing.T) {
	rs := newRounds(&App{})
	a, b := testRound(t, rs), testRound(t, rs)
	ctx := context.Background()
	if _, err := rs.api(ctx, "wait", M{"session": a.page, "seconds": 0}); err == nil {
		t.Fatal("页面不应有接收权限")
	}
	if _, err := rs.api(ctx, "cancel", M{"token": a.receiver}); err == nil {
		t.Fatal("接收端不应代用户确认")
	}
	if _, err := rs.api(ctx, "ack", M{"session": a.receiver}); err == nil {
		t.Fatal("不能提前确认")
	}
	if _, err := rs.api(ctx, "cancel", M{"token": b.page}); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.api(ctx, "cancel", M{"token": b.page}); err == nil {
		t.Fatal("禁止重复提交")
	}
	if got, err := a.wait(ctx, time.Millisecond, 0); err != nil || got["action"] != "waiting" {
		t.Fatal("错收其他会话", got, err)
	}
	if jsonx.Bool(b.status()["received"]) {
		t.Fatal("保存不代表已接收")
	}
	got, err := b.wait(ctx, time.Second, 0)
	if err != nil || got["action"] != "cancelled" {
		t.Fatal(got, err)
	}
	// 接收端断线没有回执时，重新连接仍能取到相同材料。
	if got, err = b.wait(ctx, time.Second, 0); err != nil || got["action"] != "cancelled" {
		t.Fatal(got, err)
	}
	for _, ok := range []bool{true, false} {
		ack, err := rs.api(ctx, "ack", M{"session": b.receiver, "revision": 1})
		if err != nil || ack["received"] != ok {
			t.Fatal(ack, err)
		}
	}
	if got, err = b.wait(ctx, time.Second, 0); err != nil || got["action"] != "received" {
		t.Fatal("重复交接", got, err)
	}
}

func TestWaitAndCancel(t *testing.T) {
	rs := newRounds(&App{})
	r := testRound(t, rs)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := r.wait(ctx, time.Second, 0); done <- err }()
	end := time.Now().Add(time.Second)
	for !jsonx.Bool(r.status()["waiting"]) && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
	}
	if _, err := r.wait(ctx, time.Millisecond, 0); err == nil {
		t.Fatal("同时有第二个接收端")
	}
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatal(err)
	}
	if jsonx.Bool(r.status()["waiting"]) {
		t.Fatal("取消后仍显示在线")
	}
	if err := r.begin(0); err != nil {
		t.Fatal(err)
	}
	r.complete(nil, context.DeadlineExceeded)
	if err := r.begin(0); err != nil {
		t.Fatal("出图失败后必须允许重试")
	}
	r.complete(M{"action": "final", "path": "成品.png"}, nil)
	if got, err := r.wait(context.Background(), time.Second, 0); err != nil || got["path"] != "成品.png" {
		t.Fatal(got, err)
	}
}

func TestRoundSingleSubmit(t *testing.T) {
	rs := newRounds(&App{})
	r := testRound(t, rs)
	var wg sync.WaitGroup
	ok := make(chan bool, 20)
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r.begin(0) == nil {
				ok <- true
				r.complete(M{"action": "handoff"}, nil)
			}
		}()
	}
	wg.Wait()
	if len(ok) != 1 {
		t.Fatal("交接了", len(ok), "次")
	}
}

func TestRoundStateAndScene(t *testing.T) {
	a, err := New(testWorkspace(t), false, "first")
	if err != nil {
		t.Fatal(err)
	}
	rs := newRounds(a)
	r := testRound(t, rs)
	ctx := context.Background()
	next := jsonx.Clone(a.base).(M)
	next["color"] = "terracotta"
	if _, err := rs.api(ctx, "sync", M{"state": next, "token": r.page}); err != nil {
		t.Fatal(err)
	}
	if !jsonx.Equal(r.initial, a.base) || jsonx.Equal(r.state, a.base) || !jsonx.Equal(a.base, a.state) {
		t.Fatal("草稿覆盖了初版或原宿主")
	}
	got, err := rs.api(ctx, "inspect", M{"session": r.receiver})
	if err != nil || jsonx.Map(got["state"])["color"] != "terracotta" {
		t.Fatal(got, err)
	}
	if _, err := rs.api(ctx, "handoff", M{"state": a.base, "token": r.page}); err == nil {
		t.Fatal("空白提交")
	}
	if err := a.use("second"); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.api(ctx, "handoff", M{"state": next, "token": r.page}); err == nil || !strings.Contains(err.Error(), "场景已经切换") {
		t.Fatal("错版", err)
	}
}

func TestRoundRoutes(t *testing.T) {
	h := NewHandler(&App{root: "."}, 8771)
	for _, tt := range []struct {
		path  string
		codex bool
	}{{"/", false}, {"/panel.html", false}, {"/codex", true}, {"/codex/tune", true}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:8771"+tt.path, nil))
		if w.Code != 200 || strings.Contains(w.Body.String(), string(web.Asset(".", "codex/client.js"))) != tt.codex {
			t.Fatal(tt.path, w.Code)
		}
		if !tt.codex && !strings.Contains(w.Body.String(), "rpc('ui/message'") {
			t.Fatal("旧宿主消息路径丢失")
		}
	}
	for _, origin := range []string{"https://example.com", "null", "http://127.0.0.1:8770"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "http://127.0.0.1:8771/api/codex/open", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatal(origin, w.Code)
		}
	}
}

func TestRepeatHandoffKeepsDraftAndOrder(t *testing.T) {
	a, err := New(testWorkspace(t), false, "first")
	if err != nil {
		t.Fatal(err)
	}
	rs := newRounds(a)
	r := testRound(t, rs)
	ctx := context.Background()
	if err := r.begin(0); err != nil {
		t.Fatal(err)
	}
	r.complete(M{"action": "handoff", "text": "第一次"}, nil)
	changed := jsonx.Clone(a.base).(M)
	changed["brightness"] = 82
	jsonx.Map(changed["_stage"])["pins"] = []any{M{"id": 1, "text": "改成玻璃", "on": "object", "world": nil}}
	if _, err := rs.api(ctx, "sync", M{"token": r.page, "state": changed}); err != nil {
		t.Fatal(err)
	}
	if !jsonx.Equal(changed, r.state) {
		t.Fatal("交接后仍应能保存调整")
	}
	if err := r.begin(0); err == nil {
		t.Fatal("旧页面重复提交")
	}
	if err := r.begin(1); err != nil {
		t.Fatal("必须可以提交第二版", err)
	}
	r.complete(M{"action": "handoff", "text": "第二次"}, nil)
	for i, text := range []string{"第一次", "第二次"} {
		out, err := r.wait(ctx, time.Second, i)
		if err != nil || out["text"] != text || out["revision"] != i+1 {
			t.Fatal("未按版本接收", out, err)
		}
		bad, err := rs.api(ctx, "ack", M{"session": r.receiver, "revision": i})
		if err != nil || jsonx.Bool(bad["received"]) {
			t.Fatal("旧回执影响新版本")
		}
		ack, err := rs.api(ctx, "ack", M{"session": r.receiver, "revision": i + 1})
		if err != nil || !jsonx.Bool(ack["received"]) {
			t.Fatal(ack, err)
		}
	}
	if got, err := r.wait(ctx, time.Millisecond, 2); err != nil || got["action"] != "waiting" {
		t.Fatal("无法再次等待", got, err)
	}
	if err := r.begin(2); err != nil {
		t.Fatal(err)
	}
	r.complete(M{"action": "final", "path": "jpg"}, nil)
	if got, err := r.wait(ctx, time.Second, 2); err != nil || got["action"] != "final" || got["revision"] != 3 {
		t.Fatal(got, err)
	}
}
