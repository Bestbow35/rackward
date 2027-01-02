package api

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/scrub"
	"github.com/Bestbow35/rackward/internal/store"
)

// showcaseStore is the recorded lab plus what a real lab adds by hand: a rack
// with labels, an asset with a serial, a proxied domain, a DNS record and map
// positions. Every identifier in it counts as real.
func showcaseStore(t *testing.T) (*store.Store, *diff.State, int64) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "p.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	res := labResult(t)
	var proxy string
	for _, d := range res.Devices {
		if d.ParentID != "" && proxy == "" {
			proxy = d.ID
		}
	}
	res.Routes = append(res.Routes, model.Route{DeviceID: proxy, Proxy: "npm", Host: "jellyfin.smith-family.net",
		Backend: "http://10.0.0.77:8096", TLS: true, Enabled: true, Source: "npm"})
	res.DNS = append(res.DNS, model.DNSServer{DeviceID: proxy, Kind: "pihole", Source: "pihole", DNS: true,
		Records: []model.DNSRecord{{Name: "printer.smith-family.net", Type: "A", Value: "10.0.0.88", Enabled: true}}})
	next, evs := diff.Diff(nil, res, diff.Options{Now: t0, GoneAfter: 2})
	if _, err := st.SaveCycle(ctx, next, evs, []store.Run{{Collector: "unifi", Started: t0, Finished: t0, OK: true}}); err != nil {
		t.Fatal(err)
	}
	rack, err := st.AddRack(ctx, "Smith basement rack", 12, 19)
	if err != nil {
		t.Fatal(err)
	}
	var sw, host string
	var pos []store.Position
	for i, d := range next.Devices {
		switch {
		case d.Kind == model.KindSwitch && sw == "":
			sw = d.ID
		case d.Kind == model.KindServer && !d.IsGuest() && host == "":
			host = d.ID
		}
		if i%2 == 0 {
			pos = append(pos, store.Position{DeviceID: d.ID, X: float64(i * 30), Y: float64(i * 20)})
		}
	}
	if _, err := st.SaveLayout(ctx, pos); err != nil {
		t.Fatal(err)
	}
	for _, it := range []store.RackItem{
		{RackID: rack, Kind: "switch", DeviceID: sw, Position: 12, Height: 1},
		{RackID: rack, Kind: "patch", Label: "Johns patch panel", Position: 11, Height: 1},
		{RackID: rack, Kind: "server", DeviceID: host, Label: "Hypervisor of Jane", Position: 6, Height: 2},
		{RackID: rack, Kind: "ups", Label: "UPS-Garage-West", Model: "Smart-UPS 1500", Position: 1, Height: 2},
	} {
		if _, err := st.AddRackItem(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.AddAsset(ctx, store.AssetInput{Name: "Spare drive from Jane", Serial: "WD-WCC7K1234567", Quantity: 1,
		Status: "spare"}, "admin", t0); err != nil {
		t.Fatal(err)
	}
	state, err := st.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return st, state, rack
}

// realValues is the fixture leak checker's mapping, filled with every
// identifier the store holds, real → anything. It is not the showcase's own
// search: the two must agree without knowing each other.
func realValues(t *testing.T, st *store.Store, state *diff.State) *scrub.Map {
	t.Helper()
	m := scrub.NewMap()
	racks, _ := st.Racks(context.Background())
	assets, _ := st.Assets(context.Background())
	lab := labIdentifiers(state, racks, nil, assets)
	for _, d := range lab.Devices {
		if d.App != "" {
			continue // "radarr" says what it is, not whose
		}
		for _, n := range d.Names {
			m.Names[n] = "x"
		}
	}
	for _, o := range lab.Own {
		if o.Noun == "Rack" || o.Noun == "Item" {
			for _, n := range o.Names {
				m.Names[n] = "x"
			}
		}
	}
	for _, d := range append(lab.Domains, "smith-family.net") {
		m.Names[d] = "x"
	}
	for _, x := range lab.Serials {
		m.Serials[x] = "x"
	}
	for _, ip := range lab.IPs {
		if strings.Contains(ip, ":") {
			m.IPv6[ip] = "x"
		} else {
			m.IPv4[ip] = "x"
		}
	}
	for _, mac := range lab.MACs {
		m.MACs[model.MustMAC(mac)] = "x"
	}
	// A device named after its model or kind shows that, not the lab.
	for _, d := range state.Devices {
		m.Allow = append(m.Allow, d.Vendor, d.Model, d.ModelCode)
	}
	m.Allow = append(m.Allow, "switch", "router", "server", "nas", "client", "device")
	if len(m.Names) < 10 || len(m.MACs) < 10 || len(m.IPv4) < 5 {
		t.Fatalf("too few real values to mean anything: %d names, %d MACs, %d IPs", len(m.Names), len(m.MACs), len(m.IPv4))
	}
	return m
}

// showGet reads a route as the showcase's frame does.
func showGet(t *testing.T, base, path, look string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, base+"/api/showcase/data/"+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(showHeader, look)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

// M25 Done-when, for the pages as they are (decision 0132): nothing the
// showcase's frame can read holds a real IP, MAC, name, serial or domain.
func TestShowcaseDataLeaksNothing(t *testing.T) {
	st, state, _ := showcaseStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	m := realValues(t, st, state)

	raw, out := collector.Raw{}, collector.Raw{}
	for pattern := range showRoutes {
		path := strings.TrimPrefix(pattern, "GET /api/")
		if strings.Contains(path, "{") || path == "gear" {
			continue
		}
		resp, body := do(t, nil, http.MethodGet, srv.URL+"/api/"+path, "")
		if resp.StatusCode != http.StatusOK {
			continue // not set up in this test
		}
		raw[path+".json"] = []byte(body)
		for _, look := range []string{"", "addresses=1", "names=kinds&models=0", "addresses=1&titles=1"} {
			code, body := showGet(t, srv.URL, path, look)
			if code != http.StatusOK || !json.Valid([]byte(body)) {
				t.Fatalf("%s (%s): %d %.200s", path, look, code, body)
			}
			out[path+"?"+look+".json"] = []byte(body)
		}
	}
	for _, must := range []string{"topology", "devices", "racks", "ipam", "routes", "dns", "assets", "events"} {
		if out[must+"?.json"] == nil {
			t.Errorf("%s isn't in the showcase", must)
		}
	}
	if leaks := m.Leaks(out); len(leaks) > 0 {
		t.Errorf("the showcase leaks:\n%s", strings.Join(leaks, "\n"))
	}
	if !strings.Contains(string(out["topology?addresses=1.json"]), `"10.`) || strings.Contains(string(out["topology?.json"]), `"10.`) {
		t.Error("made-up addresses only when asked for")
	}
	// The checker does see real values: the routes themselves are full of them.
	if leaks := m.Leaks(raw); len(leaks) < 20 {
		t.Errorf("the real answers should be full of names, found %v", leaks)
	}
}

// The frame gets the showcase's routes and no other, and never a real ID.
func TestShowcaseDataIsAnAllowList(t *testing.T) {
	st, state, _ := showcaseStore(t)
	fp, err := faceplate.New(faceplate.Options{Overrides: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Faceplates: fp})
	for _, path := range []string{"logs", "notes/1", "configs", "dr", "tokens", "audit", "showcase", "shares", "showcase/data/devices", "../devices", "nothing"} {
		if code, body := showGet(t, srv.URL, path, ""); code == http.StatusOK {
			t.Errorf("%s: %d %.120s", path, code, body)
		}
	}
	if code, body := showGet(t, srv.URL, "sources", ""); code != http.StatusOK || !strings.Contains(body, `"sources":[]`) {
		t.Errorf("sources: %d %s", code, body)
	}
	if code, _ := showGet(t, srv.URL, "devices/"+state.Devices[0].ID+"/ports", ""); code != http.StatusNotFound {
		t.Errorf("a real device ID: %d", code)
	}
	_, body := showGet(t, srv.URL, "devices", "")
	devs := decode[struct{ Devices []struct{ ID string } }](t, body).Devices
	if len(devs) == 0 {
		t.Fatal("no devices")
	}
	if code, body := showGet(t, srv.URL, "devices/"+devs[0].ID+"/ports", ""); code != http.StatusOK {
		t.Errorf("a made-up device ID: %d %s", code, body)
	}
	if resp, _ := do(t, nil, http.MethodPost, srv.URL+"/api/showcase/data/devices", "{}"); resp.StatusCode < http.StatusBadRequest {
		t.Errorf("a write is answered: %d", resp.StatusCode)
	}
}

// What people type, and what a picture shows, is searched before it leaves.
func TestShowcaseRefusesRealNames(t *testing.T) {
	st, _, _ := showcaseStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	_, _ = do(t, nil, http.MethodPut, srv.URL+"/api/showcase/settings", `{"sharing":true}`)
	for _, text := range []string{"Smith basement rack", "Lab at smith-family.net", "Lab 10.0.0.77"} {
		resp, body := do(t, nil, http.MethodGet, srv.URL+"/api/showcase/card?title="+url.QueryEscape(text), "")
		if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "leaks") {
			t.Errorf("card titled %q: %d %s", text, resp.StatusCode, body)
		}
		if resp, _ := do(t, nil, http.MethodPost, srv.URL+"/api/showcase/check", "Map\n"+text+"\nswitch-01"); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("a picture showing %q: %d", text, resp.StatusCode)
		}
		if resp, _ := postShare(t, nil, srv.URL+"/api/shares", ShowSpec{Items: []string{"card"}, Title: text}, nil); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("a link titled %q: %d", text, resp.StatusCode)
		}
		pics := []sharePicture{{Item: "map", Text: "router-01 " + text, Width: 10}}
		if resp, _ := postShare(t, nil, srv.URL+"/api/shares", ShowSpec{Items: []string{"map"}}, pics); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("a link with a picture showing %q: %d", text, resp.StatusCode)
		}
	}
	if resp, _ := do(t, nil, http.MethodPost, srv.URL+"/api/showcase/check", "Map · switch-01 · 14 up"); resp.StatusCode != http.StatusNoContent {
		t.Errorf("a harmless picture: %d", resp.StatusCode)
	}
	if resp, svg := do(t, nil, http.MethodGet, srv.URL+"/api/showcase/card?title=Basement+lab", ""); resp.StatusCode != http.StatusOK ||
		resp.Header.Get("Content-Type") != "image/svg+xml" || !strings.HasPrefix(svg, "<svg") {
		t.Errorf("the card: %d %.80s", resp.StatusCode, svg)
	}
	for _, sp := range []ShowSpec{{}, {Items: []string{"floor"}}, {Items: []string{"map"}, Size: "huge"}, {Items: []string{"map"}}, {Items: []string{"rack:999"}}} {
		if resp, _ := postShare(t, nil, srv.URL+"/api/shares", sp, nil); resp.StatusCode < 400 || resp.StatusCode >= 500 {
			t.Errorf("%+v without pictures: %d", sp, resp.StatusCode)
		}
	}
}

// postShare uploads a link's pictures as the page does.
func postShare(t *testing.T, c *http.Client, to string, sp ShowSpec, pics []sharePicture) (*http.Response, string) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	head, err := json.Marshal(shareBody{ShowSpec: sp, Pictures: pics})
	if err != nil {
		t.Fatal(err)
	}
	_ = mw.WriteField("share", string(head))
	for i := range pics {
		w, err := mw.CreateFormFile("png"+strconv.Itoa(i), "p.png")
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(w, image.NewGray(image.Rect(0, 0, 20, 12))); err != nil {
			t.Fatal(err)
		}
	}
	_ = mw.Close()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, to, &b)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp, string(out)
}

// M25 Done-when: a share link works logged-out and stops working when
// revoked. It is off by default and gives no access to the API.
func TestShareLinks(t *testing.T) {
	st, _, _ := showcaseStore(t)
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct horse"), bcrypt.MinCost)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, PasswordHash: hash}})
	admin := jarClient(t)
	if resp, _ := do(t, admin, http.MethodPost, srv.URL+"/api/login", `{"password":"correct horse"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	visitor := jarClient(t)
	pics := []sharePicture{{Item: "map", Text: "switch-01", Width: 10}}
	spec := ShowSpec{Items: []string{"card", "map"}, Title: "Basement lab"}

	_, body := do(t, admin, http.MethodGet, srv.URL+"/api/showcase", "")
	rep := decode[ShowcaseReport](t, body)
	if rep.Sharing || len(rep.Shares) != 0 || len(rep.Racks) != 1 || rep.Summary == "" {
		t.Fatalf("fresh showcase: %+v", rep)
	}
	if resp, body := postShare(t, admin, srv.URL+"/api/shares", ShowSpec{Items: []string{"map"}}, pics); resp.StatusCode != http.StatusConflict {
		t.Fatalf("share while off: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, visitor, http.MethodPut, srv.URL+"/api/showcase/settings", `{"sharing":true}`); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("settings logged out: %d", resp.StatusCode)
	}
	if resp, _ := do(t, admin, http.MethodPut, srv.URL+"/api/showcase/settings", `{"sharing":true}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("turn on: %d", resp.StatusCode)
	}
	resp, body := postShare(t, admin, srv.URL+"/api/shares", spec, pics)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("share: %d %s", resp.StatusCode, body)
	}
	sh := decode[struct {
		ID    int64
		Token string
		Path  string
	}](t, body)
	if len(sh.Token) < 40 || sh.Path != "/share/"+sh.Token {
		t.Fatalf("share %+v", sh)
	}

	resp, page := do(t, visitor, http.MethodGet, srv.URL+sh.Path, "")
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, "Basement lab") || strings.Count(page, "<svg") != 1 || strings.Count(page, "<img") != 1 {
		t.Fatalf("logged-out view: %d %.200s", resp.StatusCode, page)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.HasPrefix(csp, "default-src 'none'") || strings.Contains(csp, "script") || strings.Contains(page, "<script") {
		t.Errorf("the page may run scripts: %s", csp)
	}
	if resp.Header.Get("Set-Cookie") != "" || !strings.Contains(resp.Header.Get("X-Robots-Tag"), "noindex") {
		t.Errorf("headers %v", resp.Header)
	}
	if resp, f := do(t, visitor, http.MethodGet, srv.URL+sh.Path+"/1.svg", ""); resp.StatusCode != http.StatusOK || !strings.HasPrefix(f, "<svg") {
		t.Errorf("image: %d", resp.StatusCode)
	}
	if resp, f := do(t, visitor, http.MethodGet, srv.URL+sh.Path+"/2.png", ""); resp.StatusCode != http.StatusOK || !strings.HasPrefix(f, "\x89PNG") ||
		resp.Header.Get("Content-Type") != "image/png" {
		t.Errorf("picture: %d", resp.StatusCode)
	}
	for _, p := range []string{sh.Path + "/3.svg", sh.Path + "/0.svg", sh.Path + "/1.png", "/share/" + strings.Repeat("A", 43)} {
		if resp, _ := do(t, visitor, http.MethodGet, srv.URL+p, ""); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
	// The link opens nothing else.
	for _, p := range []string{"/api/topology", "/api/showcase", "/api/devices"} {
		if resp, _ := do(t, visitor, http.MethodGet, srv.URL+p, ""); resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s after viewing a share: %d", p, resp.StatusCode)
		}
	}

	_, body = do(t, admin, http.MethodGet, srv.URL+"/api/showcase", "")
	rep = decode[ShowcaseReport](t, body)
	if len(rep.Shares) != 1 || rep.Shares[0].Views != 1 || rep.Shares[0].Expires != nil || rep.Shares[0].Expired ||
		len(rep.Shares[0].Show.Items) != 2 {
		t.Fatalf("share list %+v", rep.Shares)
	}
	if resp, _ := postShare(t, admin, srv.URL+"/api/shares/"+strconv.FormatInt(sh.ID, 10)+"/refresh", spec, pics); resp.StatusCode != http.StatusNoContent {
		t.Errorf("refresh: %d", resp.StatusCode)
	}
	if resp, _ := do(t, visitor, http.MethodGet, srv.URL+sh.Path, ""); resp.StatusCode != http.StatusOK {
		t.Errorf("after refresh: %d", resp.StatusCode)
	}

	// Sharing off: every link is gone; on again: back.
	_, _ = do(t, admin, http.MethodPut, srv.URL+"/api/showcase/settings", `{"sharing":false}`)
	if resp, _ := do(t, visitor, http.MethodGet, srv.URL+sh.Path, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("sharing off: %d", resp.StatusCode)
	}
	_, _ = do(t, admin, http.MethodPut, srv.URL+"/api/showcase/settings", `{"sharing":true}`)
	if resp, _ := do(t, visitor, http.MethodGet, srv.URL+sh.Path, ""); resp.StatusCode != http.StatusOK {
		t.Errorf("sharing back on: %d", resp.StatusCode)
	}

	// Revoked: gone at once, the page and its images.
	if resp, _ := do(t, admin, http.MethodDelete, srv.URL+"/api/shares/"+strconv.FormatInt(sh.ID, 10), ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke: %d", resp.StatusCode)
	}
	for _, p := range []string{sh.Path, sh.Path + "/1.svg", sh.Path + "/2.png"} {
		if resp, _ := do(t, visitor, http.MethodGet, srv.URL+p, ""); resp.StatusCode != http.StatusNotFound {
			t.Errorf("revoked %s: %d", p, resp.StatusCode)
		}
	}
	if resp, _ := do(t, admin, http.MethodDelete, srv.URL+"/api/shares/"+strconv.FormatInt(sh.ID, 10), ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("revoke twice: %d", resp.StatusCode)
	}
}
