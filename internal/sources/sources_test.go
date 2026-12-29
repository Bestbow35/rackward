package sources

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/all"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

func newCat(t *testing.T, cfg *config.Config) (*Catalog, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(context.Background(), filepath.Join(dir, "p.db"), quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	box, err := secret.Load(filepath.Join(dir, "secret.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	return &Catalog{Config: cfg, Store: st, Box: box, Timeout: 3 * time.Second, Log: quiet}, st
}

func s(v string) *string { return &v }

func TestSourcesStoredSealed(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{}
	cfg.Collectors.SwOS = []config.SwOS{{Common: config.Common{Name: "sw-core-01", Enabled: true, URL: "http://10.0.0.2"},
		Username: "admin", Password: "cfgpass"}}
	c, st := newCat(t, cfg)
	changed := 0
	c.Changed = func() { changed++ }
	const secretValue = "0123456789abcdef-token-secret"
	err := c.Add(ctx, Input{Name: "pve-01", Kind: "proxmox", Fields: map[string]any{"url": "https://10.0.0.10:8006/",
		"token_id": "rackward@pve!rackward", "insecure": true}, Secrets: map[string]*string{"token_secret": s(secretValue)}})
	if err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := st.DB().QueryRowContext(ctx, `SELECT secrets FROM source WHERE name = 'pve-01'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, secretValue) || !strings.Contains(raw, "v1:") {
		t.Fatalf("stored secrets = %s", raw)
	}
	list, err := c.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %v %v", list, err)
	}
	cfgSrc, ui := list[0], list[1]
	if cfgSrc.From != FromConfig || cfgSrc.Name != "sw-core-01" || !cfgSrc.SecretsSet["password"] || cfgSrc.Fields["password"] != nil {
		t.Fatalf("config source = %+v", cfgSrc)
	}
	if ui.From != FromUI || !ui.SecretsSet["token_secret"] || ui.Fields["url"] != "https://10.0.0.10:8006" || ui.Fields["token_secret"] != nil {
		t.Fatalf("ui source = %+v", ui)
	}
	cs, err := c.Collectors(ctx)
	if err != nil || len(cs) != 2 {
		t.Fatalf("collectors %v %v", cs, err)
	}
	again, _ := c.Collectors(ctx)
	if again[0] != cs[0] || again[1] != cs[1] {
		t.Fatal("collectors not reused while unchanged")
	}
	// Edit without secrets keeps them, but not for another server (decision
	// 0131); a new value replaces; "" clears.
	moved := map[string]any{"url": "https://10.0.0.11:8006", "token_id": "rackward@pve!rackward"}
	var inv *ErrInvalid
	if err := c.Update(ctx, "pve-01", Input{Fields: moved}); !errors.As(err, &inv) || inv.Problems[0].Field != "token_secret" {
		t.Fatalf("stored secret kept for a new address: %v", err)
	}
	if r := c.Test(ctx, Input{Name: "pve-01", Kind: "proxmox", Fields: moved}); r.OK || len(r.Problems) != 1 {
		t.Fatalf("stored secret tested against a new address: %+v", r)
	}
	if err := c.Update(ctx, "pve-01", Input{Fields: map[string]any{"url": "https://bob:hunter2@10.0.0.10:8006", "token_id": "a@pve!x"}}); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("a login in the address: %v", err)
	}
	if err := c.Update(ctx, "pve-01", Input{Fields: map[string]any{"url": "https://10.0.0.10:8006/", "token_id": "rackward@pve!rackward"}}); err != nil {
		t.Fatal(err)
	}
	x, _ := c.stored(ctx, "pve-01")
	if x.Secrets["token_secret"] == "" || x.Fields["insecure"] != nil {
		t.Fatalf("after edit: %+v", x)
	}
	if err := c.Update(ctx, "pve-01", Input{Fields: x.Fields, Secrets: map[string]*string{"token_secret": s("")}}); err == nil {
		t.Fatal("clearing a required secret accepted")
	}
	if err := c.Update(ctx, "pve-01", Input{Enabled: new(bool)}); err != nil {
		t.Fatal(err)
	}
	if cs, _ := c.Collectors(ctx); len(cs) != 1 {
		t.Fatalf("turned-off source still collected: %d", len(cs))
	}
	if err := c.Update(ctx, "sw-core-01", Input{}); !errors.Is(err, ErrFromConfig) {
		t.Fatalf("edit a config source: %v", err)
	}
	if err := c.Add(ctx, Input{Name: "SW-CORE-01", Kind: "swos", Fields: map[string]any{"url": "http://10.0.0.3"}}); !errors.Is(err, ErrFromConfig) {
		t.Fatalf("shadow a config source: %v", err)
	}
	if err := c.Remove(ctx, "pve-01"); err != nil {
		t.Fatal(err)
	}
	if changed != 4 { // add, edit, turn off, remove (the refused edit changes nothing)
		t.Errorf("Changed %d times, want 4", changed)
	}
}

func TestSourceValidation(t *testing.T) {
	c, _ := newCat(t, nil)
	ctx := context.Background()
	var inv *ErrInvalid
	err := c.Add(ctx, Input{Name: "gw", Kind: "unifi", Fields: map[string]any{"url": "https://10.0.0.1"}})
	if !errors.As(err, &inv) || !strings.Contains(inv.Error(), "username + password, or api_key") {
		t.Fatalf("unifi without credentials: %v", err)
	}
	err = c.Add(ctx, Input{Name: "gw", Kind: "unifi", Fields: map[string]any{"url": "https://10.0.0.1", "password": "x"}})
	if !errors.As(err, &inv) || inv.Problems[0].Field != "password" {
		t.Fatalf("a secret in fields: %v", err)
	}
	if err := c.Add(ctx, Input{Name: "x", Kind: "unknown_kind"}); !errors.Is(err, ErrKind) {
		t.Fatalf("kind without a collector: %v", err)
	}
	if err := c.Add(ctx, Input{Name: "k3s", Kind: "kubernetes", Fields: map[string]any{"url": "in-cluster"}}); err != nil {
		t.Fatalf("kubernetes in-cluster: %v", err)
	}
	if err := c.Add(ctx, Input{Name: "a/b", Kind: "swos"}); !errors.As(err, &inv) {
		t.Fatalf("bad name: %v", err)
	}
	// SNMP (M8): the community is a secret; v1/v2c need one, v3 needs a user.
	err = c.Add(ctx, Input{Name: "sw", Kind: "snmp", Fields: map[string]any{"target": "10.0.0.3", "version": "v2c"}})
	if !errors.As(err, &inv) || inv.Problems[0].Field != "community" {
		t.Fatalf("snmp v2c without a community: %v", err)
	}
	if err := c.Add(ctx, Input{Name: "sw", Kind: "snmp", Fields: map[string]any{"target": "10.0.0.3", "version": "v2c"},
		Secrets: map[string]*string{"community": s("public")}}); err != nil {
		t.Fatalf("snmp v2c: %v", err)
	}
	err = c.Add(ctx, Input{Name: "sw3", Kind: "snmp", Fields: map[string]any{"target": "10.0.0.4", "version": "v3",
		"auth_protocol": "SHA256"}, Secrets: map[string]*string{"auth_password": s("12345678")}})
	if !errors.As(err, &inv) || inv.Problems[0].Field != "username" {
		t.Fatalf("snmp v3 without a user: %v", err)
	}
}

// A UI value is used as typed: "${RACKWARD_…}" must not pull another secret
// from the environment (and then go wherever the source points).
func TestNoEnvExpansion(t *testing.T) {
	t.Setenv("RACKWARD_SOME_SECRET", "leaked")
	c, _ := newCat(t, nil)
	ctx := context.Background()
	if err := c.Add(ctx, Input{Name: "sw", Kind: "swos", Fields: map[string]any{"url": "http://10.0.0.2"},
		Secrets: map[string]*string{"password": s("${RACKWARD_SOME_SECRET}")}}); err != nil {
		t.Fatal(err)
	}
	x, _ := c.stored(ctx, "sw")
	m, err := c.entry(x)
	if err != nil || m["password"] != "${RACKWARD_SOME_SECRET}" {
		t.Fatalf("entry = %v (%v)", m, err)
	}
}

func TestSourceTest(t *testing.T) {
	c, _ := newCat(t, nil)
	r := c.Test(context.Background(), Input{Name: "pve", Kind: "proxmox", Fields: map[string]any{"url": "https://127.0.0.1:1",
		"token_id": "rackward@pve!rackward"}, Secrets: map[string]*string{"token_secret": s("x")}})
	if r.OK || r.Error == "" || strings.Contains(r.Error, "token_secret") {
		t.Fatalf("unreachable: %+v", r)
	}
	r = c.Test(context.Background(), Input{Name: "pve", Kind: "proxmox", Fields: map[string]any{"url": "ftp://x"}})
	if r.OK || len(r.Problems) == 0 {
		t.Fatalf("invalid: %+v", r)
	}
}

// A source that reads one device can be called what the device is called.
func TestSuggestName(t *testing.T) {
	c, _ := newCat(t, nil)
	ctx := context.Background()
	if err := c.Add(ctx, Input{Name: "sw-taken", Kind: "swos", Fields: map[string]any{"url": "http://10.0.0.2"}}); err != nil {
		t.Fatal(err)
	}
	sw := func(n string) model.Device { return model.Device{Kind: model.KindSwitch, Name: n} }
	for _, x := range []struct {
		want string
		devs []model.Device
	}{
		{"sw-desk-01", []model.Device{sw("sw-desk-01"), {Kind: model.KindClient, Name: "pc"}, {Kind: model.KindSwitch, Name: "seen", Observed: true}}},
		{"Ann-s caf", []model.Device{sw("_Ann's café!")}},
		{strings.Repeat("a", 63), []model.Device{sw(strings.Repeat("a", 80))}},
		{"", []model.Device{sw("a"), sw("b")}},
		{"", []model.Device{sw("SW-Taken")}},
		{"", []model.Device{sw("é")}},
		{"", nil},
	} {
		if got := c.suggestName(ctx, &collector.Snapshot{Devices: x.devs}); got != x.want {
			t.Errorf("%v: %q, want %q", x.devs, got, x.want)
		}
	}
}

func TestKinds(t *testing.T) {
	ks := Kinds()
	got := map[string]bool{}
	for _, k := range ks {
		got[k.Kind] = true
		for _, f := range k.Fields {
			if f.Secret && f.Type != "password" {
				t.Errorf("%s.%s: secret field shown as %s", k.Kind, f.Name, f.Type)
			}
		}
	}
	for _, k := range []string{"unifi", "proxmox", "mikrotik", "swos"} {
		if !got[k] {
			t.Errorf("kind %s not offered", k)
		}
	}
}
