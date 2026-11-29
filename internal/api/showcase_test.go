package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/scrub"
	"github.com/Bestbow35/rackward/internal/showcase"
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
// identifier the store holds, real → anything.
func realValues(t *testing.T, st *store.Store, state *diff.State) *scrub.Map {
	t.Helper()
	m := scrub.NewMap()
	racks, _ := st.Racks(context.Background())
	assets, _ := st.Assets(context.Background())
	sec := labSecrets(state, racks, assets)
	for _, w := range append(append(sec.Words, sec.Domains...), "smith-family.net") {
		m.Names[w] = "x"
	}
	for _, s := range sec.Serials {
		m.Serials[s] = "x"
	}
	for _, ip := range sec.IPs {
		if strings.Contains(ip, ":") {
			m.IPv6[ip] = "x"
		} else {
			m.IPv4[ip] = "x"
		}
	}
	for _, mac := range sec.MACs {
		m.MACs[model.MustMAC(mac)] = "x"
	}
	// Product words: a device named after its model shows its model, not the lab.
	var ds []showcase.Device
	for _, d := range state.Devices {
		ds = append(ds, showcase.Device{Vendor: d.Vendor, Model: d.Model})
		if s := modelOf(d); s != "" {
			ds = append(ds, showcase.Device{Model: s})
		}
	}
	m.Allow = append(showcase.Allowed(ds), "switch", "router", "server", "nas", "client", "device")
	if len(m.Names) < 10 || len(m.MACs) < 10 || len(m.IPv4) < 5 {
		t.Fatalf("too few real values to mean anything: %d names, %d MACs, %d IPs", len(m.Names), len(m.MACs), len(m.IPv4))
	}
	return m
}

func modelOf(d diff.Device) string { return d.ModelCode }

// M25 Done-when: an export of the lab contains no real IP, MAC, name or
// domain, checked with the fixture leak checker.
func TestShowcaseExportLeaksNothing(t *testing.T) {
	st, state, rack := showcaseStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	m := realValues(t, st, state)
	rk := "rack:" + strconv.FormatInt(rack, 10)

	out := collector.Raw{}
	for _, what := range []string{"map", "card", rk} {
		for _, q := range []string{"", "&addresses=1", "&names=hidden&theme=dark", "&models=0&addresses=1"} {
			resp, body := do(t, nil, http.MethodGet, srv.URL+"/api/showcase/image?what="+what+q, "")
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("%s%s: %d %s", what, q, resp.StatusCode, body)
			}
			if ct := resp.Header.Get("Content-Type"); ct != "image/svg+xml" || !strings.HasPrefix(body, "<svg") {
				t.Fatalf("%s%s: %s %.80s", what, q, ct, body)
			}
			out[what+q+".svg"] = []byte(body)
		}
	}
	if !strings.Contains(string(out["map&addresses=1.svg"]), "10.") {
		t.Error("addresses asked for, none drawn")
	}
	if !strings.Contains(string(out[rk+".svg"]), "Patch panel") || !strings.Contains(string(out[rk+".svg"]), "Rack 1") {
		t.Errorf("rack: unlinked items and the rack should be named by kind:\n%s", out[rk+".svg"])
	}

	// The share page too: what a visitor gets.
	_, _ = do(t, nil, http.MethodPut, srv.URL+"/api/showcase/settings", `{"sharing":true}`)
	resp, body := do(t, nil, http.MethodPost, srv.URL+"/api/shares", `{"items":["card","map","`+rk+`"],"addresses":true}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("share: %d %s", resp.StatusCode, body)
	}
	path := decode[struct{ Path string }](t, body).Path
	_, page := do(t, nil, http.MethodGet, srv.URL+path, "")
	out["share.html"] = []byte(page)
	_, f := do(t, nil, http.MethodGet, srv.URL+path+"/2.svg", "")
	out["share-2.svg"] = []byte(f)

	if leaks := m.Leaks(out); len(leaks) > 0 {
		t.Errorf("the export leaks:\n%s", strings.Join(leaks, "\n"))
	}

	// The checker does see real values: an unscrubbed export is full of them.
	_, raw := do(t, nil, http.MethodGet, srv.URL+"/api/showcase/image?what=map&scrub=0&addresses=1", "")
	_, rawRack := do(t, nil, http.MethodGet, srv.URL+"/api/showcase/image?what="+rk+"&scrub=0", "")
	leaks := m.Leaks(collector.Raw{"raw.svg": []byte(raw), "rack.svg": []byte(rawRack)})
	var names, ips bool
	for _, l := range leaks {
		names = names || strings.Contains(l, ": name ")
		ips = ips || strings.Contains(l, "IPv4")
	}
	if !names || !ips {
		t.Errorf("unscrubbed export: the leak checker should find names and IPs, found %v", leaks)
	}
}

// The guard refuses what the scrubber can't replace: a title naming the lab.
func TestShowcaseGuardRefuses(t *testing.T) {
	st, state, _ := showcaseStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	var name string
	for _, d := range state.Devices {
		if n := displayName(&d); len(n) > 5 && !d.IsGuest() && d.Kind != model.KindClient {
			name = n
			break
		}
	}
	for _, title := range []string{name, "Lab at smith-family.net", "Lab 10.0.0.77"} {
		resp, body := do(t, nil, http.MethodGet, srv.URL+"/api/showcase/image?what=card&title="+urlEscape(title), "")
		if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "leaks") {
			t.Errorf("title %q: %d %s", title, resp.StatusCode, body)
		}
	}
	_, _ = do(t, nil, http.MethodPut, srv.URL+"/api/showcase/settings", `{"sharing":true}`)
	if resp, body := do(t, nil, http.MethodPost, srv.URL+"/api/shares", `{"items":["card"],"title":"`+name+`"}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("share titled %q: %d %s", name, resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, http.MethodPost, srv.URL+"/api/shares", `{"items":["card"],"scrub":false}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unscrubbed share: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, http.MethodGet, srv.URL+"/api/showcase/image?what=card&title=Basement+lab", ""); resp.StatusCode != http.StatusOK {
		t.Errorf("a harmless title: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, http.MethodGet, srv.URL+"/api/showcase/image?what=rack:999", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown rack: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, http.MethodGet, srv.URL+"/api/showcase/image?what=floor", ""); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown image: %d", resp.StatusCode)
	}
}

func urlEscape(s string) string {
	r := strings.NewReplacer(" ", "+", "&", "%26", "#", "%23", "?", "%3F", "'", "%27")
	return r.Replace(s)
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

	_, body := do(t, admin, http.MethodGet, srv.URL+"/api/showcase", "")
	rep := decode[ShowcaseReport](t, body)
	if rep.Sharing || len(rep.Shares) != 0 || len(rep.Racks) != 1 || rep.Stats.Devices == 0 || rep.Summary == "" {
		t.Fatalf("fresh showcase: %+v", rep)
	}
	if resp, body := do(t, admin, http.MethodPost, srv.URL+"/api/shares", `{"items":["map"]}`); resp.StatusCode != http.StatusConflict {
		t.Fatalf("share while off: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, visitor, http.MethodPut, srv.URL+"/api/showcase/settings", `{"sharing":true}`); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("settings logged out: %d", resp.StatusCode)
	}
	if resp, _ := do(t, admin, http.MethodPut, srv.URL+"/api/showcase/settings", `{"sharing":true}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("turn on: %d", resp.StatusCode)
	}
	resp, body := do(t, admin, http.MethodPost, srv.URL+"/api/shares", `{"items":["card","map"],"title":"Basement lab","expires_days":7}`)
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
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, "Basement lab") || strings.Count(page, "<svg") != 2 {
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
	if len(rep.Shares) != 1 || rep.Shares[0].Views != 1 || rep.Shares[0].Expires == nil || rep.Shares[0].Expired ||
		len(rep.Shares[0].Items) != 2 {
		t.Fatalf("share list %+v", rep.Shares)
	}
	if resp, _ := do(t, admin, http.MethodPost, srv.URL+"/api/shares/"+strconv.FormatInt(sh.ID, 10)+"/refresh", ""); resp.StatusCode != http.StatusNoContent {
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
	for _, p := range []string{sh.Path, sh.Path + "/1.svg"} {
		if resp, _ := do(t, visitor, http.MethodGet, srv.URL+p, ""); resp.StatusCode != http.StatusNotFound {
			t.Errorf("revoked %s: %d", p, resp.StatusCode)
		}
	}
	if resp, _ := do(t, admin, http.MethodDelete, srv.URL+"/api/shares/"+strconv.FormatInt(sh.ID, 10), ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("revoke twice: %d", resp.StatusCode)
	}
}
