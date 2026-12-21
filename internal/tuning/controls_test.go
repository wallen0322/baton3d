package tuning

import (
	"math"
	"strings"
	"testing"

	"baton3d/internal/jsonx"
)

func TestControlMappingAndFeedback(t *testing.T) {
	raw := []byte(`{"controls":[
		{"id":"light","type":"slider","label":"亮度","left":"暗","right":"亮","default":50,
		 "bind":[{"path":"power","from":0,"to":10},{"path":"fill","from":[1,0,0],"to":[0,1,0]}]},
		{"id":"tone","type":"swatches","default":"base","options":[
		 {"id":"base","label":"白","set":{"color":[1,1,1,1]}}]},
		{"id":"label","type":"text","default":"A","path":"body"},
		{"id":"extra","type":"request"}
	]}`)
	loaded, err := DecodeOrdered(raw)
	if err != nil {
		t.Fatal(err)
	}
	panel := jsonx.Map(loaded)
	base := DefaultState(panel)
	state := jsonx.Clone(base).(M)
	state["tone"], state["label"], state["extra"] = "#808080", "B", []any{"增加细节"}
	for n := 0; n <= 100; n++ {
		state["light"] = float64(n)
		got, err := Resolve(panel, state)
		if err != nil {
			t.Fatal(err)
		}
		if math.Abs(jsonx.Float(got.Get("power"))-float64(n)/10) > 1e-9 {
			t.Fatalf("power at %d: %v", n, got.Get("power"))
		}
		want := []any{1 - float64(n)/100, float64(n) / 100, 0.0}
		if !jsonx.Equal(got.Get("fill"), want) || !jsonx.Equal(got.Get("color"), []any{0.2159, 0.2159, 0.2159, 1.0}) || got.Get("body") != "B" || got.Get("extra") != nil {
			t.Fatalf("values at %d: %s", n, jsonx.Encode(got))
		}
	}
	text, summary, err := Describe(panel, base, state, DescribeOptions{Note: "保留构图", Rules: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, note := range []string{"亮度", "增加细节", "保留构图", "#808080"} {
		if !strings.Contains(text, note) {
			t.Errorf("missing %q in feedback", note)
		}
	}
	if len(jsonx.Array(summary["changed"])) != 3 || !jsonx.Equal(base, DefaultState(panel)) {
		t.Fatal("feedback mutated the initial frame or miscounted controls")
	}
}

func TestInvalidContractAndChoice(t *testing.T) {
	for _, bad := range []string{`{} trailing`, `{} {}`, `{"broken":`} {
		if _, err := DecodeOrdered([]byte(bad)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	panel := M{"controls": []any{M{"id": "mode", "type": "choice", "options": []any{M{"id": "valid"}}}}}
	if _, err := Resolve(panel, M{"mode": "unknown"}); err == nil {
		t.Fatal("unknown choice accepted")
	}
}
