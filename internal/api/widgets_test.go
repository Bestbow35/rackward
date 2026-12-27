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

// A link can hold widgets and its own icon; removing the link removes them too.
func TestRemovingALinkRemovesItsWidgets(t *testing.T) {
	var ws WidgetSetup
	l := newTokenLab(t, func(d *Deps) { ws = widgetSetup(t, d.Data.(*store.Store)); d.Widgets = ws })
	resp, body := do(t, l.c, "POST", l.url+"/api/home/links", `{"name":"Shows","url":"http://sonarr.example.com:8989","category":"Media","pinned":false}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("link: %d %s", resp.StatusCode, body)
	}
	key := decode[map[string]string](t, body)["key"]
	resp, body = do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"`+key+`","slug":"sonarr","url":"http://sonarr.example.com:8989","secrets":{"key":"k"}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("widget on a link: %d %s", resp.StatusCode, body)
	}
	id := decode[map[string]int64](t, body)["id"]
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`
	if resp, body := do(t, l.c, "PUT", l.url+"/api/home/icons/upload/"+key+"/main", svg); resp.StatusCode != 204 {
		t.Fatalf("icon on a link: %d %s", resp.StatusCode, body)
	}
	ws.Loop.Round(context.Background())
	_, body = do(t, l.c, "GET", l.url+"/api/home", "")
	var home struct {
		Tiles []HomeTileDTO `json:"tiles"`
	}
	if err := json.Unmarshal([]byte(body), &home); err != nil {
		t.Fatal(err)
	}
	var card *HomeTileDTO
	for i := range home.Tiles {
		if home.Tiles[i].Key == key {
			card = &home.Tiles[i]
		}
	}
	if card == nil || card.App != "sonarr" || len(card.Widgets) != 1 || card.Icon == "" {
		t.Fatalf("the link's card: %+v", card)
	}
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/home/tiles/"+key, ""); resp.StatusCode != 204 {
		t.Fatalf("remove link: %d", resp.StatusCode)
	}
	if _, err := ws.Manager.Config(context.Background(), id); err == nil {
		t.Errorf("the removed link's widget is still there")
	}
	if resp, _ := do(t, l.c, "GET", l.url+"/api/home/icons/upload/"+key+"/main", ""); resp.StatusCode != 404 {
		t.Errorf("the removed link's icon is still there: %d", resp.StatusCode)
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
	if !strings.Contains(body, `"groups":[{"name":"Media","position":1,"columns":3,"collapsed":true,"own":false,"style":"","icon":"","tab":"","hide_header":false,"parent":"","width":0}]`) {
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
	// The page reads every list as one: a null stopped it when "Any JSON API", which has no fields, was picked.
	if b := defs(); strings.Contains(b, ":null") {
		i := strings.Index(b, ":null")
		t.Errorf("a list is null: …%s", b[max(0, i-200):i+5])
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

// A pasted address comes back with its scheme and a name; something that isn't an address is refused.
func TestIdentifyHomeLink(t *testing.T) {
	l := newTokenLab(t, nil)
	resp, body := do(t, l.c, "POST", l.url+"/api/home/links/identify", `{"address":"homeassistant.lan:8123"}`)
	g := decode[LinkGuess](t, body)
	if resp.StatusCode != 200 || g.URL != "http://homeassistant.lan:8123" || g.App != "home-assistant" || g.Icon == "" {
		t.Errorf("identify: %d %s", resp.StatusCode, body)
	}
	if g.Widget == nil || g.Widget.Slug != "homeassistant" || g.Widget.Credentials != widgets.CredsRequired || g.Widget.Needs == "" {
		t.Errorf("the widget and its credentials: %+v", g.Widget)
	}
	if resp, body := do(t, l.c, "POST", l.url+"/api/home/links/identify", `{"address":"not an address"}`); resp.StatusCode != 400 {
		t.Errorf("not an address: %d %s", resp.StatusCode, body)
	}
}

// An address that already has a card says so, except for the link being edited.
func TestIdentifyExistingCard(t *testing.T) {
	l := newTokenLab(t, nil)
	resp, body := do(t, l.c, "POST", l.url+"/api/home/links", `{"name":"House","url":"http://10.0.0.20:8123","category":"Other"}`)
	if resp.StatusCode/100 != 2 {
		t.Fatalf("add link: %d %s", resp.StatusCode, body)
	}
	key := decode[struct {
		Key string `json:"key"`
	}](t, body).Key
	_, body = do(t, l.c, "POST", l.url+"/api/home/links/identify", `{"address":"10.0.0.20:8123"}`)
	if g := decode[LinkGuess](t, body); g.Existing == nil || g.Existing.Key != key || g.Existing.Name != "House" {
		t.Errorf("existing card: %s", body)
	}
	_, body = do(t, l.c, "POST", l.url+"/api/home/links/identify", `{"address":"10.0.0.20:8123","except":"`+key+`"}`)
	if g := decode[LinkGuess](t, body); g.Existing != nil {
		t.Errorf("the link itself counted: %s", body)
	}
	_, body = do(t, l.c, "POST", l.url+"/api/home/links/identify", `{"address":"10.0.0.20:8124"}`)
	if g := decode[LinkGuess](t, body); g.Existing != nil {
		t.Errorf("another port counted: %s", body)
	}
}
