package configs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// JSON renders a decoded JSON value (any of map[string]any, []any, string,
// float64/json.Number, bool, nil) as indented JSON with object keys sorted,
// masking every string or number under a secret field name, and drop
// removes fields (runtime state that isn't config). It returns the text and
// how many values it masked.
func JSON(v any, drop func(key string) bool) (string, int) {
	r := &renderer{drop: drop}
	r.value(v, "", 0)
	r.b.WriteByte('\n')
	return r.b.String(), r.masked
}

type renderer struct {
	b      bytes.Buffer
	drop   func(string) bool
	masked int
}

func (r *renderer) indent(n int) {
	for range n {
		r.b.WriteString("  ")
	}
}

func (r *renderer) value(v any, field string, depth int) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			if r.drop != nil && r.drop(k) {
				continue
			}
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if len(keys) == 0 {
			r.b.WriteString("{}")
			return
		}
		r.b.WriteString("{\n")
		for i, k := range keys {
			r.indent(depth + 1)
			kb, _ := json.Marshal(k)
			r.b.Write(kb)
			r.b.WriteString(": ")
			r.value(x[k], k, depth+1)
			if i < len(keys)-1 {
				r.b.WriteByte(',')
			}
			r.b.WriteByte('\n')
		}
		r.indent(depth)
		r.b.WriteByte('}')
	case []any:
		if len(x) == 0 {
			r.b.WriteString("[]")
			return
		}
		if scalars(x) && !IsSecret(field) {
			parts := make([]string, len(x))
			for i, e := range x {
				b, _ := json.Marshal(e)
				parts[i] = string(b)
			}
			if one := "[" + strings.Join(parts, ", ") + "]"; len(one) <= 100 {
				r.b.WriteString(one)
				return
			}
		}
		r.b.WriteString("[\n")
		for i, e := range x {
			r.indent(depth + 1)
			r.value(e, field, depth+1)
			if i < len(x)-1 {
				r.b.WriteByte(',')
			}
			r.b.WriteByte('\n')
		}
		r.indent(depth)
		r.b.WriteByte(']')
	default:
		if field != "" && IsSecret(field) && x != nil && x != "" {
			if _, isBool := x.(bool); !isBool {
				r.masked++
				b, _ := json.Marshal(Mask(field, fmt.Sprint(x)))
				r.b.Write(b)
				return
			}
		}
		b, _ := json.Marshal(x)
		r.b.Write(b)
	}
}

func scalars(xs []any) bool {
	for _, x := range xs {
		switch x.(type) {
		case map[string]any, []any:
			return false
		}
	}
	return true
}

// Decode parses JSON into the generic form JSON renders (numbers kept as
// written).
func Decode(b []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// KV renders "key: value" lines sorted by key (Proxmox's guest config
// layout), masking secret keys. Multi-line values are indented.
func KV(m map[string]string) (string, int) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	n := 0
	for _, k := range keys {
		v := m[k]
		if IsSecret(k) && v != "" {
			v = Mask(k, v)
			n++
		}
		v = strings.ReplaceAll(strings.TrimRight(v, "\n"), "\n", "\n  ")
		fmt.Fprintf(&b, "%s: %s\n", k, v)
	}
	return b.String(), n
}
