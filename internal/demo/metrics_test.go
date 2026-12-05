package demo_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/metrics"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

// demoMetricsSeriesCap is the most series the demo lab may expose (M28). The
// series are one per device, service, link and so on, so a number that creeps
// up means a label that isn't bounded. Raise it on purpose, with the reason.
const demoMetricsSeriesCap = 250

// M28 on the demo: the built-in lab scraped with a metrics token. The output
// follows the format, stays bounded, shows a stopped service as 0 within the
// check loop's own retries, and a UPS on battery during the scripted power cut.
func TestMetricsOnTheDemo(t *testing.T) {
	ctx := context.Background()
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "demo.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg, err := demo.Config(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Now().Add(-time.Hour)}
	l := demo.New(c.Now)
	loops := &api.LoopStats{}
	sched := &scheduler.Scheduler{Collectors: l.Collectors(), Store: st, Interval: cfg.Schedule.Collectors,
		Timeout: cfg.Schedule.CollectorTimeout, GoneAfter: cfg.Schedule.GoneAfterCycles, HealthEvery: cfg.Schedule.Health,
		HealthRules: cfg.Health, Log: log, Now: c.Now, Done: func(cy *scheduler.Cycle) { loops.CycleDone(cy.Started, cy.Took) }}
	loop := &scheduler.CheckLoop{Store: st, Interval: cfg.Schedule.Checks, Retry: cfg.Services.Retry,
		Timeout: cfg.Services.Timeout, Discoverer: l, RunCheck: l.RunCheck, Rescan: time.Hour, Log: log, Now: c.Now,
		Done: func(r *scheduler.Round) { loops.RoundDone(r.At, r.Took) }}
	step := func() {
		t.Helper()
		if _, err := sched.RunCycle(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := loop.Discover(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := loop.RunRound(ctx); err != nil {
			t.Fatal(err)
		}
	}
	step()
	if err := demo.SeedPower(ctx, st); err != nil {
		t.Fatal(err)
	}

	collectors := make([]api.CollectorInfo, 0, len(l.Collectors()))
	for _, col := range l.Collectors() {
		collectors = append(collectors, api.CollectorInfo{Name: col.Name(), Kind: col.Kind()})
	}
	srv := httptest.NewServer(api.New(api.Deps{Log: log, Store: st, Data: st, Collectors: collectors, Loops: loops,
		Build: api.BuildInfo{Version: "test", Commit: "abc", Date: "today"}, Health: cfg.Health, Power: api.PowerSetup{Currency: "EUR"},
		Auth: api.AuthConfig{Mode: api.AuthPassword, PasswordHash: []byte("$2a$04$unused"), Tokens: st}}))
	t.Cleanup(srv.Close)
	secret := "rwt_demo-metrics-token-for-the-test-0123456789"
	if _, err := st.CreateToken(ctx, store.APIToken{Name: "prom", Hint: "6789", Scopes: []string{"metrics"}, Created: time.Now()}, sha256Hex(secret)); err != nil {
		t.Fatal(err)
	}
	scrape := func() string {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/metrics", nil)
		req.Header.Set("Authorization", "Bearer "+secret)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != metrics.ContentType {
			t.Fatalf("/metrics: %d %s\n%s", resp.StatusCode, resp.Header.Get("Content-Type"), b)
		}
		if bad := metrics.Lint(string(b)); len(bad) != 0 {
			t.Fatalf("the demo's output breaks the format: %v", bad)
		}
		return string(b)
	}
	series := func(out string) int {
		n := 0
		for _, line := range strings.Split(out, "\n") {
			if line != "" && !strings.HasPrefix(line, "#") {
				n++
			}
		}
		return n
	}
	wikiUp := regexp.MustCompile(`(?m)^rackward_service_up\{[^}]*device="wiki-01"[^}]*service="HTTP :8000"[^}]*\} (\d)$`)
	upsBattery := regexp.MustCompile(`(?m)^rackward_ups_on_battery\{[^}]*\} (\d)$`)

	// Walk the scripted period in 30-second steps and read the lab at each one.
	var sawDown, sawUp, sawOnBattery, sawOnMains bool
	var out string
	for range int(demo.Period / (30 * time.Second)) {
		c.Add(30 * time.Second)
		step()
		out = scrape()
		if m := wikiUp.FindStringSubmatch(out); m != nil {
			sawDown = sawDown || m[1] == "0"
			sawUp = sawUp || m[1] == "1"
		}
		if m := upsBattery.FindStringSubmatch(out); m != nil {
			sawOnBattery = sawOnBattery || m[1] == "1"
			sawOnMains = sawOnMains || m[1] == "0"
		}
		if n := series(out); n > demoMetricsSeriesCap {
			t.Fatalf("%d series, the cap is %d (raise it on purpose, or find the unbounded label)", n, demoMetricsSeriesCap)
		}
	}
	if !sawDown || !sawUp {
		t.Errorf("wiki-01's HTTP check never read both 0 and 1 over the period (down %v, up %v)", sawDown, sawUp)
	}
	if !sawOnBattery || !sawOnMains {
		t.Errorf("the UPS never read both on battery and on mains (battery %v, mains %v)", sawOnBattery, sawOnMains)
	}
	t.Logf("the demo lab exposes %d series in %d families", series(out), strings.Count(out, "# TYPE "))

	for _, want := range []string{"rackward_device_up{", "rackward_link_up{", "rackward_link_speed_bits_per_second{", "rackward_service_check_latency_seconds{",
		"rackward_ups_load_ratio{", "rackward_ups_runtime_seconds{", "rackward_device_power_watts{", "rackward_lab_power_watts ",
		"rackward_health_status{", "rackward_backup_ok{", "rackward_backup_age_seconds{", "rackward_collector_up{", "rackward_build_info{",
		"rackward_cycle_duration_seconds ", "rackward_cycle_last_timestamp_seconds ", "rackward_check_loop_duration_seconds ",
		"rackward_alerts_open{state=\"open\"}"} {
		if !strings.Contains(out, want) {
			t.Errorf("the demo's metrics have no %s", want)
		}
	}
	if strings.Contains(logs.String(), "dropped") {
		t.Errorf("series were dropped as duplicates:\n%s", logs.String())
	}
	// The anonymous scrape is refused.
	anon, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	_ = anon.Body.Close()
	if anon.StatusCode != 401 {
		t.Errorf("anonymous: %d", anon.StatusCode)
	}
}
