package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

func TestProbeReplay(t *testing.T) {
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"probe", "swos", "-replay", "../../testdata/swos/2.18"}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var s collector.Snapshot
	if err := json.Unmarshal(out.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if s.Kind != "swos" || len(s.Devices) != 1 || len(s.FDB) == 0 {
		t.Errorf("snapshot = %d devices, %d fdb", len(s.Devices), len(s.FDB))
	}
	if code := run(context.Background(), []string{"probe", "nope", "-replay", "."}, &out, &errb); code != 2 {
		t.Errorf("unknown kind: exit %d", code)
	}
	if code := run(context.Background(), []string{"probe"}, &out, &errb); code != 2 {
		t.Errorf("no target: exit %d", code)
	}
}

func TestLinksFromSnapshots(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []struct{ kind, dir string }{
		{"unifi", "../../testdata/unifi/unifi-os"},
		{"swos", "../../testdata/swos/2.18"},
		{"proxmox", "../../testdata/proxmox/9.2"},
	} {
		var out, errb bytes.Buffer
		if code := run(context.Background(), []string{"probe", f.kind, "-replay", f.dir}, &out, &errb); code != 0 {
			t.Fatalf("%s: %s", f.kind, errb.String())
		}
		if err := os.WriteFile(filepath.Join(dir, f.kind+".json"), out.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"links", "-snapshots", dir}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	table := out.String()
	for _, want := range []string{"A DEVICE", "lldp    100", "lacp    60", "LAG2 ↔ bond0", "Guests (attached to their host"} {
		if !strings.Contains(table, want) {
			t.Errorf("table lacks %q:\n%s", want, table)
		}
	}
	if strings.Contains(table, "POSSIBLE DUPLICATES") {
		t.Errorf("duplicates reported:\n%s", table)
	}

	out.Reset()
	if code := run(context.Background(), []string{"links", "-snapshots", dir, "-json"}, &out, &errb); code != 0 {
		t.Fatalf("json exit %d", code)
	}
	var res correlate.Result
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || len(res.Links) < 10 {
		t.Errorf("json: %v, %d links", err, len(res.Links))
	}
}

func TestCatalogInfo(t *testing.T) {
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"catalog", "info", "-config", "../../testdata/config/sample.yaml"}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "built-in:") || !strings.Contains(out.String(), "UniFi model codes:") {
		t.Errorf("output:\n%s", out.String())
	}
	if code := run(context.Background(), []string{"catalog"}, &out, &errb); code != 2 {
		t.Errorf("no subcommand: exit %d", code)
	}
	if code := run(context.Background(), []string{"catalog", "nope", "-config", "../../testdata/config/sample.yaml"}, &out, &errb); code != 2 {
		t.Errorf("unknown subcommand: exit %d", code)
	}
}

func TestCheckConfig(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("server: { listen: \"127.0.0.1:9000\" }\nstorage: { path: /var/lib/rackward/rackward.db }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RACKWARD_SERVER_ADMIN_PASSWORD_HASH", "")
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"check-config", "-config", cfg}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	for _, want := range []string{"auth password\n", "password missing\n", "listen 127.0.0.1:9000\n", "sources 0\n", "checks on\n"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("check-config output lacks %q:\n%s", want, out.String())
		}
	}
	// -ready: password login without a hash is served: the first visit creates
	// the admin account (decision 0027).
	if code := run(context.Background(), []string{"check-config", "-ready", "-config", cfg}, &out, &errb); code != 0 {
		t.Errorf("-ready without a hash: exit %d: %s", code, errb.String())
	}
	if err := os.WriteFile(cfg, []byte("server: { auth: magic }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := run(context.Background(), []string{"check-config", "-config", cfg}, &out, &errb); code != 1 {
		t.Errorf("invalid config: exit %d", code)
	}
}

// M30: with services.checks: false, check-config says so and `rackward
// checks` refuses to probe anything.
func TestChecksOffCLI(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	body := "storage: { path: " + filepath.Join(dir, "r.db") + " }\nservices: { checks: false }\n"
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"check-config", "-config", cfg}, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	for _, want := range []string{"checks off\n", "warning services.checks: false: no service checks, no discovery probes"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("check-config output lacks %q:\n%s", want, out.String())
		}
	}
	out.Reset()
	errb.Reset()
	if code := run(context.Background(), []string{"checks", "-config", cfg}, &out, &errb); code != 1 ||
		!strings.Contains(errb.String(), "service checks are off in the config") {
		t.Errorf("rackward checks with checks off: exit %d, %s", code, errb.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "r.db")); err == nil {
		t.Error("rackward checks opened the database with checks off")
	}
}

func TestServeFlags(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"serve", "-data", t.TempDir(), "-config", "nope.yaml"}, &out, &errb); code != 2 {
		t.Errorf("-data without -demo: exit %d", code)
	}
	// The demo starts with no config at all, and stops cleanly. It is stopped once it
	// listens, not after a fixed time: under -race on a busy CI runner the migrations
	// alone can take longer than a couple of seconds.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	logs := &untilWriter{want: "listening", then: cancel}
	code := run(ctx, []string{"--demo", "-listen", "127.0.0.1:0", "-data", t.TempDir()}, &out, logs)
	got := logs.String()
	if code != 0 {
		t.Errorf("demo: exit %d: %s", code, got)
	}
	if !strings.Contains(got, "demo mode") || !strings.Contains(got, "listening") {
		t.Errorf("demo didn't say it's the demo:\n%s", got)
	}
}

// untilWriter keeps what is written and calls then once it has seen want.
type untilWriter struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	want string
	then func()
	done bool
}

func (w *untilWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.buf.Write(p)
	if !w.done && strings.Contains(w.buf.String(), w.want) {
		w.done = true
		w.then()
	}
	return n, err
}

func (w *untilWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// TestCheckConfigInternetWidgets: check-config reports M34's switch from the
// database, without changing it, and what it would call.
func TestCheckConfigInternetWidgets(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "rackward.db")
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, []byte("server: { listen: \"127.0.0.1:9000\" }\nstorage: { path: "+db+" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run1 := func() string {
		var out, errb bytes.Buffer
		if code := run(context.Background(), []string{"check-config", "-config", cfg}, &out, &errb); code != 0 {
			t.Fatalf("exit %d: %s", code, errb.String())
		}
		return out.String()
	}
	if out := run1(); !strings.Contains(out, "internet_widgets off (no database yet)\n") ||
		!strings.Contains(out, "nextdns=api.nextdns.io") || !strings.Contains(out, "uptimerobot=api.uptimerobot.com") {
		t.Errorf("no database:\n%s", out)
	}
	st, err := store.Open(context.Background(), db, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetUISetting(context.Background(), widgets.SettingInternet, "1"); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if out := run1(); !strings.Contains(out, "internet_widgets on\n") {
		t.Errorf("switch on:\n%s", out)
	}
}
