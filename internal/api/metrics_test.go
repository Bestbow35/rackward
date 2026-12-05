package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/metrics"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// metricsData is a Data holding a made-up state, the services and the runs.
type metricsData struct {
	summaryData
	svcs []store.Service
	runs []store.Run
}

func (d metricsData) LastRuns(context.Context) ([]store.Run, error)     { return d.runs, nil }
func (d metricsData) Services(context.Context) ([]store.Service, error) { return d.svcs, nil }

func f64(v float64) *float64 { return &v }

func metricsLab(now time.Time) (*server, *LoopStats) {
	hourAgo := now.Add(-time.Hour)
	expires := now.Add(10 * 24 * time.Hour)
	dev := func(id, name string, kind model.DeviceKind, st model.Status, present bool, guest model.GuestKind) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: name, Kind: kind, Status: st, GuestKind: guest}, Present: present}
	}
	link := func(id, a, ap, b, bp, status string) diff.Link {
		return diff.Link{Link: model.Link{A: model.Endpoint{DeviceID: a, Interface: ap}, B: model.Endpoint{DeviceID: b, Interface: bp}}, ID: id, Status: status}
	}
	state := &diff.State{
		Devices: []diff.Device{
			dev("sw", "sw-core-01", model.KindSwitch, model.StatusUp, true, ""),
			dev("nas", "nas \"01\"\\x", model.KindServer, model.StatusDown, true, ""), // a name that needs escaping
			dev("odd", "odd-01", model.KindServer, model.StatusUnknown, true, ""),
			dev("gone", "gone-01", model.KindServer, model.StatusDown, false, ""),
			dev("phone", "phone-01", model.KindClient, model.StatusDown, true, ""),
			dev("vm1", "web-01", model.KindServer, model.StatusUp, true, model.GuestLXC),
			dev("ups", "ups-01", model.KindOther, model.StatusUp, true, ""),
		},
		Interfaces: []model.Interface{
			{DeviceID: "sw", Name: "1", SpeedMbps: 2500, OperUp: true},
			{DeviceID: "nas", Name: "eth0", SpeedMbps: 1000, OperUp: true},
			{DeviceID: "sw", Name: "2"},
		},
		Links: []diff.Link{link("L1", "sw", "1", "nas", "eth0", diff.LinkUp), link("L2", "sw", "2", "odd", "", diff.LinkDown)},
		Power: []diff.PowerState{{PowerInfo: model.PowerInfo{DeviceID: "ups", Kind: model.PowerUPS, Name: "ups", State: model.UPSOnBattery,
			ChargePct: f64(80), LoadPct: f64(25), RuntimeS: f64(600)}},
			{PowerInfo: model.PowerInfo{DeviceID: "ups", Kind: model.PowerUPS, Name: "ups2", State: model.UPSUnknown}},
			{PowerInfo: model.PowerInfo{DeviceID: "nas", Kind: model.PowerPlug, Name: "plug", Watts: f64(40)}}},
		Health: []diff.HealthItem{
			{Health: model.Health{DeviceID: "nas", Kind: model.HealthDisk, Name: "sda", Status: model.HealthOK}},
			{Health: model.Health{DeviceID: "nas", Kind: model.HealthDisk, Name: "sdb", Status: model.HealthDegraded}},
			{Health: model.Health{DeviceID: "nas", Kind: model.HealthPool, Name: "tank", Status: model.HealthWarning, UsedPct: f64(80)}},
			{Health: model.Health{DeviceID: "nas", Kind: model.HealthStorage, Name: "local", Status: model.HealthUnknown, UsedPct: f64(10)}},
			{Health: model.Health{DeviceID: "sw", Kind: model.HealthCert, Name: "app.example.test", Status: model.HealthOK, NotAfter: &expires}},
		},
		Backups: []model.BackupInfo{{Kind: "proxmox", Source: "pve", DeviceID: "nas", Name: "pve",
			Jobs:    []model.BackupJob{{ID: "j", Type: model.JobBackup, Enabled: true, All: true}},
			Protect: []model.BackupTarget{{Target: "ct/1", Name: "web-01", DeviceID: "vm1", Covered: true}},
			Copies: []model.BackupCopy{{Target: "ct/1", Name: "web-01", DeviceID: "vm1", LastRun: &hourAgo, LastStatus: model.BackupOK,
				LastSuccess: &hourAgo}}}},
	}
	svc := func(id int64, name, dev string, present bool, c store.Check) store.Service {
		return store.Service{ID: id, Name: name, DeviceID: "x", DeviceName: dev, DevicePresent: present, Check: c}
	}
	svcs := []store.Service{
		svc(1, "HTTP :80", "web-01", true, store.Check{Kind: "http", Enabled: true, Status: "up", LastOK: true, LastLatencyMS: f64(12.5), LastTS: now}),
		svc(2, "SSH", "web-01", true, store.Check{Kind: "tcp", Enabled: true, Status: "down", LastTS: now}),
		svc(3, "TCP :9", "web-01", true, store.Check{Kind: "tcp", Enabled: true, Status: "paused"}),
		svc(4, "TCP :10", "web-01", true, store.Check{Kind: "tcp", Enabled: false, Status: "up"}),
		svc(5, "TCP :11", "gone-01", false, store.Check{Kind: "tcp", Enabled: true, Status: "up"}),
		svc(6, "TCP :12", "web-01", true, store.Check{Kind: "tcp", Enabled: true, Status: "unknown"}),
	}
	runs := []store.Run{
		{Collector: "unifi", Started: now.Add(-90 * time.Second), Finished: now.Add(-88 * time.Second), OK: true},
		{Collector: "pve", Started: now.Add(-90 * time.Second), Finished: now.Add(-60 * time.Second), OK: false, Error: "boom"},
		{Collector: "off", Started: now.Add(-time.Hour), Finished: now.Add(-time.Hour), OK: true}, // not enabled: no series
	}
	loops := &LoopStats{}
	s := &server{data: metricsData{summaryData{state}, svcs, runs}, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		collectorList: []CollectorInfo{{Name: "unifi", Kind: "unifi"}, {Name: "pve", Kind: "proxmox"}, {Name: "new", Kind: "snmp"}},
		rules:         config.Health{BackupMaxAge: 8 * 24 * time.Hour, StorageWarn: 85, StorageDegraded: 95},
		build:         BuildInfo{Version: "1.2.3", Commit: "abc1234", Date: "2026-12-04"}, loops: loops}
	return s, loops
}

func scrape(t *testing.T, s *server, now time.Time) string {
	t.Helper()
	set, err := s.buildMetrics(context.Background(), now)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	_, _ = set.WriteTo(&b)
	if bad := metrics.Lint(b.String()); len(bad) != 0 {
		t.Fatalf("the output breaks the format: %v\n%s", bad, b.String())
	}
	if set.Duplicates() != 0 {
		t.Errorf("%d series were written twice", set.Duplicates())
	}
	return b.String()
}

func TestMetricsContent(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	s, loops := metricsLab(now)
	loops.CycleDone(now.Add(-time.Minute), 1500*time.Millisecond)
	loops.RoundDone(now.Add(-5*time.Second), 250*time.Millisecond)
	out := scrape(t, s, now)

	for _, want := range []string{
		// devices: up and down, never unknown, a gone one or a client; the name is escaped
		`rackward_device_up{device="sw-core-01",guest="",id="sw",kind="switch"} 1`,
		`rackward_device_up{device="nas \"01\"\\x",guest="",id="nas",kind="server"} 0`,
		`rackward_device_up{device="web-01",guest="lxc",id="vm1",kind="server"} 1`,
		// services: up, down; latency for the passing one only
		`rackward_service_up{check="http",device="web-01",id="1",service="HTTP :80"} 1`,
		`rackward_service_up{check="tcp",device="web-01",id="2",service="SSH"} 0`,
		`rackward_service_check_latency_seconds{check="http",device="web-01",id="1",service="HTTP :80"} 0.0125`,
		// links: the slower end's speed, in bits a second
		`rackward_link_up{a="sw-core-01",a_port="1",b="nas \"01\"\\x",b_port="eth0",id="L1"} 1`,
		`rackward_link_up{a="sw-core-01",a_port="2",b="odd-01",b_port="",id="L2"} 0`,
		`rackward_link_speed_bits_per_second{a="sw-core-01",a_port="1",b="nas \"01\"\\x",b_port="eth0",id="L1"} 1e+09`,
		// UPS
		`rackward_ups_on_battery{device="ups-01",id="ups",ups="ups"} 1`,
		`rackward_ups_battery_charge_ratio{device="ups-01",id="ups",ups="ups"} 0.8`,
		`rackward_ups_load_ratio{device="ups-01",id="ups",ups="ups"} 0.25`,
		`rackward_ups_runtime_seconds{device="ups-01",id="ups",ups="ups"} 600`,
		// health: ok 0, warning 1, degraded 2, unknown none
		`rackward_health_status{device="nas \"01\"\\x",id="nas",kind="disk",name="sda"} 0`,
		`rackward_health_status{device="nas \"01\"\\x",id="nas",kind="disk",name="sdb"} 2`,
		`rackward_health_status{device="nas \"01\"\\x",id="nas",kind="pool",name="tank"} 1`,
		`rackward_storage_used_ratio{device="nas \"01\"\\x",id="nas",kind="pool",name="tank"} 0.8`,
		// certificates and backups
		`rackward_certificate_expiry_timestamp_seconds{device="sw-core-01",id="sw",name="app.example.test"} ` +
			strconv.FormatFloat(float64(now.Add(10*24*time.Hour).Unix()), 'g', -1, 64),
		`rackward_backup_ok{key="guest:vm1",system="proxmox",target="web-01"} 1`,
		`rackward_backup_age_seconds{key="guest:vm1",system="proxmox",target="web-01"} 3600`,
		// Rackward itself
		`rackward_build_info{commit="abc1234",date="2026-12-04",version="1.2.3"} 1`,
		`rackward_collector_up{collector="unifi",kind="unifi"} 1`,
		`rackward_collector_up{collector="pve",kind="proxmox"} 0`,
		`rackward_collector_duration_seconds{collector="pve",kind="proxmox"} 30`,
		`rackward_cycle_duration_seconds 1.5`,
		`rackward_check_loop_duration_seconds 0.25`,
	} {
		if !strings.Contains(out, want+"\n") {
			t.Errorf("missing %s\n---\n%s", want, grepFamily(out, want))
		}
	}
	for _, not := range []string{`id="odd"`, `id="gone"`, `id="phone"`, `service="TCP :`, `rackward_health_status{device="nas \"01\"\\x",id="nas",kind="storage"`, `ups="ups2"`, `collector="new"`,
		`collector="off"`, "rackward_updates_", "rackward_lab_power_watts", "boom"} {
		if strings.Contains(out, not) {
			t.Errorf("should not be there: %s", not)
		}
	}
	// What a Prometheus query would need is all there once, with HELP and TYPE.
	for _, fam := range []string{"rackward_device_up", "rackward_service_up", "rackward_link_up", "rackward_link_speed_bits_per_second",
		"rackward_ups_on_battery", "rackward_health_status", "rackward_certificate_expiry_timestamp_seconds", "rackward_backup_age_seconds",
		"rackward_build_info", "rackward_collector_up", "rackward_cycle_last_timestamp_seconds", "rackward_check_loop_last_round_timestamp_seconds"} {
		if !strings.Contains(out, "# TYPE "+fam+" gauge\n") {
			t.Errorf("%s is missing", fam)
		}
	}
}

// grepFamily shows the lines of the family a missing line belongs to.
func grepFamily(out, line string) string {
	name, _, _ := strings.Cut(line, "{")
	name, _, _ = strings.Cut(name, " ")
	var b strings.Builder
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, name) {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

// Before anything has run there are no timings, and nothing says "0 seconds".
func TestMetricsBeforeTheFirstCycle(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	s, _ := metricsLab(now)
	out := scrape(t, s, now)
	for _, absent := range []string{"rackward_cycle_duration_seconds", "rackward_check_loop_duration_seconds"} {
		if strings.Contains(out, absent) {
			t.Errorf("%s before the loop has run", absent)
		}
	}
	if !strings.Contains(out, "rackward_cycle_last_timestamp_seconds ") {
		t.Error("the last cycle's time comes from the stored runs, so it survives a restart")
	}
	var nilLoops *LoopStats
	nilLoops.CycleDone(now, time.Second) // nil is fine
	nilLoops.RoundDone(now, time.Second)
}

// A lab with nothing in it is still a valid, small scrape.
func TestMetricsOfAnEmptyLab(t *testing.T) {
	s := &server{data: summaryData{state: &diff.State{}}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	out := scrape(t, s, time.Now())
	if !strings.Contains(out, "rackward_build_info") || strings.Contains(out, "rackward_device_up") {
		t.Errorf("empty lab:\n%s", out)
	}
}

func TestMetricsAuth(t *testing.T) {
	l := newTokenLab(t, nil)
	readTok, _ := l.mint(t, "dash")
	metricsTok, metricsID := l.mintScopes(t, "prom", `"metrics"`)

	get := func(hdr ...string) (*http.Response, string) {
		return do(t, nil, "GET", l.url+"/metrics", "", hdr...)
	}
	// Nobody, and a token for something else.
	if resp, _ := get(); resp.StatusCode != 401 || resp.Header.Get("WWW-Authenticate") == "" {
		t.Errorf("anonymous: %d", resp.StatusCode)
	}
	if resp, _ := get(bearerOf(readTok)...); resp.StatusCode != 403 {
		t.Errorf("a read token on /metrics: %d, want 403", resp.StatusCode)
	}
	if resp, _ := get(bearerOf("rwt_nonsense")...); resp.StatusCode != 401 {
		t.Errorf("a bad token: %d", resp.StatusCode)
	}
	// The metrics token reads /metrics, in the format's content type, and only that.
	resp, body := get(bearerOf(metricsTok)...)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != metrics.ContentType || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("metrics token: %d %q %s", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	if bad := metrics.Lint(body); len(bad) != 0 || !strings.Contains(body, "rackward_device_up") {
		t.Errorf("the answer: %v\n%s", bad, body)
	}
	for _, p := range []string{"/api/summary", "/api/devices", "/api/topology"} {
		if resp, _ := do(t, nil, "GET", l.url+p, "", bearerOf(metricsTok)...); resp.StatusCode != 403 {
			t.Errorf("a metrics token on %s: %d, want 403", p, resp.StatusCode)
		}
	}
	for _, m := range []string{"POST", "PUT", "DELETE", "HEAD", "OPTIONS"} {
		if resp, _ := do(t, nil, m, l.url+"/metrics", "{}", bearerOf(metricsTok)...); resp.StatusCode != 403 {
			t.Errorf("%s /metrics with a token: %d, want 403", m, resp.StatusCode)
		}
	}
	// A token never goes in the address.
	if resp, _ := do(t, nil, "GET", l.url+"/metrics?t="+metricsTok, ""); resp.StatusCode != 400 {
		t.Errorf("token in the address: %d", resp.StatusCode)
	}
	// A person signed in can read it in the browser.
	if resp, _ := do(t, l.c, "GET", l.url+"/metrics", ""); resp.StatusCode != 200 {
		t.Errorf("signed in: %d", resp.StatusCode)
	}
	// Revoking stops it on the next scrape.
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/tokens/"+itoa(metricsID), ""); resp.StatusCode != 204 {
		t.Fatalf("revoke: %d", resp.StatusCode)
	}
	if resp, _ := get(bearerOf(metricsTok)...); resp.StatusCode != 401 {
		t.Errorf("revoked: %d", resp.StatusCode)
	}
}

func TestMetricsPublicAndNoLogin(t *testing.T) {
	st, _ := labStore(t)
	// metrics.public: no token needed; a wrong one is still refused, and /api stays closed.
	pub := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, PasswordHash: []byte("x"), Tokens: st, MetricsPublic: true}})
	if resp, body := do(t, nil, "GET", pub.URL+"/metrics", ""); resp.StatusCode != 200 || metrics.Lint(body) != nil {
		t.Errorf("public: %d %v", resp.StatusCode, metrics.Lint(body))
	}
	if resp, _ := do(t, nil, "GET", pub.URL+"/metrics", "", bearerOf("rwt_nonsense")...); resp.StatusCode != 401 {
		t.Errorf("public with a bad token: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", pub.URL+"/api/summary", ""); resp.StatusCode != 401 {
		t.Errorf("public metrics must not open /api: %d", resp.StatusCode)
	}
	// Not public: closed.
	closed := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, PasswordHash: []byte("x"), Tokens: st}})
	if resp, _ := do(t, nil, "GET", closed.URL+"/metrics", ""); resp.StatusCode != 401 {
		t.Errorf("not public: %d", resp.StatusCode)
	}
	// An unknown auth mode locks everything, public or not.
	odd := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: "bogus", MetricsPublic: true}})
	if resp, _ := do(t, nil, "GET", odd.URL+"/metrics", ""); resp.StatusCode != 401 {
		t.Errorf("unknown mode: %d", resp.StatusCode)
	}
	// With no login at all nothing is asked for, here as everywhere.
	open := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	if resp, _ := do(t, nil, "GET", open.URL+"/metrics", ""); resp.StatusCode != 200 {
		t.Errorf("auth none: %d", resp.StatusCode)
	}
	// No store behind it: 503, like the rest.
	none := apiServer(t, Deps{Auth: AuthConfig{Mode: AuthNone}})
	if resp, _ := do(t, nil, "GET", none.URL+"/metrics", ""); resp.StatusCode != 503 {
		t.Errorf("no store: %d", resp.StatusCode)
	}
}

// In proxy mode a scraper doesn't come through the proxy: its token works.
func TestMetricsTokenInProxyMode(t *testing.T) {
	st, _ := labStore(t)
	secret, _ := newTokenSecret()
	if _, err := st.CreateToken(context.Background(), store.APIToken{Name: "prom", Hint: secret[len(secret)-4:], Scopes: []string{ScopeMetrics},
		Created: time.Now().UTC()}, hashToken(secret)); err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthProxy, ProxyHeader: "X-User", Tokens: st}})
	if resp, _ := do(t, nil, "GET", srv.URL+"/metrics", "", bearerOf(secret)...); resp.StatusCode != 200 {
		t.Errorf("proxy mode, token: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/metrics", ""); resp.StatusCode != 401 {
		t.Errorf("proxy mode, nobody: %d", resp.StatusCode)
	}
}

// The scope page lists /metrics, so a person can see what the token opens.
func TestMetricsScopeIsListed(t *testing.T) {
	var found bool
	for _, sc := range scopeList() {
		if sc.Name == ScopeMetrics {
			found = len(sc.Reads) == 1 && sc.Reads[0] == "/metrics"
		}
	}
	if !found || !scopeKnown(ScopeMetrics) {
		t.Errorf("scopes = %+v", scopeList())
	}
}
