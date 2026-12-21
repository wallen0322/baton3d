package tuning

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sync"

	"baton3d/internal/jsonx"
)

// ---------- 保留 JSON 里键的先后 ----------
// 面板定义里一个选项可以同时设好几个属性，写进工程时按文件里的先后来。Go 的 map 不记先后，所以读面板时另外记一份。

var keyOrder = struct {
	sync.RWMutex
	of map[uintptr][]string
}{of: map[uintptr][]string{}}

func DecodeOrdered(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	v, err := orderedValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("JSON 后面还有多余的内容")
	}
	return v, nil
}

func orderedValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	if delim == '[' {
		out := []any{}
		for dec.More() {
			v, err := orderedValue(dec)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		_, err := dec.Token()
		return out, err
	}
	out, keys := M{}, []string{}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, err
		}
		v, err := orderedValue(dec)
		if err != nil {
			return nil, err
		}
		name := jsonx.String(k)
		if _, seen := out[name]; !seen {
			keys = append(keys, name)
		}
		out[name] = v
	}
	keyOrder.Lock()
	keyOrder.of[reflect.ValueOf(out).Pointer()] = keys
	keyOrder.Unlock()
	_, err = dec.Token()
	return out, err
}

// keysOf：这个对象的键，按文件里写的先后；不是从文件读来的就按字母序。
func keysOf(m M) []string {
	keyOrder.RLock()
	keys, ok := keyOrder.of[reflect.ValueOf(m).Pointer()]
	keyOrder.RUnlock()
	if ok && len(keys) == len(m) {
		return keys
	}
	return jsonx.SortedKeys(m)
}

// Values：{属性路径: 值}，记着先后。工作进程按这个先后写进工程。
type Values struct {
	keys []string
	m    M
}

func (v *Values) set(path string, value any) {
	if v.m == nil {
		v.m = M{}
	}
	if _, ok := v.m[path]; !ok {
		v.keys = append(v.keys, path)
	}
	v.m[path] = value
}

func (v Values) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range v.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.Write(jsonx.Encode(k))
		buf.WriteByte(':')
		buf.Write(jsonx.Encode(v.m[k]))
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func (v Values) SortedPaths() []string { return jsonx.SortedKeys(v.m) }

// cacheKey：同一组值得到同一个字符串，和先后无关。
func (v Values) CacheKey() string {
	if v.m == nil {
		return "{}"
	}
	return string(jsonx.Encode(v.m))
}

func (v Values) Get(path string) any { return v.m[path] }
