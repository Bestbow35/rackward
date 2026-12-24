package truenas

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func withApps(t *testing.T) collector.Raw {
	t.Helper()
	raw := load(t)
	b, err := os.ReadFile("../../../testdata/truenas/synthetic-apps/app.query.json")
	if err != nil {
		t.Fatal(err)
	}
	raw[FileApps] = b
	return raw
}

func TestParseApps(t *testing.T) {
	snap, err := Parse("nas", withApps(t))
	if err != nil {
		t.Fatal(err)
	}
	guests := map[string]model.Device{}
	for _, g := range snap.Guests {
		if g.ParentKey != devKey || g.GuestKind != model.GuestApp || g.GuestID != g.Name {
			t.Errorf("guest = %+v", g)
		}
		guests[g.Name] = g
	}
	if len(guests) != 7 {
		t.Fatalf("apps = %d", len(guests))
	}
	for name, want := range map[string]model.Status{"jellyfin": model.StatusUp, "plex": model.StatusUp, "paperless": model.StatusDown,
		"syncthing": model.StatusDown, "nextcloud": model.StatusUnknown} {
		if got := guests[name].Status; got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
	if g := guests["jellyfin"]; g.OS != "Jellyfin" || g.OSVersion != "1.1.4" || g.Image != "" {
		t.Errorf("jellyfin = %+v", g)
	}
	ports := map[string][]string{}
	for _, s := range snap.Services {
		ports[s.DeviceKey] = append(ports[s.DeviceKey], fmt.Sprintf("%s%d", s.Protocol, s.Port))
	}
	for key, want := range map[string]string{
		"app:jellyfin":  "http30013", // once for both address families; no UDP, nothing on loopback
		"app:plex":      "http32400", // on the host's network: only its portal says so
		"app:notes":     "8443",      // its portal is another address: says nothing about the NAS
		"app:paperless": "http30070",
		"app:immich":    "30041",
		"app:syncthing": "",
	} {
		if got := strings.Join(ports[key], " "); got != want {
			t.Errorf("%s ports = %q, want %q", key, got, want)
		}
	}
	health := map[string]model.Health{}
	for _, h := range snap.Health {
		if h.Kind == model.HealthContainer {
			health[h.Name] = h
		}
	}
	if h := health["paperless"]; h.Status != model.HealthDegraded || !slices.Equal(h.Reasons, []string{"the app crashed"}) {
		t.Errorf("paperless = %+v", h)
	}
	if h := health["immich"]; h.Status != model.HealthDegraded || !slices.Equal(h.Reasons, []string{"one of its containers crashed"}) {
		t.Errorf("immich = %+v", h)
	}
	if h := health["jellyfin"]; h.Status != model.HealthOK {
		t.Errorf("jellyfin = %+v", h)
	}
	if _, ok := health["syncthing"]; ok || !slices.Contains(snap.HealthRead, "app:syncthing") {
		t.Error("a stopped app has no health item, but its health was read")
	}
	updates := map[string]model.UpdateInfo{}
	for _, u := range snap.Updates {
		updates[u.DeviceKey] = u
	}
	if u := updates["app:jellyfin"]; u.Product != "Jellyfin" || u.Current != "1.1.4" || u.Latest != "1.1.6" || u.Notes != "runs Jellyfin 2.4.1" {
		t.Errorf("jellyfin update = %+v", u)
	}
	if u := updates["app:notes"]; u.Latest != "1.0.0 (newer image)" || u.Notes != "" {
		t.Errorf("notes update = %+v", u)
	}
	if u := updates["app:plex"]; u.Latest != "" {
		t.Errorf("plex update = %+v", u)
	}
	if _, ok := updates[devKey]; !ok {
		t.Error("the NAS's own report is gone")
	}
}

// Without the NAS's own update status the apps report none: a report from
// this source would replace the NAS's last one.
func TestParseAppsWithoutUpdateStatus(t *testing.T) {
	raw := withApps(t)
	delete(raw, FileUpdate)
	snap, err := Parse("nas", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Guests) != 7 || len(snap.Updates) != 0 {
		t.Errorf("%d apps, updates %+v", len(snap.Guests), snap.Updates)
	}
}

func TestParseAppsNotUnderstood(t *testing.T) {
	raw := load(t)
	raw[FileApps] = []byte(`{"unexpected": true}`)
	snap, err := Parse("nas", raw)
	if err != nil || len(snap.Devices) != 1 || len(snap.Guests) != 0 || !strings.Contains(strings.Join(snap.Warnings, " "), "apps not read") {
		t.Errorf("%v: %v", err, snap)
	}
}

// What's recorded holds no app configuration, domain or path.
func TestAppsDecodingDropsSecrets(t *testing.T) {
	var apps Apps
	if _, err := decode(withApps(t), FileApps, &apps); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(apps)
	if err != nil {
		t.Fatal(err)
	}
	for _, never := range []string{"not-a-real-password", "example.com", "ghcr.io", "/web"} {
		if strings.Contains(string(b), never) {
			t.Errorf("kept %q", never)
		}
	}
}

func TestCollectApps(t *testing.T) {
	srv, methods := fakeNAS(t, withApps(t))
	defer srv.Close()
	c, err := New(config.TrueNAS{Common: config.Common{Name: "nas", URL: srv.URL, Insecure: true}, APIKey: "key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background()) // apps are read every cycle, not only with health
	if err != nil || len(snap.Guests) != 7 || !slices.Contains(*methods, "app.query") {
		t.Fatalf("%v: %d apps, sent %v", err, len(snap.Guests), *methods)
	}
	if b, _ := json.Marshal(appsQuery); string(b) != `[[],{"extra":{"retrieve_config":false}}]` {
		t.Errorf("app.query params = %s", b)
	}
}

// No apps: only sure when the app service answers with its networks (decision 0124).
func TestCollectNoApps(t *testing.T) {
	for networks, want := range map[string]bool{`[{"name":"bridge"},{"name":"host"},{"name":"none"}]`: true, `[]`: false, `null`: false} {
		raw := load(t)
		raw[FileApps], raw["networks"] = []byte(`[]`), []byte(networks)
		srv, _ := fakeNAS(t, raw)
		c, err := New(config.TrueNAS{Common: config.Common{Name: "nas", URL: srv.URL, Insecure: true}, APIKey: "key"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		snap, err := c.Collect(context.Background())
		srv.Close()
		if err != nil || len(snap.Guests) != 0 || snap.GuestsComplete != want {
			t.Errorf("networks %s: %v, complete %v, want %v", networks, err, snap != nil && snap.GuestsComplete, want)
		}
	}
	if snap, err := Parse("nas", withApps(t)); err != nil || snap.GuestsComplete {
		t.Errorf("with apps: %v", err)
	}
}
