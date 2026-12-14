package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/store"
)

func TestHomeLayoutAPI(t *testing.T) {
	var ws WidgetSetup
	l := newTokenLab(t, func(d *Deps) { ws = widgetSetup(t, d.Data.(*store.Store)); d.Widgets = ws })
	ctx := context.Background()

	// The info strip: page kinds, checked.
	resp, body := do(t, l.c, "POST", l.url+"/api/home/info", `{"kind":"greeting","settings":{"text":"Hello"}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add greeting: %d %s", resp.StatusCode, body)
	}
	greet := decode[map[string]int64](t, body)["id"]
	for _, bad := range []string{
		`{"kind":"greeting","settings":{"color":"red"}}`,
		`{"kind":"search","settings":{"provider":"custom","url":"javascript:alert(1)"}}`,
		`{"kind":"datetime","settings":{"format":"{not json"}}`,
		`{"kind":"logo","settings":{"icon":"no-such-icon"}}`,
		`{"kind":"widget","settings":{}}`,
	} {
		if resp, body := do(t, l.c, "POST", l.url+"/api/home/info", bad); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("accepted %s: %d %s", bad, resp.StatusCode, body)
		}
	}
	// An info widget is a widget on the "info" tile; a card refuses an info-only one.
	resp, body = do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"info","slug":"resources","settings":{"disk":"/"}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add resources: %d %s", resp.StatusCode, body)
	}
	wid := decode[map[string]int64](t, body)["id"]
	if resp, body := do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"service:1","slug":"resources","settings":{}}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("an info-only widget on a card: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"info","slug":"sonarr","url":"http://10.0.0.9:8989","secrets":{"key":"k"}}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a card widget in the strip: %d %s", resp.StatusCode, body)
	}
	infos, _ := l.st.HomeInfos(ctx)
	if len(infos) != 2 || infos[1].Kind != "widget" || infos[1].WidgetID != wid {
		t.Fatalf("info rows: %+v", infos)
	}
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/info/"+itoa64(infos[1].ID), `{"settings":{"label":"This host"}}`); resp.StatusCode != 204 {
		t.Errorf("label: %d", resp.StatusCode)
	}
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/info/"+itoa64(infos[1].ID), `{"settings":{"disk":"/x"}}`); resp.StatusCode != 400 {
		t.Errorf("an info widget's settings through the strip: %d", resp.StatusCode)
	}
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/info-order", `{"ids":[`+itoa64(infos[1].ID)+`,`+itoa64(greet)+`]}`); resp.StatusCode != 204 {
		t.Errorf("order: %d", resp.StatusCode)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home", "")
	var h HomeDTO
	if err := json.Unmarshal([]byte(body), &h); err != nil {
		t.Fatal(err)
	}
	if len(h.Info) != 2 || h.Info[0].Kind != "widget" || h.Info[0].Widget == nil || h.Info[0].Settings["label"] != "This host" ||
		h.Info[1].Settings["text"] != "Hello" {
		t.Errorf("info on Home: %s", body)
	}
	// Removing the widget removes its item, and the other way round.
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/home/widgets/"+itoa64(wid), ""); resp.StatusCode != 204 {
		t.Errorf("remove widget: %d", resp.StatusCode)
	}
	if infos, _ := l.st.HomeInfos(ctx); len(infos) != 1 {
		t.Errorf("after removing the widget: %+v", infos)
	}
	_, body = do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"info","slug":"resources","settings":{}}`)
	wid = decode[map[string]int64](t, body)["id"]
	infos, _ = l.st.HomeInfos(ctx)
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/home/info/"+itoa64(infos[len(infos)-1].ID), ""); resp.StatusCode != 204 {
		t.Errorf("remove item: %d", resp.StatusCode)
	}
	if _, err := l.st.HomeWidget(ctx, wid); err == nil {
		t.Error("an info item's widget outlived it")
	}

	// Bookmarks.
	resp, body = do(t, l.c, "POST", l.url+"/api/home/bookmarks", `{"group":"Docs","name":"Wiki","abbr":"WK","icon":"","url":"https://wiki.example.invalid/","description":"d"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("bookmark: %d %s", resp.StatusCode, body)
	}
	bm := decode[map[string]int64](t, body)["id"]
	for _, bad := range []string{
		`{"group":"Docs","name":"x","url":"javascript:alert(1)"}`,
		`{"group":"Docs","name":"x","url":"https://a.invalid","icon":"no-such-icon"}`,
	} {
		if resp, _ := do(t, l.c, "POST", l.url+"/api/home/bookmarks", bad); resp.StatusCode != 400 {
			t.Errorf("accepted %s: %d", bad, resp.StatusCode)
		}
	}
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/bookmarks/"+itoa64(bm), `{"group":"Docs","name":"Wiki","icon":"sonarr","url":"https://wiki.example.invalid/"}`); resp.StatusCode != 204 {
		t.Errorf("edit bookmark: %d", resp.StatusCode)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home", "")
	if !strings.Contains(body, `"name":"Wiki"`) || !strings.Contains(body, `"icon_url":"/api/home/icons/bundled/sonarr`) {
		t.Errorf("bookmarks on Home: %s", body)
	}

	// The look.
	if resp, body := do(t, l.c, "PUT", l.url+"/api/home/look", `{"title":"Lab","tabs":["A","B"],"target":"_self","status":"text","stats":false,
		"max_group_columns":3,"bg_saturate":100,"bg_brightness":100,"bg_opacity":80,"header_style":"boxed","quick_launch":false,"card_size":"lg",
		"bg_scope":"home","side_opacity":30,"card_color":"#1E3A5F","card_opacity":70}`); resp.StatusCode != 204 {
		t.Fatalf("look: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/look", `{"target":"_top"}`); resp.StatusCode != 400 {
		t.Errorf("a bad target: %d", resp.StatusCode)
	}
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/look", `{"card_size":"xl"}`); resp.StatusCode != 400 {
		t.Errorf("a bad card size: %d", resp.StatusCode)
	}
	// Decision 0074: the backdrop's reach, the sidebar's and the cards' opacity and colour.
	for _, bad := range []string{`{"bg_scope":"map"}`, `{"side_opacity":101}`, `{"card_opacity":5}`, `{"card_color":"red"}`,
		`{"card_color":"#12345"}`} {
		if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/look", bad); resp.StatusCode != 400 {
			t.Errorf("look %s: %d", bad, resp.StatusCode)
		}
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home", "")
	if !strings.Contains(body, `"title":"Lab","tabs":["A","B"],"target":"_self","status":"text"`) || !strings.Contains(body, `"card_size":"lg"`) {
		t.Errorf("look on Home: %s", body)
	}
	if !strings.Contains(body, `"bg_scope":"home","side_opacity":30,"card_color":"#1e3a5f","card_opacity":70`) {
		t.Errorf("backdrop and card colour on Home: %s", body)
	}

	// The background: raster only, served sandboxed.
	var img bytes.Buffer
	_ = png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/background", `<svg xmlns="http://www.w3.org/2000/svg"/>`); resp.StatusCode != 400 {
		t.Errorf("an SVG background: %d", resp.StatusCode)
	}
	if resp, body := do(t, l.c, "PUT", l.url+"/api/home/background", img.String()); resp.StatusCode != 204 {
		t.Fatalf("background: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home", "")
	if !strings.Contains(body, `"background":"/api/home/background?v=`) {
		t.Errorf("no background on Home: %s", body)
	}
	// The app frame's backdrop: the same image and look, without the rest of Home.
	resp, body = do(t, l.c, "GET", l.url+"/api/home/backdrop", "")
	if resp.StatusCode != 200 || !strings.Contains(body, `"background":"/api/home/background?v=`) || !strings.Contains(body, `"side_opacity":30`) ||
		strings.Contains(body, `"tiles"`) {
		t.Errorf("backdrop: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, l.c, "GET", l.url+"/api/home/background", "")
	if resp.StatusCode != 200 || body != img.String() || resp.Header.Get("Content-Security-Policy") != iconCSP {
		t.Errorf("background: %d %q", resp.StatusCode, resp.Header.Get("Content-Security-Policy"))
	}
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/home/background", ""); resp.StatusCode != 204 {
		t.Errorf("remove background: %d", resp.StatusCode)
	}

	// A read-only token reads Home but changes none of it.
	secret, _ := l.mint(t, "reader")
	if resp, _ := do(t, nil, "GET", l.url+"/api/home", "", bearerOf(secret)...); resp.StatusCode != 200 {
		t.Errorf("token reads Home: %d", resp.StatusCode)
	}
	for _, r := range [][2]string{{"PUT", "/api/home/look"}, {"POST", "/api/home/bookmarks"}, {"POST", "/api/home/info"},
		{"POST", "/api/home/import"}, {"POST", "/api/home/import/preview"}, {"GET", "/api/home/export"}, {"PUT", "/api/home/background"},
		{"GET", "/api/home/yaml"}, {"POST", "/api/home/yaml/check"}, {"PUT", "/api/home/yaml"}} { // decision 0082
		if resp, _ := do(t, nil, r[0], l.url+r[1], `{}`, bearerOf(secret)...); resp.StatusCode != http.StatusForbidden {
			t.Errorf("token %s %s: %d", r[0], r[1], resp.StatusCode)
		}
	}
}

func importFiles(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, n := range []string{"services", "bookmarks", "widgets", "settings"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "homeimport", n+".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		out[n] = string(b)
	}
	return out
}

func TestHomeImportAPI(t *testing.T) {
	var ws WidgetSetup
	var st *store.Store
	l := newTokenLab(t, func(d *Deps) { st = d.Data.(*store.Store); ws = widgetSetup(t, st); d.Widgets = ws })
	ctx := context.Background()
	const planted = "PLANTED-import-key-41"
	files, _ := json.Marshal(importFiles(t))
	req := `{"files":` + string(files) + `,"vars":{"HOMEPAGE_VAR_SONARR_KEY":"` + planted + `","HOMEPAGE_VAR_PVE_SECRET":"` + planted + `"}`
	resp, body := do(t, l.c, "POST", l.url+"/api/home/import/preview", req+`}`)
	if resp.StatusCode != 200 || strings.Contains(body, planted) || !strings.Contains(body, `"counts"`) {
		t.Fatalf("preview: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, l.c, "POST", l.url+"/api/home/import/preview", `{"files":{},"nope":1}`); resp.StatusCode != 400 {
		t.Errorf("an unknown field: %d", resp.StatusCode)
	}
	resp, body = do(t, l.c, "POST", l.url+"/api/home/import", req+`,"overwrite":[],"hide_others":false}`)
	if resp.StatusCode != 200 || strings.Contains(body, planted) {
		t.Fatalf("import: %d %s", resp.StatusCode, body)
	}
	var res struct {
		Links, Bookmarks, Info, Widgets int
		Look                            bool
		Problems                        []string
	}
	_ = json.Unmarshal([]byte(body), &res)
	if res.Links == 0 || res.Bookmarks != 2 || res.Info < 4 || !res.Look {
		t.Errorf("result: %s", body)
	}
	// The keys are sealed in the store, never in the clear.
	stored, _ := l.st.HomeWidgets(ctx)
	sealed := 0
	for _, w := range stored {
		for _, v := range w.Secrets {
			if strings.Contains(v, planted) {
				t.Errorf("a key stored in the clear: %s", w.Slug)
			}
			sealed++
		}
	}
	if sealed == 0 {
		t.Error("no key was stored")
	}
	for _, w := range stored {
		if w.Slug == "sonarr" && w.Secrets["key"] == "" {
			t.Errorf("sonarr's key wasn't kept: %+v", w)
		}
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home", "")
	if strings.Contains(body, planted) || !strings.Contains(body, `"title":"Lab home"`) || !strings.Contains(body, `"name":"Printer"`) {
		t.Errorf("Home after the import: %s", body)
	}

	// The export: four files in a zip, no keys.
	resp, body = do(t, l.c, "GET", l.url+"/api/home/export", "")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("export: %d", resp.StatusCode)
	}
	zr, err := zip.NewReader(strings.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		got[f.Name] = string(b)
		if strings.Contains(string(b), planted) {
			t.Errorf("%s carries a key", f.Name)
		}
	}
	if len(got) != 4 || !strings.Contains(got["services.yaml"], "Printer") || !strings.Contains(got["settings.yaml"], "Lab home") ||
		!strings.Contains(got["services.yaml"], "{{HOMEPAGE_VAR_") {
		t.Errorf("export: %v", got)
	}

	// Home as YAML (decision 0082): no key in it, read back it changes nothing, and a section applies.
	resp, body = do(t, l.c, "GET", l.url+"/api/home/yaml", "")
	var y struct {
		YAML string `json:"yaml"`
	}
	if resp.StatusCode != 200 || json.Unmarshal([]byte(body), &y) != nil || strings.Contains(body, planted) ||
		!strings.Contains(y.YAML, "keys kept") {
		t.Fatalf("yaml: %d %s", resp.StatusCode, body)
	}
	doc, _ := json.Marshal(map[string]string{"yaml": y.YAML})
	resp, body = do(t, l.c, "POST", l.url+"/api/home/yaml/check", string(doc))
	if resp.StatusCode != 200 || !strings.Contains(body, `"changes":[]`) || !strings.Contains(body, `"problems":[]`) {
		t.Errorf("a round trip: %d %s", resp.StatusCode, body)
	}
	bad, _ := json.Marshal(map[string]string{"yaml": "groups:\n  - name: A\n    width: 2/5\n"})
	if resp, body := do(t, l.c, "PUT", l.url+"/api/home/yaml", string(bad)); resp.StatusCode != 400 || !strings.Contains(body, `"line":2`) {
		t.Errorf("a bad width: %d %s", resp.StatusCode, body)
	}
	sec, _ := json.Marshal(map[string]string{"yaml": "groups:\n  - name: Lab stack\n    groups:\n      - name: Lab\n        width: 1/2\n"})
	if resp, body := do(t, l.c, "POST", l.url+"/api/home/yaml/check", string(sec)); resp.StatusCode != 200 || !strings.Contains(body, "inside Lab stack") {
		t.Errorf("check a section: %d %s", resp.StatusCode, body)
	}
	gs, err := st.HomeGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gs {
		if g.Parent == "Lab stack" {
			t.Errorf("a check changed a group: %+v", g)
		}
		if g.Name == "Lab" && g.Parent != "Infrastructure" {
			t.Errorf("Homepage's nested group isn't inside its group: %+v", g)
		}
	}
}
