// Package jsonx handles dynamic JSON values shared by the panel and the two transports.
package jsonx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Object 是一段 JSON 对象。面板定义和面板状态都是场景作者写的自由结构，所以按动态 JSON 处理，不为它们定死类型。
type Object = map[string]any

func Map(v any) Object    { m, _ := v.(Object); return m }
func Array(v any) []any   { a, _ := v.([]any); return a }
func String(v any) string { s, _ := v.(string); return s }
func Bool(v any) bool     { b, _ := v.(bool); return b }
func IsNumber(v any) bool { _, ok := Number(v); return ok }
func Float(v any) float64 { f, _ := Number(v); return f }

func Number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	}
	return 0, false
}

// FloatOr：m[key] 是数字就取它，不是就用缺省值。
func FloatOr(m Object, key string, def float64) float64 {
	if f, ok := Number(m[key]); ok {
		return f
	}
	return def
}

// Truthy：空的（没有、false、0、空字符串、空列表、空对象）算“没有”。
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case Object:
		return len(x) > 0
	}
	if f, ok := Number(v); ok {
		return f != 0
	}
	return true
}

// Equal：两段 JSON 的内容是否相同。空列表和没有元素的列表算相同，数字不分整数小数。
func Equal(a, b any) bool {
	if fa, ok := Number(a); ok {
		fb, ok2 := Number(b)
		return ok2 && fa == fb
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !Equal(x[i], y[i]) {
				return false
			}
		}
		return true
	case Object:
		y, ok := b.(Object)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, has := y[k]
			if !has || !Equal(v, w) {
				return false
			}
		}
		return true
	}
	return false
}

func SameKeys(a, b Object) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			return false
		}
	}
	return true
}

func SortedKeys(m Object) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Clone：深拷贝一段 JSON，之后两份互不影响。
func Clone(v any) any {
	switch x := v.(type) {
	case Object:
		out := make(Object, len(x))
		for k, w := range x {
			out[k] = Clone(w)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, w := range x {
			out[i] = Clone(w)
		}
		return out
	}
	return v
}

func Encode(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return []byte("null")
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}

func Indent(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
	return buf.Bytes()
}

// ASCII：只含 ASCII 的 JSON（非 ASCII 字符写成 \uXXXX）。发给 Blender 工作进程用，不受对端控制台编码影响。
func ASCII(v any) []byte {
	raw := Encode(v)
	var out strings.Builder
	out.Grow(len(raw))
	for _, r := range string(raw) {
		switch {
		case r < 0x80:
			out.WriteRune(r)
		case r >= 0x10000:
			r -= 0x10000
			fmt.Fprintf(&out, "\\u%04x\\u%04x", 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		default:
			fmt.Fprintf(&out, "\\u%04x", r)
		}
	}
	return []byte(out.String())
}

func Decode(raw []byte) (any, error) {
	var v any
	err := json.Unmarshal(raw, &v)
	return v, err
}

// RoundTo：保留几位小数。按十进制的精确值取舍，和 Python 的 round(x, n) 一致。
func RoundTo(x float64, digits int) float64 {
	f, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', digits, 64), 64)
	return f
}

// ParseNumber：数字，或者写成字符串的数字。
func ParseNumber(v any) (float64, bool) {
	if f, ok := Number(v); ok {
		return f, true
	}
	if s, ok := v.(string); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return f, err == nil
	}
	return 0, false
}

func Clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }

// EvenInt：四舍六入五成双，和 Python 的 round() 一致，保证两版写出来的数字一样。
func EvenInt(x float64) int { return int(math.RoundToEven(x)) }
