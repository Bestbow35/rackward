package all

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/diff"
)

// Whatever a broken device answers, reading it is an error or an incomplete
// snapshot, never a panic (decision 0131). Every fixture is parsed again with
// one part of it replaced by something no device should say.
func TestDamagedAnswersDontPanic(t *testing.T) {
	const root = "../../../testdata"
	kinds, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range kinds {
		parse, ok := collector.ParserFor(k.Name())
		if !ok {
			continue
		}
		dirs := []string{filepath.Join(root, k.Name())}
		subs, _ := os.ReadDir(dirs[0])
		for _, s := range subs {
			if s.IsDir() && s.Name() != "raw" {
				dirs = append(dirs, filepath.Join(dirs[0], s.Name()))
			}
		}
		for _, dir := range dirs {
			raw, err := collector.ReadRaw(dir)
			if err != nil {
				continue
			}
			if base, err := parse(k.Name(), raw); err != nil || base == nil {
				continue
			}
			t.Run(filepath.Join(k.Name(), filepath.Base(dir)), func(t *testing.T) {
				t.Parallel()
				for file, b := range raw {
					for what, body := range damaged(b) {
						bad := maps.Clone(raw)
						bad[file] = body
						if p := readAll(parse, k.Name(), bad); p != "" {
							t.Errorf("%s, %s: %s", file, what, p)
						}
					}
				}
			})
		}
	}
}

// readAll takes an answer through a whole cycle and returns the panic, if any.
func readAll(parse collector.ParseFunc, name string, raw collector.Raw) (panicked string) {
	defer func() {
		if p := recover(); p != nil {
			panicked = fmt.Sprintf("%v\n%s", p, debug.Stack())
		}
	}()
	s, err := parse(name, raw)
	if err != nil || s == nil {
		return ""
	}
	at := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	s.CollectedAt = at
	res := correlate.Correlate([]*collector.Snapshot{s})
	st, _ := diff.Diff(nil, res, diff.Options{Now: at, GoneAfter: 3})
	_, _ = diff.Diff(st, res, diff.Options{Now: at.Add(5 * time.Minute), GoneAfter: 3})
	return ""
}

// damaged returns variants of an answer: other content, cut off, and each
// kind of value in it (JSON) or line (text) replaced.
func damaged(b []byte) map[string][]byte {
	out := map[string][]byte{"empty": nil, "null": []byte("null"), "[]": []byte("[]"), "{}": []byte("{}"), "[null]": []byte("[null]"),
		"a string": []byte(`"x"`), "a web page": []byte("<html><body>502 Bad Gateway</body></html>"), "cut off": b[:len(b)/2]}
	var root any
	if json.Unmarshal(b, &root) != nil {
		lines := bytes.Split(b, []byte("\n"))
		for i, l := range lines {
			if i == 60 {
				break
			}
			for what, with := range map[string][]byte{"garbled": []byte("\xff\x00:::"), "without its value": l[:max(0, bytes.IndexAny(l, "=: ")+1)]} {
				lines[i] = with
				out[fmt.Sprintf("line %d %s", i, what)] = bytes.Join(lines, []byte("\n"))
			}
			lines[i] = l
		}
		return out
	}
	seen := map[string]bool{}
	var walk func(path string, v any, set func(any))
	walk = func(path string, v any, set func(any)) {
		if !seen[path] { // entries of a list share a path: the first one stands for all
			seen[path] = true
			for _, with := range []any{nil, "", -1.0, []any{nil}, map[string]any{}} {
				set(with)
				if nb, err := json.Marshal(root); err == nil {
					out[fmt.Sprintf("%s = %#v", path, with)] = nb
				}
			}
			set(v)
		}
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				walk(path+"."+k, child, func(n any) { x[k] = n })
			}
		case []any:
			for i := range x {
				walk(path+"[]", x[i], func(n any) { x[i] = n })
			}
		}
	}
	walk("$", root, func(n any) { root = n })
	return out
}
