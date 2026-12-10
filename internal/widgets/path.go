package widgets

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// A JSON path is dot-separated keys; a number picks an array element
// ("data.0.name", or "data[0].name"). Keys are matched exactly.

// maxText caps a custom field's text: a short value, not a dump.
const maxText = 120

// secretWords: a custom path with a part like these is refused, so no stored
// or relayed secret ends up on a card (decision 0065: Seerr returns the
// Sonarr and Radarr keys, for one).
var secretWords = []string{"key", "password", "passwd", "pass", "token", "secret", "apikey", "auth", "cookie",
	"session", "credential", "sid"}

// ErrPath is a path that can't be used.
var ErrPath = errors.New("widgets: bad path")

// splitPath splits a path into its parts.
func splitPath(p string) ([]string, error) {
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(p, "$.")
	p = strings.ReplaceAll(p, "[", ".")
	p = strings.ReplaceAll(p, "]", "")
	if p == "" {
		return nil, fmt.Errorf("%w: empty", ErrPath)
	}
	parts := strings.Split(p, ".")
	for _, s := range parts {
		if s == "" {
			return nil, fmt.Errorf("%w: an empty part in %q", ErrPath, p)
		}
	}
	return parts, nil
}

// Lookup follows a path into a decoded JSON value. ok is false when a part
// is missing.
func Lookup(v any, path string) (any, bool) {
	parts, err := splitPath(path)
	if err != nil {
		return nil, false
	}
	return lookupParts(v, parts)
}

func lookupParts(v any, parts []string) (any, bool) {
	for _, p := range parts {
		switch x := v.(type) {
		case map[string]any:
			n, ok := x[p]
			if !ok {
				return nil, false
			}
			v = n
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(x) {
				return nil, false
			}
			v = x[i]
		default:
			return nil, false
		}
	}
	return v, true
}

// CheckCustomPath refuses a path that can't be a custom field's: empty,
// too long, or with a part that looks like a secret.
func CheckCustomPath(path string) error {
	if len(path) > 200 {
		return fmt.Errorf("%w: longer than 200 characters", ErrPath)
	}
	parts, err := splitPath(path)
	if err != nil {
		return err
	}
	for _, p := range parts {
		norm := strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(p))
		for _, w := range secretWords {
			if strings.Contains(norm, w) {
				return fmt.Errorf("%w: %q looks like it holds a secret, so it can't be shown", ErrPath, p)
			}
		}
	}
	return nil
}

// scalar checks a custom field's value: a number or a short text, never an
// object or a list.
func scalar(v any) (any, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case float64, bool:
		return x, nil
	case string:
		if len(x) > maxText {
			return nil, fmt.Errorf("the value is %d characters long: only short text can be shown", len(x))
		}
		return x, nil
	case map[string]any:
		return nil, errors.New("the path leads to an object: pick one value inside it")
	case []any:
		return nil, errors.New("the path leads to a list: pick one element (like items.0.name)")
	}
	return nil, fmt.Errorf("a %T can't be shown", v)
}

// num reads a number: a JSON number, or text holding one.
func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// get is Lookup on a doc, for field functions.
func get(d Docs, doc, path string) any {
	v, ok := d[doc]
	if !ok {
		return nil
	}
	if path == "" {
		return v
	}
	out, _ := Lookup(v, path)
	return out
}

// getNum reads a number from a doc; missing → error.
func getNum(d Docs, doc, path string) (float64, error) {
	v := get(d, doc, path)
	f, ok := num(v)
	if !ok {
		return 0, fmt.Errorf("%s: no number at %q", doc, path)
	}
	return f, nil
}

// list returns a doc (or a path in it) as an array.
func list(d Docs, doc, path string) ([]any, error) {
	v := get(d, doc, path)
	a, ok := v.([]any)
	if !ok {
		if v == nil {
			return nil, fmt.Errorf("%s: no list at %q", doc, path)
		}
		return nil, fmt.Errorf("%s: %q isn't a list", doc, path)
	}
	return a, nil
}

// objs returns the objects of a list (others skipped).
func objs(a []any) []map[string]any {
	out := make([]map[string]any, 0, len(a))
	for _, v := range a {
		if m, ok := v.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// sumOf adds a numeric key over a list's objects.
func sumOf(a []any, key string) float64 {
	var s float64
	for _, m := range objs(a) {
		if f, ok := num(m[key]); ok {
			s += f
		}
	}
	return s
}

// countWhere counts a list's objects matching ok.
func countWhere(a []any, ok func(map[string]any) bool) float64 {
	n := 0
	for _, m := range objs(a) {
		if ok(m) {
			n++
		}
	}
	return float64(n)
}

// str reads a string key of an object.
func str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// truthy is JavaScript's truthiness for a JSON value.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	}
	return true
}

// pct is a/b as a percentage; b == 0 → 0.
func pct(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b * 100
}

// pathField is a Field.Value that reads a number at path in doc.
func pathNum(doc, path string) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) { return getNum(d, doc, path) }
}

// lenOf is a Field.Value counting a list.
func lenOf(doc, path string) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) {
		a, err := list(d, doc, path)
		if err != nil {
			return nil, err
		}
		return float64(len(a)), nil
	}
}
