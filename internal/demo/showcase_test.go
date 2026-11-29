package demo_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/actions"
	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/scrub"
	"github.com/Bestbow35/rackward/internal/showcase"
	"github.com/Bestbow35/rackward/internal/store"
)

// M25's Done-when on the demo, the fullest lab there is (domains, services,
// power, a rack, assets): every image and the share page hold none of its
// names, addresses, MACs, serials or domains, by the fixture leak checker.
// Nothing here is refused by the guard either: it doesn't cry wolf.
func TestShowcaseOnTheDemo(t *testing.T) {
	ctx := context.Background()
	log := slog.New(slog.DiscardHandler)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "demo.db"), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg, err := demo.Config(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Now().Add(-time.Hour)} // uptime is over the 30 days before now
	l := demo.New(c.Now)
	sched := &scheduler.Scheduler{Collectors: l.Collectors(), Store: st, Interval: cfg.Schedule.Collectors,
		Timeout: cfg.Schedule.CollectorTimeout, GoneAfter: cfg.Schedule.GoneAfterCycles, HealthEvery: cfg.Schedule.Health,
		HealthRules: cfg.Health, Log: log, Now: c.Now}
	loop := &scheduler.CheckLoop{Store: st, Interval: cfg.Schedule.Checks, Retry: cfg.Services.Retry,
		Timeout: cfg.Services.Timeout, Discoverer: l, RunCheck: l.RunCheck, Rescan: time.Hour, Log: log, Now: c.Now}
	for range 2 {
		if _, err := sched.RunCycle(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := loop.Discover(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := loop.RunRound(ctx); err != nil {
			t.Fatal(err)
		}
		c.Add(30 * time.Second)
	}
	if err := demo.SeedPower(ctx, st); err != nil {
		t.Fatal(err)
	}
	if err := demo.SeedFloor(ctx, st); err != nil {
		t.Fatal(err)
	}
	if err := demo.SeedAssets(ctx, st, time.Now()); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(api.Deps{Log: log, Store: st, Data: st, Auth: api.AuthConfig{Mode: api.AuthNone},
		Power: api.PowerSetup{Currency: "EUR"}}))
	t.Cleanup(srv.Close)

	get := func(path string) (int, string) {
		t.Helper()
		resp, err := http.Get(srv.URL + path) //nolint:noctx // test server
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	racks, err := st.Racks(ctx)
	if err != nil || len(racks) == 0 {
		t.Fatalf("the demo has a rack: %v", err)
	}
	items := []string{"map", "card"}
	for _, r := range racks {
		items = append(items, "rack:"+strconv.FormatInt(r.ID, 10))
	}
	out := collector.Raw{}
	for _, it := range items {
		for _, q := range []string{"", "&addresses=1&theme=dark", "&names=hidden"} {
			code, body := get("/api/showcase/image?what=" + url.QueryEscape(it) + q)
			if code != http.StatusOK {
				t.Fatalf("%s%s: %d %s", it, q, code, body)
			}
			out[it+q+".svg"] = []byte(body)
		}
	}
	// The demo's numbers reach the card.
	card := string(out["card.svg"])
	for _, want := range []string{"services", "uptime, 30 days", "power draw", "VMs and containers"} {
		if !strings.Contains(card, want) {
			t.Errorf("card lacks %q", want)
		}
	}

	req, _ := http.NewRequestWithContext(ctx, http.MethodPut, srv.URL+"/api/showcase/settings", strings.NewReader(`{"sharing":true}`))
	req.Header.Set("Content-Type", "application/json")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("sharing on: %v", err)
	}
	body := `{"items":["` + strings.Join(items, `","`) + `"],"addresses":true,"title":"Demo lab"}`
	resp, err := http.Post(srv.URL+"/api/shares", "application/json", strings.NewReader(body)) //nolint:noctx // test server
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("share: %d %s", resp.StatusCode, b)
	}
	path := string(b)[strings.Index(string(b), `"/share/`)+1:]
	path = path[:strings.Index(path, `"`)]
	code, page := get(path)
	if code != http.StatusOK || strings.Count(page, "<svg") != len(items) {
		t.Fatalf("share page: %d", code)
	}
	out["share.html"] = []byte(page)

	m := demoValues(ctx, t, st)
	if leaks := m.Leaks(out); len(leaks) > 0 {
		t.Errorf("the demo's export leaks:\n%s", strings.Join(leaks, "\n"))
	}
	// The checker sees the demo's values in an unscrubbed image.
	_, raw := get("/api/showcase/image?what=map&scrub=0&addresses=1")
	if leaks := m.Leaks(collector.Raw{"raw.svg": []byte(raw)}); len(leaks) < 10 {
		t.Errorf("an unscrubbed map should be full of real values, found %d", len(leaks))
	}
}

// demoValues are the demo's identifiers, read straight from the store (not
// through the API's own list), as the fixture leak checker's mapping.
func demoValues(ctx context.Context, t *testing.T, st *store.Store) *scrub.Map {
	t.Helper()
	state, err := st.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m := scrub.NewMap()
	name := func(xs ...string) {
		for _, x := range xs {
			if x = strings.TrimSpace(x); x != "" {
				m.Names[x] = "x"
			}
		}
	}
	var ds []showcase.Device
	for _, d := range state.Devices {
		name(d.Name, d.Hostname)
		if d.MgmtIP != "" {
			m.IPv4[d.MgmtIP] = "x"
		}
		for _, mac := range d.MACs {
			m.MACs[model.MustMAC(mac)] = "x"
		}
		if d.Serial != "" {
			m.Serials[d.Serial] = "x"
		}
		ds = append(ds, showcase.Device{Vendor: d.Vendor, Model: d.Model}, showcase.Device{Model: d.ModelCode})
	}
	for _, x := range state.Interfaces {
		if n := model.MustMAC(x.MAC); n != "" {
			m.MACs[n] = "x"
		}
	}
	for _, a := range state.Addresses {
		if strings.Contains(a.IP, ":") {
			m.IPv6[a.IP] = "x"
		} else {
			m.IPv4[a.IP] = "x"
		}
	}
	for _, r := range state.Routes {
		name(strings.TrimPrefix(r.Host, "*."))
		if labels := strings.Split(strings.TrimPrefix(r.Host, "*."), "."); len(labels) >= 2 {
			name(strings.Join(labels[len(labels)-2:], ".")) // the registered domain
		}
	}
	racks, _ := st.Racks(ctx)
	for _, r := range racks {
		name(r.Name)
		for _, it := range r.Items {
			name(it.Label)
		}
	}
	assets, _ := st.Assets(ctx)
	for _, a := range assets {
		name(a.Name)
		if a.Serial != "" {
			m.Serials[a.Serial] = "x"
		}
	}
	m.Allow = showcase.Allowed(ds)
	if len(state.Routes) == 0 || len(m.Names) < 20 || len(m.IPv4) < 10 || len(m.MACs) < 10 {
		t.Fatalf("too few demo values: %d routes, %d names, %d IPs, %d MACs", len(state.Routes), len(m.Names), len(m.IPv4), len(m.MACs))
	}
	return m
}

// The demo never has actions (decision 0023): no login, nothing enabled.
func TestDemoHasNoActions(t *testing.T) {
	cfg, err := demo.Config(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Actions.Enabled || actions.New(cfg.Actions, actions.Options{}).Enabled() {
		t.Error("the demo has actions on")
	}
}
