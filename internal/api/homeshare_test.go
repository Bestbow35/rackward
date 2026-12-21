package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
)

// Decision 0110, Done when: Home is filled with fake addresses, names and keys, and none of them reach the shared
// layout. Imported back, it matches by app, changes nothing until accepted as shown, and saves a version first.
func TestHomeShareIsSafe(t *testing.T) {
	l := newTokenLab(t, func(d *Deps) { d.Widgets = widgetSetup(t, d.Data.(*store.Store)) })
	ctx := context.Background()
	var secrets []string // everything that must never be in the file
	for _, d := range l.state.Devices {
		for _, v := range append([]string{d.ID, d.Name, d.Hostname, d.Serial, d.MgmtIP}, d.MACs...) {
			if len(v) > 3 { // a word that short is no name (and shows up in any text)
				secrets = append(secrets, v)
			}
		}
	}
	dev := l.state.Devices[0].ID
	ports := []int{7878, 32400, 9000}
	var found []store.Discovered
	for i, port := range ports {
		ip := "10.77.0." + itoa(int64(31+i))
		found = append(found, store.Discovered{DeviceID: dev, Name: "HTTP", Port: port, Protocol: "http", Kind: "http",
			Target: "http://" + ip + ":" + itoa(int64(port)) + "/"})
		secrets = append(secrets, ip)
	}
	if _, err := l.st.SaveDiscovered(ctx, found, time.Now(), 60, 5); err != nil {
		t.Fatal(err)
	}
	svcs, _ := l.st.Services(ctx)
	keyOf := map[int]string{}
	for _, v := range svcs {
		keyOf[v.Port] = home.ServiceKey(v.ID)
		secrets = append(secrets, home.ServiceKey(v.ID))
	}
	for port, app := range map[int]string{7878: "radarr", 32400: "plex"} {
		if err := l.st.SaveWebIdent(ctx, store.WebIdent{Key: keyOf[port], OK: true, Status: 200, App: app,
			Title: "Grandmother Ozymandias's " + app, ReadAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	secrets = append(secrets, "Ozymandias")
	ok := func(resp *http.Response, body, what string) {
		t.Helper()
		if resp.StatusCode >= 300 {
			t.Fatalf("%s: %d %s", what, resp.StatusCode, body)
		}
	}
	// Names, notes, a link, a bookmark, a greeting, a widget with its key, the page's title.
	resp, body := do(t, l.c, "PUT", l.url+"/api/home/tiles/"+keyOf[32400],
		`{"name":"Quetzalcoatl movie vault","category":"Media","description":"password is tango-papa-77","span":2}`)
	ok(resp, body, "rename a card")
	resp, body = do(t, l.c, "POST", l.url+"/api/home/links", `{"name":"Zanzibar router","url":"https://router.zanzibar-home.example.net/","category":"Media"}`)
	ok(resp, body, "add a link")
	resp, body = do(t, l.c, "POST", l.url+"/api/home/bookmarks", `{"group":"Media","name":"Xylophone bank","abbr":"XB","icon":"","url":"https://bank.xylophone.example.org/","description":"acct 4417"}`)
	ok(resp, body, "add a bookmark")
	resp, body = do(t, l.c, "POST", l.url+"/api/home/info", `{"kind":"greeting","settings":{"text":"Welcome home, Persephone"}}`)
	ok(resp, body, "add a greeting")
	const key = "WIDGET-KEY-kq83hd72"
	resp, body = do(t, l.c, "POST", l.url+"/api/home/widgets", `{"tile":"`+keyOf[7878]+`","slug":"radarr","url":"http://10.77.0.31:7878","secrets":{"key":"`+key+`"}}`)
	ok(resp, body, "add a widget")
	look := home.DefaultLook()
	look.Title, look.Wallpaper = "Persephone's lab", "ember"
	lb, _ := json.Marshal(look)
	resp, body = do(t, l.c, "PUT", l.url+"/api/home/look", string(lb))
	ok(resp, body, "page settings")
	secrets = append(secrets, "Quetzalcoatl", "tango-papa", "Zanzibar", "zanzibar", "Xylophone", "xylophone", "4417",
		"Persephone", key, "link:", "service:", "source:", "example.", "10.77.", "7878", "32400", "http")

	_, body = do(t, l.c, "GET", l.url+"/api/home/share", "")
	file := decode[map[string]string](t, body)["yaml"]
	for _, s := range secrets {
		if s != "" && strings.Contains(file, s) {
			t.Errorf("the shared layout holds %q:\n%s", s, file)
		}
	}
	for _, want := range []string{"rackward: layout/1", "app: plex", "app: radarr", "background: ember", "span: 2"} {
		if !strings.Contains(file, want) {
			t.Errorf("the shared layout lacks %q:\n%s", want, file)
		}
	}

	// Imported: matched by app, nothing changes until accepted as shown, and a version is saved first.
	check := func(yaml string) LayoutShareDTO {
		b, _ := json.Marshal(map[string]any{"yaml": yaml})
		_, body := do(t, l.c, "POST", l.url+"/api/home/share/check", string(b))
		return decode[LayoutShareDTO](t, body)
	}
	if out := check(file); len(out.Changes) != 0 || len(out.Problems) != 0 || len(out.Matched) != 2 {
		t.Errorf("its own layout: %+v", out)
	}
	other := strings.Replace(file, "background: ember", "background: tide", 1)
	other = strings.Replace(other, "span: 2", "span: 3", 1)
	out := check(other)
	if len(out.Changes) == 0 || len(out.Problems) != 0 {
		t.Fatalf("another layout: %+v", out)
	}
	b, _ := json.Marshal(map[string]any{"yaml": other, "changes": []string{"something else"}})
	if resp, _ := do(t, l.c, "POST", l.url+"/api/home/share", string(b)); resp.StatusCode != http.StatusConflict {
		t.Errorf("applied with other changes than shown: %d", resp.StatusCode)
	}
	b, _ = json.Marshal(map[string]any{"yaml": other, "changes": out.Changes})
	resp, body = do(t, l.c, "POST", l.url+"/api/home/share", string(b))
	ok(resp, body, "import")
	_, body = do(t, l.c, "GET", l.url+"/api/home", "")
	h := decode[HomeDTO](t, body)
	if h.Look.Wallpaper != "tide" || h.Look.Title != "Persephone's lab" {
		t.Errorf("after the import: wallpaper %q, title %q", h.Look.Wallpaper, h.Look.Title)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home/versions", "")
	if vs := decode[[]HomeVersionDTO](t, body); len(vs) == 0 || vs[0].Cause != "share" {
		t.Errorf("no version before the import: %+v", vs)
	}

	// Untrusted: a file with anything else is refused before it reaches Home.
	if out := check("rackward: layout/1\ngroups:\n  - name: A\n    cards:\n      - app: plex\n        url: http://10.0.0.1/\n"); len(out.Problems) == 0 {
		t.Error("a card with an address was read")
	}
}
