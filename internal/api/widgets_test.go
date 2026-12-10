package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// fakeDocs answers every widget read with fixed numbers (no network).
func fakeDocs(_ context.Context, d *widgets.Def, _ *widgets.Conf, need []string) (widgets.Docs, error) {
	docs := widgets.Docs{}
	for _, n := range need {
		switch d.Slug + "/" + n {
		case "sonarr/wanted/missing":
			docs[n] = map[string]any{"totalRecords": 3.0}
		case "sonarr/queue":
			docs[n] = map[string]any{"totalRecords": 0.0}
		case "sonarr/series":
			docs[n] = []any{map[string]any{"id": 1.0, "title": "One"}, map[string]any{"id": 2.0, "title": "Two"}}
		default:
			docs[n] = map[string]any{}
		}
	}
	return docs, nil
}

func widgetSetup(t *testing.T, st *store.Store) WidgetSetup {
	t.Helper()
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	m := &widgets.Manager{Store: st, Box: box, Fake: fakeDocs}
	l := &widgets.Loop{Store: st, Reader: m}
	return WidgetSetup{Manager: m, Loop: l}
}

func TestWidgetAPI(t *testing.T) {
	var ws WidgetSetup
	l := newTokenLab(t, func(d *Deps) { ws = widgetSetup(t, d.Data.(*store.Store)); d.Widgets = ws })
	const key = "TYPED-WIDGET-KEY-9a7"
	resp, body := do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"service:1","slug":"sonarr","url":"http://10.0.0.9:8989",
		"secrets":{"key":"`+key+`"},"fields":[{"key":"wanted","label":"Missing","highlight":{"numeric":[{"level":"warn","when":"gt","value":2}]}},{"key":"queued","hide_zero":true}]}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add: %d %s", resp.StatusCode, body)
	}
	id := decode[map[string]int64](t, body)["id"]
	// Never the key, nor its sealed form.
	stored, _ := l.st.HomeWidget(context.Background(), id)
	_, body = do(t, l.c, "GET", l.url+"/api/home/widgets", "")
	if strings.Contains(body, key) || strings.Contains(body, stored.Secrets["key"]) || !strings.Contains(body, `"secrets_set":{"key":true}`) {
		t.Errorf("list: %s", body)
	}
	// Refused: a secret-looking custom path, an unknown field.
	for _, bad := range []string{
		`{"tile":"service:1","slug":"sonarr","url":"http://10.0.0.9","secrets":{"key":"k"},"custom":[{"endpoint":"series","path":"0.apiKey","label":"x","format":"text"}]}`,
		`{"tile":"service:1","slug":"sonarr","url":"http://10.0.0.9","secrets":{"key":"k"},"fields":[{"key":"nope"}]}`,
		`{"tile":"nowhere","slug":"sonarr","url":"http://10.0.0.9","secrets":{"key":"k"}}`,
	} {
		if resp, body := do(t, l.c, "POST", l.url+"/api/home/widgets", bad); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("accepted %s: %d %s", bad, resp.StatusCode, body)
		}
	}
	// Test lists every field, with the defaults.
	resp, body = do(t, l.c, "POST", l.url+"/api/home/widgets/test", `{"id":`+itoa64(id)+`,"slug":"sonarr","url":"http://10.0.0.9:8989"}`)
	res := decode[widgets.TestResult](t, body)
	if resp.StatusCode != 200 || !res.OK || len(res.Values) != 4 || len(res.Defaults) == 0 {
		t.Errorf("test: %d %s", resp.StatusCode, body)
	}
	// A read, then the values on Home: renamed, coloured, the zero hidden.
	ws.Loop.Round(context.Background())
	_, body = do(t, l.c, "GET", l.url+"/api/home", "")
	if strings.Contains(body, key) || strings.Contains(body, "10.0.0.9:8989") {
		t.Errorf("/api/home shows a widget's settings: %s", body)
	}
	// No card service:1 in this lab: the widget's values are still read.
	if v := ws.Loop.Values()[id]; len(v.Values) == 0 || v.Stale {
		t.Errorf("loop values: %+v", v)
	}
	r := widgets.Render(mustConfig(t, ws, id), ptr(ws.Loop.Values()[id]))
	if len(r.Blocks) != 1 || r.Blocks[0].Label != "Missing" || r.Blocks[0].Level != "warn" {
		t.Errorf("blocks: %+v", r.Blocks)
	}
	// Edit without the key keeps it; delete.
	if resp, body := do(t, l.c, "PUT", l.url+"/api/home/widgets/"+itoa64(id), `{"slug":"sonarr","url":"http://10.0.0.9:8989","interval":30}`); resp.StatusCode != 204 {
		t.Fatalf("edit: %d %s", resp.StatusCode, body)
	}
	if c := mustConfig(t, ws, id); !c.SecretsSet["key"] || c.Interval != 30 {
		t.Errorf("after edit: %+v", c)
	}
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/home/widgets/"+itoa64(id), ""); resp.StatusCode != 204 {
		t.Errorf("delete: %d", resp.StatusCode)
	}
}

func TestHomeIcons(t *testing.T) {
	l := newTokenLab(t, nil)
	resp, body := do(t, l.c, "GET", l.url+"/api/home/icons/bundled/pihole", "")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Security-Policy") != iconCSP || !strings.Contains(body, "<svg") {
		t.Errorf("bundled icon: %d %q", resp.StatusCode, resp.Header.Get("Content-Security-Policy"))
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home/icons/search?q=pi-hole", "")
	if !strings.Contains(body, `"app":"pihole"`) {
		t.Errorf("search: %s", body)
	}
	bad := `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/icons/upload/service:1/main", bad); resp.StatusCode != 400 {
		t.Errorf("an SVG with a script was stored: %d", resp.StatusCode)
	}
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/icons/upload/service:1/other", `<svg xmlns="http://www.w3.org/2000/svg"/>`); resp.StatusCode != 400 {
		t.Errorf("a second icon before the first: %d", resp.StatusCode)
	}
	good := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`
	if resp, body := do(t, l.c, "PUT", l.url+"/api/home/icons/upload/service:1/main", good); resp.StatusCode != 204 {
		t.Fatalf("upload: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, l.c, "GET", l.url+"/api/home/icons/upload/service:1/main", "")
	if resp.StatusCode != 200 || body != good || resp.Header.Get("Content-Security-Policy") != iconCSP {
		t.Errorf("uploaded: %d %q", resp.StatusCode, body)
	}
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/home/icons/upload/service:1/main", ""); resp.StatusCode != 204 {
		t.Errorf("delete: %d", resp.StatusCode)
	}
	// Groups.
	if resp, body := do(t, l.c, "PUT", l.url+"/api/home/groups/Media", `{"columns":3,"collapsed":true}`); resp.StatusCode != 204 {
		t.Fatalf("group: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home", "")
	if !strings.Contains(body, `"groups":[{"name":"Media","position":1,"columns":3,"collapsed":true,"own":false,"style":"","icon":"","tab":"","hide_header":false}]`) {
		t.Errorf("groups: %s", body)
	}
	// M36: a group's style, tab and icon; what isn't sent is kept.
	if resp, body := do(t, l.c, "PUT", l.url+"/api/home/groups/Media", `{"columns":2,"collapsed":false,"style":"column","tab":"Lab","icon":"sonarr"}`); resp.StatusCode != 204 {
		t.Fatalf("group: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, l.c, "PUT", l.url+"/api/home/groups/Media", `{"columns":2,"collapsed":true}`); resp.StatusCode != 204 {
		t.Fatalf("group: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home", "")
	if !strings.Contains(body, `"columns":2,"collapsed":true,"own":false,"style":"column","icon":"sonarr","tab":"Lab"`) {
		t.Errorf("groups: %s", body)
	}
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/groups/Media", `{"columns":2,"collapsed":false,"style":"grid"}`); resp.StatusCode != 400 {
		t.Errorf("a bad style: %d", resp.StatusCode)
	}
	if resp, _ := do(t, l.c, "PUT", l.url+"/api/home/groups/Media", `{"columns":2,"collapsed":false,"icon":"no-such-icon"}`); resp.StatusCode != 400 {
		t.Errorf("a bad icon: %d", resp.StatusCode)
	}
}

func mustConfig(t *testing.T, ws WidgetSetup, id int64) widgets.Config {
	t.Helper()
	c, err := ws.Manager.Config(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func ptr[T any](v T) *T { return &v }

func itoa64(n int64) string { return strings.TrimSpace(strings.ReplaceAll(jsonNum(n), `"`, "")) }

func jsonNum(n int64) string { b, _ := json.Marshal(n); return string(b) }

// TestInternetWidgetsSwitch: internet widgets are hidden until *Settings →
// Home* allows them (M34); the setting lists what they would call.
func TestInternetWidgetsSwitch(t *testing.T) {
	l := newTokenLab(t, func(d *Deps) {
		st := d.Data.(*store.Store)
		ws := widgetSetup(t, st)
		ws.Manager.Internet = func(ctx context.Context) bool {
			v, _ := st.UISetting(ctx, widgets.SettingInternet)
			return v == "1"
		}
		d.Widgets = ws
	})
	defs := func() string { _, body := do(t, l.c, "GET", l.url+"/api/home/widget-defs", ""); return body }
	if b := defs(); strings.Contains(b, `"slug":"nextdns"`) || strings.Contains(b, `"slug":"uptimerobot"`) ||
		!strings.Contains(b, `"slug":"cloudflared"`) || !strings.Contains(b, `"internet":false`) {
		t.Errorf("switch off: internet widgets offered (cloudflared stays, through its source)")
	}
	_, body := do(t, l.c, "GET", l.url+"/api/settings", "")
	if !strings.Contains(body, `"internet_widgets":false`) || !strings.Contains(body, "api.nextdns.io") {
		t.Errorf("settings: %s", body)
	}
	if resp, body := do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"service:1","slug":"nextdns","settings":{"profile":"x"},"secrets":{"key":"k"}}`); resp.StatusCode != 400 ||
		!strings.Contains(body, "internet") {
		t.Errorf("added with the switch off: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, l.c, "PUT", l.url+"/api/settings", `{"internet_widgets":true}`); resp.StatusCode != 204 {
		t.Fatalf("switch on: %d %s", resp.StatusCode, body)
	}
	if b := defs(); !strings.Contains(b, `"slug":"nextdns"`) || !strings.Contains(b, `"internet":true`) {
		t.Error("switch on: NextDNS not offered")
	}
	if resp, body := do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"service:1","slug":"nextdns","settings":{"profile":"x"},"secrets":{"key":"k"}}`); resp.StatusCode != 201 {
		t.Errorf("switch on: add %d %s", resp.StatusCode, body)
	}
}

// TestFramesAndStreams (M35): the page's CSP allows frames from the
// embedded-page widgets' origins only, and a camera is streamed through
// Rackward to a session, never to a token.
func TestFramesAndStreams(t *testing.T) {
	cam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("\xff\xd8JPEG\xff\xd9"))
	}))
	defer cam.Close()
	l := newTokenLab(t, func(d *Deps) { d.Widgets = widgetSetup(t, d.Data.(*store.Store)) })
	csp := func() string {
		resp, _ := do(t, l.c, "GET", l.url+"/", "")
		return resp.Header.Get("Content-Security-Policy")
	}
	if c := csp(); !strings.Contains(c, "frame-src 'self';") {
		t.Errorf("CSP with no embedded page: %s", c)
	}
	if resp, body := do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"service:1","slug":"iframe","url":"http://10.0.0.40:3000/d/home"}`); resp.StatusCode != http.StatusCreated {
		t.Fatalf("add iframe: %d %s", resp.StatusCode, body)
	}
	if c := csp(); !strings.Contains(c, "frame-src 'self' http://10.0.0.40:3000;") {
		t.Errorf("CSP: %s", c)
	}
	if resp, _ := do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"service:1","slug":"iframe","url":"http://a;script-src *"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("an address that would change the CSP was accepted: %d", resp.StatusCode)
	}
	resp, body := do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"service:1","slug":"mjpeg","url":"`+cam.URL+`/snap.jpg"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add camera: %d %s", resp.StatusCode, body)
	}
	id := itoa64(decode[map[string]int64](t, body)["id"])
	resp, body = do(t, l.c, "GET", l.url+"/api/home/widgets/"+id+"/stream", "")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" || body != "\xff\xd8JPEG\xff\xd9" ||
		!strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("stream: %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	secret, _ := l.mint(t, "reader")
	if resp, _ := do(t, nil, "GET", l.url+"/api/home/widgets/"+id+"/stream", "", bearerOf(secret)...); resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("a token opened the camera: %d", resp.StatusCode)
	}
	if resp, _ := do(t, l.c, "GET", l.url+"/api/home/widgets/999/stream", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("no such widget: %d", resp.StatusCode)
	}
}
