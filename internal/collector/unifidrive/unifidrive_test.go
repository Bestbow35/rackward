package unifidrive

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw("../../../testdata/unifi_drive/synthetic-unas")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParse(t *testing.T) {
	snap, err := Parse("nas-03", load(t))
	if err != nil {
		t.Fatal(err)
	}
	d := snap.Devices[0]
	if d.Kind != model.KindNAS || d.Name != "nas-03" || d.ModelCode != "UNASPRO4" || d.OSVersion != "6.0.18" || d.ChassisID != "02:00:00:00:23:01" {
		t.Errorf("device %+v", d)
	}
	if len(snap.Interfaces) != 2 || len(snap.Addresses) != 1 || snap.Addresses[0].IP != "10.0.0.23" {
		t.Errorf("interfaces %+v, addresses %+v", snap.Interfaces, snap.Addresses)
	}
	for _, i := range snap.Interfaces {
		if i.Name == "enp0s0" && (!i.OperUp || i.SpeedMbps != 1000 || i.Label != "LAN 1") {
			t.Errorf("enp0s0 %+v", i)
		}
	}
	up := map[string]model.UpdateInfo{}
	for _, u := range snap.Updates {
		up[u.Product] = u
	}
	if up["UniFi OS"].Latest != "6.0.21" || up["UniFi Drive"].Current != "4.4.31" || up["UniFi Drive"].Latest != "" {
		t.Errorf("updates %+v", up)
	}

	h := map[string]model.Health{}
	for _, x := range snap.Health {
		h[x.Key()] = x
	}
	if len(h) != 5 {
		t.Errorf("%d health items, want 2 pools, 2 disks, 1 cache (no empty bay)", len(h))
	}
	if p := h["pool/pool1"]; p.Status != model.HealthOK || p.UsedPct == nil || *p.UsedPct != 56.25 || p.LastScrub == nil || p.LastScrub.Year() != 2026 {
		t.Errorf("pool1 %+v", p)
	}
	if p := h["pool/pool2"]; p.Status != model.HealthDegraded || p.Detail["progress"] != "42%" || len(p.Reasons) != 2 {
		t.Errorf("pool2 %+v", p)
	}
	if x := h["disk/bay2"]; x.Status != model.HealthWarning || len(x.Reasons) != 2 || x.Reasons[0] != "bad sectors growing" {
		t.Errorf("bay2 %+v", x)
	}
	if x := h["disk/cache1"]; x.LifeLeftPct == nil || *x.LifeLeftPct != 97 {
		t.Errorf("cache1 %+v", x)
	}

	a := map[string]model.StorageArea{}
	for _, x := range snap.Storage {
		a[x.Name] = x
	}
	if x := a["Movies"]; x.Used != 5e12 || x.Available != 7e12 || x.In != "pool1" || x.Path != "/var/nfs/shared/Movies" {
		t.Errorf("Movies %+v", x)
	}
	if x := a["TV Shows"]; x.Available != 5e11 {
		t.Errorf("TV Shows %+v: the quota is the limit", x)
	}
}

func TestDrivesUnreadable(t *testing.T) {
	raw := load(t)
	delete(raw, FileDrives)
	if snap, err := Parse("nas", raw); err != nil || len(snap.Storage) != 2 {
		t.Errorf("refused: pools only, got %+v, %v", snap.Storage, err)
	}
	raw[FileDrivesFailed] = []byte("timeout\n")
	if snap, err := Parse("nas", raw); err != nil || len(snap.Storage) != 0 || len(snap.Health) == 0 {
		t.Errorf("failed for now: no storage, health kept, got %+v, %v", snap.Storage, err)
	}
}

func TestFetch(t *testing.T) {
	raw := load(t)
	answers := map[string]string{
		driveAPI + "/systems/device-info": string(raw[FileInfo]),
		driveAPI + "/storage":             string(raw[FileStorage]),
		"/api/system":                     `{"mac":"020000002301","owner":{"email":"someone@example.com"},"location":{"lat":1}}`,
		driveAPI + "/drives":              `{"drives":[{"type":"personal","name":"someone"},{"type":"shared","name":"Movies","usage":1}]}`,
	}
	out := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == loginPath {
			http.SetCookie(w, &http.Cookie{Name: "TOKEN", Value: "x", Path: "/"})
			w.Header().Set("X-Csrf-Token", "c")
			return
		}
		if _, err := r.Cookie("TOKEN"); err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == logoutPath {
			out = r.Header.Get("X-Csrf-Token") == "c"
			return
		}
		if a, ok := answers[r.URL.Path]; ok && r.Method == http.MethodGet {
			_, _ = w.Write([]byte(a))
			return
		}
		t.Errorf("asked for %s %s", r.Method, r.URL.Path)
	}))
	defer srv.Close()
	c, err := New(config.UniFiDrive{Common: config.Common{Name: "nas", URL: srv.URL}, Username: "u", Password: "p"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !out {
		t.Error("not logged out")
	}
	for f, b := range got {
		if strings.Contains(string(b), "someone") || strings.Contains(string(b), `"lat"`) || strings.Contains(string(b), "location") {
			t.Errorf("%s holds personal data: %s", f, b)
		}
	}
	answers[driveAPI+"/systems/device-info"] = "<!doctype html>"
	if _, err := c.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "web page") {
		t.Errorf("web page: %v", err)
	}
}
