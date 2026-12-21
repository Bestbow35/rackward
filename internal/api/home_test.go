package api

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestHomeAPI(t *testing.T) {
	ctx := context.Background()
	st, state := labStore(t)
	var guest string
	for _, d := range state.Devices {
		if d.GuestID == "100" {
			guest = d.ID
		}
	}
	if _, err := st.SaveDiscovered(ctx, []store.Discovered{
		{DeviceID: guest, Name: "SSH", Port: 22, Protocol: "tcp", Kind: "tcp", Target: "10.0.2.18:22"},
		{DeviceID: guest, Name: "HTTP :3000", Port: 3000, Protocol: "http", Kind: "http", Target: "http://10.0.2.18:3000/"},
	}, time.Now(), 60, 5); err != nil {
		t.Fatal(err)
	}
	svcs, _ := st.Services(ctx)
	var web store.Service
	for _, v := range svcs {
		if v.Port == 3000 {
			web = v
		}
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	key := home.ServiceKey(web.ID)
	if err := st.SaveWebIdent(ctx, store.WebIdent{Key: key, Target: web.Check.Target, OK: true, Status: 200,
		App: "grafana", Title: "Grafana", Icon: svg, IconType: "image/svg+xml", IconHash: "abc", ReadAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	var refreshed atomic.Int32
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Home: HomeSetup{
		Identify: true,
		Refresh:  func() { refreshed.Add(1) },
		Sources: func(context.Context) ([]home.SourceRef, error) {
			return []home.SourceRef{{Name: "pve-01", Kind: "proxmox", URL: "https://10.0.0.10:8006"},
				{Name: "core", Kind: "snmp", URL: "10.0.0.2"}}, nil
		},
	}})

	get := func() HomeDTO {
		t.Helper()
		resp, body := do(t, nil, "GET", srv.URL+"/api/home", "")
		if resp.StatusCode != 200 {
			t.Fatalf("home: %d %s", resp.StatusCode, body)
		}
		return decode[HomeDTO](t, body)
	}
	h := get()
	if len(h.Tiles) != 2 || h.DefaultPage != "map" || !h.Identify || len(h.Categories) == 0 {
		t.Fatalf("home: %+v", h)
	}
	var g, pve HomeTileDTO
	for _, x := range h.Tiles {
		switch x.App {
		case "grafana":
			g = x
		case "proxmox":
			pve = x
		}
	}
	if g.Name != "Grafana" || g.IconKey != key || g.ServiceID != web.ID || g.Category != home.CatMonitoring {
		t.Errorf("grafana tile %+v", g)
	}
	if pve.Kind != "source" || pve.Status != "unknown" || pve.URL != "https://10.0.0.10:8006/" {
		t.Errorf("proxmox tile %+v", pve)
	}

	// The icon is served sandboxed.
	resp, body := do(t, nil, "GET", srv.URL+"/api/home/icon/"+strings.ReplaceAll(key, ":", "%3A"), "")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/svg+xml" || body != string(svg) {
		t.Fatalf("icon: %d %s %q", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
		t.Errorf("icon CSP %q", csp)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("icon without nosniff")
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/home/icon/source:pve-01", ""); resp.StatusCode != 404 {
		t.Errorf("missing icon: %d", resp.StatusCode)
	}

	// Rename, pin, add a link, order.
	if resp, body := do(t, nil, "PUT", srv.URL+"/api/home/tiles/"+g.Key, `{"name":"Dashboards","category":"","hidden":null,"pinned":true}`); resp.StatusCode != 204 {
		t.Fatalf("rename: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, nil, "POST", srv.URL+"/api/home/links", `{"name":"Wiki","url":"https://wiki.example.com","category":"Docs","pinned":false}`)
	if resp.StatusCode != 201 || !strings.Contains(body, "link:1") {
		t.Fatalf("link: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/home/links", `{"name":"x","url":"javascript:alert(1)"}`); resp.StatusCode != 400 {
		t.Errorf("javascript link: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/home/tiles/device:x", `{"name":"x"}`); resp.StatusCode != 400 {
		t.Errorf("not a tile: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/home/order", `{"keys":["link:1","`+pve.Key+`"]}`); resp.StatusCode != 204 {
		t.Errorf("order: %d", resp.StatusCode)
	}
	// A card's width (decision 0073): set alone, kept by an edit that leaves it out.
	if resp, body := do(t, nil, "PUT", srv.URL+"/api/home/tiles/link:1", `{"name":"Wiki","category":"Docs","url":"https://wiki.example.com","hidden":null,"pinned":false,"span":2}`); resp.StatusCode != 204 {
		t.Fatalf("span: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "PUT", srv.URL+"/api/home/tiles/link:1", `{"name":"Wiki","category":"Docs","url":"https://wiki.example.com","hidden":null,"pinned":false,"description":"notes"}`); resp.StatusCode != 204 {
		t.Fatalf("edit without span: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/home/tiles/link:1", `{"name":"Wiki","category":"Docs","url":"https://wiki.example.com","hidden":null,"pinned":false,"span":9}`); resp.StatusCode != 400 {
		t.Errorf("span 9: %d", resp.StatusCode)
	}
	// A card's colour (decision 0074): set alone, kept by an edit that leaves it out, checked.
	if resp, body := do(t, nil, "PUT", srv.URL+"/api/home/tiles/link:1", `{"name":"Wiki","category":"Docs","url":"https://wiki.example.com","hidden":null,"pinned":false,"color":"#22C55E","color_style":"gradient"}`); resp.StatusCode != 204 {
		t.Fatalf("color: %d %s", resp.StatusCode, body)
	}
	for _, bad := range []string{`"color":"green"`, `"color":"#22c55e","color_style":"neon"`} {
		if resp, _ := do(t, nil, "PUT", srv.URL+"/api/home/tiles/link:1", `{"name":"Wiki","category":"Docs","url":"https://wiki.example.com","hidden":null,"pinned":false,`+bad+`}`); resp.StatusCode != 400 {
			t.Errorf("color %s: %d", bad, resp.StatusCode)
		}
	}
	// A card's own lines (decision 0104): set alone, kept by an edit that leaves them out; null = the page's.
	if resp, body := do(t, nil, "PUT", srv.URL+"/api/home/tiles/link:1", `{"name":"Wiki","category":"Docs","url":"https://wiki.example.com","hidden":null,"pinned":false,"show":{"address":false,"guest":true}}`); resp.StatusCode != 204 {
		t.Fatalf("show: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "PUT", srv.URL+"/api/home/tiles/link:1", `{"name":"Wiki","category":"Docs","url":"https://wiki.example.com","hidden":null,"pinned":false}`); resp.StatusCode != 204 {
		t.Fatalf("edit without show: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/home/tiles/link:1", `{"name":"Wiki","url":"https://wiki.example.com","show":{"adress":false}}`); resp.StatusCode != 400 {
		t.Errorf("an unknown line: %d", resp.StatusCode)
	}
	h = get()
	if s := h.Tiles[1].Show; s == nil || s.Address == nil || *s.Address || s.Guest == nil || !*s.Guest || s.Device != nil || s.Description != nil {
		t.Errorf("the link's lines: %+v", s)
	}
	if h.Tiles[0].Show != nil {
		t.Errorf("a card without its own lines: %+v", h.Tiles[0].Show)
	}
	if h.Tiles[0].Name != "Dashboards" || !h.Tiles[0].Pinned || h.Tiles[1].Name != "Wiki" || h.Tiles[2].App != "proxmox" {
		t.Errorf("after edits: %+v", h.Tiles)
	}
	if h.Tiles[1].Span != 2 || h.Tiles[1].Description != "notes" || h.Tiles[1].Color != "#22c55e" || h.Tiles[1].ColorStyle != "gradient" {
		t.Errorf("the link's span, description and colour: %+v", h.Tiles[1])
	}
	// Reset the tile, remove the link.
	if resp, _ := do(t, nil, "DELETE", srv.URL+"/api/home/tiles/"+g.Key, ""); resp.StatusCode != 204 {
		t.Errorf("reset: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", srv.URL+"/api/home/tiles/"+pve.Key, ""); resp.StatusCode != 204 {
		t.Errorf("reset of a tile with only an order: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", srv.URL+"/api/home/tiles/link:1", ""); resp.StatusCode != 204 {
		t.Errorf("remove link: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", srv.URL+"/api/home/tiles/link:1", ""); resp.StatusCode != 404 {
		t.Errorf("remove a missing link: %d", resp.StatusCode)
	}
	if h = get(); len(h.Tiles) != 2 || h.Tiles[0].Name == "Dashboards" {
		t.Errorf("after reset: %+v", h.Tiles)
	}

	// Default page.
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/settings", `{"default_page":"account"}`); resp.StatusCode != 400 {
		t.Errorf("bad page: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "PUT", srv.URL+"/api/settings", `{"default_page":"home"}`); resp.StatusCode != 204 {
		t.Errorf("settings: %d", resp.StatusCode)
	}
	if _, body := do(t, nil, "GET", srv.URL+"/api/settings", ""); !strings.Contains(body, `"home"`) {
		t.Errorf("settings: %s", body)
	}

	if resp, _ := do(t, nil, "POST", srv.URL+"/api/home/refresh", "{}"); resp.StatusCode != http.StatusAccepted || refreshed.Load() != 1 {
		t.Errorf("refresh: %d (%d)", resp.StatusCode, refreshed.Load())
	}
}

func TestHomeNeedsLogin(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, PasswordHash: []byte("$2a$10$abcdefghijklmnopqrstuuAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA")}})
	for _, p := range []string{"/api/home", "/api/home/icon/service:1", "/api/settings"} {
		if resp, _ := do(t, nil, "GET", srv.URL+p, ""); resp.StatusCode != 401 {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/home/refresh", "{}"); resp.StatusCode != 401 {
		t.Errorf("refresh: %d", resp.StatusCode)
	}
}
