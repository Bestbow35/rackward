package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// Decision 0105: delete a card whose widget holds a key, restore the version saved before, and the card, the
// widget and a key that opens are back. The list says what a restore changes, never an address or a key.
func TestHomeVersionsAPI(t *testing.T) {
	var ws WidgetSetup
	l := newTokenLab(t, func(d *Deps) { ws = widgetSetup(t, d.Data.(*store.Store)); d.Widgets = ws })
	ctx := context.Background()
	resp, body := do(t, l.c, "POST", l.url+"/api/home/links", `{"name":"Downloads","url":"http://10.0.0.31:8989","category":"Media"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("link: %d %s", resp.StatusCode, body)
	}
	link := decode[map[string]string](t, body)["key"]
	const key = "VERSION-KEY-5c1"
	resp, body = do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"`+link+`","slug":"sonarr","url":"http://10.0.0.31:8989","secrets":{"key":"`+key+`"}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("widget: %d %s", resp.StatusCode, body)
	}
	id := decode[map[string]int64](t, body)["id"]
	sealed, _ := l.st.HomeWidget(ctx, id)

	// Only a preset is saved by the page itself.
	if resp, _ := do(t, l.c, "POST", l.url+"/api/home/versions", `{"cause":"restore"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("cause restore from the page: %d", resp.StatusCode)
	}
	if resp, body := do(t, l.c, "POST", l.url+"/api/home/versions", `{"cause":"preset"}`); resp.StatusCode != 200 || !strings.Contains(body, `"saved":true`) {
		t.Fatalf("save: %d %s", resp.StatusCode, body)
	}
	// The card goes, with its widget.
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/home/tiles/"+link, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if list, _ := ws.Manager.List(ctx); len(list) != 0 {
		t.Fatalf("the widget stayed: %+v", list)
	}

	resp, body = do(t, l.c, "GET", l.url+"/api/home/versions", "")
	if resp.StatusCode != 200 {
		t.Fatalf("list: %d %s", resp.StatusCode, body)
	}
	for _, bad := range []string{key, sealed.Secrets["key"], "10.0.0.31", `"data"`, "tables"} {
		if strings.Contains(body, bad) {
			t.Errorf("the list carries %q: %s", bad, body)
		}
	}
	list := decode[[]HomeVersionDTO](t, body)
	if len(list) != 1 || list[0].Cause != "preset" || !strings.Contains(strings.Join(list[0].Changes, "\n"), "Link Downloads: comes back") ||
		!strings.Contains(strings.Join(list[0].Changes, "\n"), "widget on Downloads: comes back, with its keys") {
		t.Fatalf("versions: %+v", list)
	}

	if resp, body := do(t, l.c, "POST", l.url+"/api/home/versions/"+itoa64(list[0].ID)+"/restore", ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("restore: %d %s", resp.StatusCode, body)
	}
	cfgs, err := ws.Manager.List(ctx)
	if err != nil || len(cfgs) != 1 || cfgs[0].ID != id || cfgs[0].Tile != link || !cfgs[0].SecretsSet["key"] || cfgs[0].SecretError != "" {
		t.Fatalf("the widget after a restore: %+v %v", cfgs, err)
	}
	// The key opens: a test of the stored widget reads with it.
	resp, body = do(t, l.c, "POST", l.url+"/api/home/widgets/test", `{"id":`+itoa64(id)+`,"slug":"sonarr","url":"http://10.0.0.31:8989"}`)
	if res := decode[widgets.TestResult](t, body); resp.StatusCode != 200 || !res.OK {
		t.Errorf("test after restore: %d %s", resp.StatusCode, body)
	}
	tiles, _ := l.st.HomeTiles(ctx)
	if len(tiles) != 1 || tiles[0].Key != link || tiles[0].Name != "Downloads" {
		t.Errorf("the card after a restore: %+v", tiles)
	}
	// Home as it was before the restore was saved first.
	_, body = do(t, l.c, "GET", l.url+"/api/home/versions", "")
	if list := decode[[]HomeVersionDTO](t, body); len(list) != 2 || list[0].Cause != "restore" {
		t.Errorf("after restore: %+v", list)
	}
	if resp, _ := do(t, l.c, "POST", l.url+"/api/home/versions/999/restore", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("a missing version: %d", resp.StatusCode)
	}

	// A YAML apply that changes something saves a version first; a token reads none of them.
	_, body = do(t, l.c, "GET", l.url+"/api/home/yaml", "")
	doc := decode[map[string]string](t, body)["yaml"]
	changed := strings.Replace(doc, "name: Downloads", "name: Shows", 1)
	if resp, body := do(t, l.c, "PUT", l.url+"/api/home/yaml", string(must(json.Marshal(map[string]string{"yaml": changed})))); resp.StatusCode != 200 {
		t.Fatalf("yaml: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home/versions", "")
	if list := decode[[]HomeVersionDTO](t, body); len(list) != 3 || list[0].Cause != "yaml" {
		t.Errorf("after a YAML apply: %+v", list)
	}
	secret, _ := l.mint(t, "reader")
	if resp, _ := do(t, nil, "GET", l.url+"/api/home/versions", "", bearerOf(secret)...); resp.StatusCode != http.StatusForbidden {
		t.Errorf("a token lists versions: %d", resp.StatusCode)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
