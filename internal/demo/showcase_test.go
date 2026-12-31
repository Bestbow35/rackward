package demo_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
	"github.com/Bestbow35/rackward/internal/store"
)

// M25's Done-when on the demo, the fullest lab there is (domains, services,
// power, a rack, assets): nothing the showcase's pages read holds one of its
// names, addresses, MACs, serials or domains, by the fixture leak checker, and
// every field they get has a rule (decision 0132).
func TestShowcaseOnTheDemo(t *testing.T) {
	ctx := context.Background()
	var said bytes.Buffer
	log := slog.New(slog.NewTextHandler(&said, &slog.HandlerOptions{Level: slog.LevelDebug}))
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
	if err := demo.SeedIPRecords(ctx, st, time.Now()); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.New(api.Deps{Log: log, Store: st, Data: st, Auth: api.AuthConfig{Mode: api.AuthNone},
		Power: api.PowerSetup{Currency: "EUR"}}))
	t.Cleanup(srv.Close)

	get := func(path string, look ...string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Rackward-Showcase", strings.Join(look, "&"))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	// Every route the pages read, in every look.
	routes := []string{"topology", "devices", "events", "racks", "bmcs", "faceplates", "home", "services", "health", "power", "backups", "updates",
		"ipam", "exposure", "routes", "routers", "dns", "alerts", "assets", "settings"}
	raw, out := collector.Raw{}, collector.Raw{}
	for _, r := range routes {
		code, body := get("/api/" + r)
		if code != http.StatusOK {
			continue // not set up in this test
		}
		raw[r+".json"] = []byte(body)
		for _, look := range []string{"", "addresses=1", "names=kinds"} {
			code, body := get("/api/showcase/data/"+r, look)
			if code != http.StatusOK {
				t.Fatalf("%s (%s): %d %s", r, look, code, body)
			}
			out[r+"?"+look+".json"] = []byte(body)
		}
	}
	if len(raw) < 12 {
		t.Fatalf("only %d routes answer", len(raw))
	}
	// A field nobody decided about is left out of the pictures: decide in internal/showcase/rules.go.
	if s := said.String(); strings.Contains(s, "no rule says") {
		t.Errorf("fields without a rule:\n%s", s)
	}
	m := demoValues(ctx, t, st)
	if leaks := m.Leaks(out); len(leaks) > 0 {
		t.Errorf("the demo's showcase leaks:\n%s", strings.Join(leaks, "\n"))
	}
	if leaks := m.Leaks(raw); len(leaks) < 10 {
		t.Errorf("the real answers should be full of names, found %d", len(leaks))
	}
	// The demo's numbers reach the card.
	_, card := get("/api/showcase/card")
	for _, want := range []string{"services", "uptime, 30 days", "power draw", "VMs and containers"} {
		if !strings.Contains(card, want) {
			t.Errorf("card lacks %q", want)
		}
	}
}

// plainNames are names in the demo that say what a thing is, not whose: the showcase keeps them.
var plainNames = []string{"actualbudget", "bookstack", "fileflows", "flaresolverr", "grafana", "homeassistant", "homepage", "immich", "jellyfin", "nextcloud",
	"nginx", "openwrt", "pihole", "plex", "prometheus", "prowlarr", "qbittorrent", "radarr", "seerr", "sonarr", "syncthing", "uptime-kuma", "smart-home",
	"patch-01"}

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
		m.Allow = append(m.Allow, d.Vendor, d.Model, d.ModelCode)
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
		if strings.HasSuffix(r.Host, ".example.com") {
			continue // nobody's already: what a made-up domain looks like
		}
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
	m.Allow = append(m.Allow, plainNames...)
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
