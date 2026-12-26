package widgets

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// Whatever an app answers, reading its widget is an error or an empty value,
// never a panic (decision 0131).
func TestDamagedAnswersDontPanic(t *testing.T) {
	for _, d := range All() {
		f := loadFixture(t, d.Slug)
		for key, body := range f.Answers {
			for _, with := range damaged(body) {
				bad := fixture{Conf: f.Conf, Answers: map[string]json.RawMessage{}}
				for k, v := range f.Answers {
					bad.Answers[k] = v
				}
				bad.Answers[key] = json.RawMessage(with)
				func() {
					defer func() {
						if p := recover(); p != nil {
							t.Errorf("%s: %s = %s: %v\n%s", d.Slug, key, with[:min(len(with), 200)], p, debug.Stack())
						}
					}()
					_, _, _ = readAnswers(t, d, bad)
				}()
			}
		}
	}
}

// damaged returns other content for an answer, and the answer with its lists
// holding null, and with its objects empty.
func damaged(b json.RawMessage) []string {
	out := []string{"null", "[]", "{}", "[null]", `"x"`}
	for _, with := range []any{[]any{nil}, map[string]any{}, nil} {
		var root any
		if json.Unmarshal(b, &root) != nil {
			return out
		}
		var walk func(v any) any
		walk = func(v any) any {
			switch x := v.(type) {
			case map[string]any:
				if _, ok := with.(map[string]any); ok && !hasNested(x) {
					return with
				}
				for k := range x {
					x[k] = walk(x[k])
				}
			case []any:
				if _, ok := with.([]any); ok && len(x) > 0 && !hasNested(x[0]) {
					return with
				}
				for i := range x {
					x[i] = walk(x[i])
				}
				if with != nil && len(x) > 0 {
					return append(x, nil)
				}
			default:
				if with == nil {
					return nil
				}
			}
			return v
		}
		if nb, err := json.Marshal(walk(root)); err == nil {
			out = append(out, string(nb))
		}
	}
	return out
}

func hasNested(v any) bool {
	m, _ := v.(map[string]any)
	for _, x := range m {
		switch x.(type) {
		case map[string]any, []any:
			return true
		}
	}
	return false
}

// The calculation UrBackup asks for has a limit: the number comes from
// whatever answers at that address.
func TestUrBackupRoundsAreLimited(t *testing.T) {
	d, _ := Get("urbackup")
	f := loadFixture(t, "urbackup")
	key := ""
	for k, b := range f.Answers {
		if strings.Contains(string(b), "rnd") {
			key = k
		}
	}
	if key == "" {
		t.Fatal("no salt answer in the fixture")
	}
	f.Answers[key] = json.RawMessage(`{"salt":"s4lt","rnd":"r4nd","pbkdf2_rounds":2000000000}`)
	start := time.Now()
	_, _, err := readAnswers(t, d, f)
	if err == nil || !strings.Contains(err.Error(), "impossible") || time.Since(start) > 3*time.Second {
		t.Errorf("after %s: %v", time.Since(start), err)
	}
}

type panickyReader struct{ fixedReader }

func (p *panickyReader) Read(ctx context.Context, w store.HomeWidget) ([]Value, error) {
	if w.ID == 1 {
		var none []int
		return nil, fmt.Errorf("%d", none[w.ID])
	}
	return p.fixedReader.Read(ctx, w)
}

// A bug in one widget shows on that widget; the others and Rackward go on.
func TestOneWidgetsPanicStaysThere(t *testing.T) {
	st := &memStore{ws: map[int64]store.HomeWidget{1: {ID: 1, Slug: "sonarr", Interval: 60}, 2: {ID: 2, Slug: "radarr", Interval: 60}}, next: 2}
	l := &Loop{Store: st, Reader: &panickyReader{}, Log: slog.New(slog.DiscardHandler),
		Config: func(w store.HomeWidget) Config { return Config{ID: w.ID, Slug: w.Slug} }}
	l.Watching()
	l.Round(context.Background())
	v := l.Values()
	if v[1].Error == "" || strings.Contains(v[1].Error, "goroutine") || v[2].Error != "" || len(v[2].Values) != 1 {
		t.Errorf("values: %+v", v)
	}
}
