package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/homeyaml"
	"github.com/Bestbow35/rackward/internal/store"
)

// What the check lets through the save takes, and what it doesn't changes
// nothing (issue 53).
func TestHomeYAMLCheckIsTheSaves(t *testing.T) {
	l := newTokenLab(t, func(d *Deps) { d.Widgets = widgetSetup(t, d.Data.(*store.Store)) })
	send := func(method, path, doc string) (int, homeyaml.Plan, string) {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"yaml": doc})
		resp, body := do(t, l.c, method, l.url+path, string(b))
		var p homeyaml.Plan
		_ = json.Unmarshal([]byte(body), &p)
		return resp.StatusCode, p, body
	}
	now := func() string {
		_, body := do(t, l.c, "GET", l.url+"/api/home/yaml", "")
		return decode[struct {
			YAML string `json:"yaml"`
		}](t, body).YAML
	}
	before := now()
	notes := func(from, n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "          - {kind: note, settings: {text: \"note %d\"}}\n", from+i)
		}
		return b.String()
	}
	card := func(widgets string) string {
		return "groups:\n  - name: New group\n    cards:\n      - name: New card\n        url: http://10.0.0.77/\n        widgets:\n" + widgets
	}
	for name, doc := range map[string]string{
		"a widget without its key": card("          - {kind: prowlarr, url: \"http://10.0.0.20:9696\"}\n"),
		"an unknown key":           card("          - {kind: note, settings: {text: hi}, keys: {version: \"1\"}}\n"),
		"an unknown setting":       card("          - {kind: note, settings: {text: hi, shade: red}}\n"),
		"too many widgets":         card(notes(0, store.MaxWidgetsPerTile+1)),
		"the info strip":           "info:\n  - kind: datetime\n  - kind: widget\n    widget: {kind: prowlarr, url: \"http://10.0.0.20:9696\"}\n",
	} {
		if _, p, body := send("POST", "/api/home/yaml/check", doc); len(p.Problems) == 0 {
			t.Errorf("%s passes the check: %s", name, body)
		}
		if code, _, body := send("PUT", "/api/home/yaml", doc); code != http.StatusBadRequest {
			t.Errorf("%s: saved with %d %s", name, code, body)
		}
		if now() != before {
			t.Fatalf("%s: refused, and Home changed", name)
		}
	}
	// A full card's widgets can all be replaced at once.
	for i := range 2 {
		doc := card(notes(100*i, store.MaxWidgetsPerTile))
		if _, p, body := send("POST", "/api/home/yaml/check", doc); len(p.Problems) > 0 {
			t.Fatalf("full card %d: %s", i, body)
		}
		if code, p, body := send("PUT", "/api/home/yaml", doc); code != http.StatusOK || len(p.Problems) > 0 {
			t.Errorf("full card %d: %d %s", i, code, body)
		}
	}
	// And a full info strip.
	for i := range 2 {
		doc := "info:\n" + strings.Repeat("  - kind: datetime\n", store.MaxInfoItems)
		if code, p, body := send("PUT", "/api/home/yaml", doc); code != http.StatusOK || len(p.Problems) > 0 {
			t.Errorf("full strip %d: %d %s", i, code, body)
		}
	}
}
