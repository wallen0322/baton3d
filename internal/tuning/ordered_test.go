package tuning

import (
	"reflect"
	"testing"

	"baton3d/internal/jsonx"
)

func TestOrderedDecode(t *testing.T) {
	v, err := DecodeOrdered([]byte(`{"z": 1, "a": {"y": [1, {"q": 2, "b": 3}], "c": null}, "m": "文字"}`))
	if err != nil {
		t.Fatal(err)
	}
	m := jsonx.Map(v)
	if got := keysOf(m); !reflect.DeepEqual(got, []string{"z", "a", "m"}) {
		t.Errorf("最外层的先后 %v", got)
	}
	inner := jsonx.Map(jsonx.Array(jsonx.Map(m["a"])["y"])[1])
	if got := keysOf(inner); !reflect.DeepEqual(got, []string{"q", "b"}) {
		t.Errorf("里层的先后 %v", got)
	}
	plain, _ := jsonx.Decode([]byte(`{"z": 1, "a": {"y": [1, {"q": 2, "b": 3}], "c": null}, "m": "文字"}`))
	if !jsonx.Equal(v, plain) {
		t.Errorf("内容和普通读法不一样")
	}
	if got := string(jsonx.ASCII(M{"t": "中文😀<a>"})); got != `{"t":"\u4e2d\u6587\ud83d\ude00<a>"}` {
		t.Errorf("asciiJSON = %s", got)
	}
}
