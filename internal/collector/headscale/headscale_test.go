package headscale

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestParse(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/headscale/synthetic-0.29")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := Parse("hs", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Devices) != 1 || snap.Devices[0].MgmtIP != "10.0.0.30" || !snap.Devices[0].Observed {
		t.Errorf("only the server is a device: %+v", snap.Devices)
	}
	if len(snap.PrivateNets) != 1 || snap.PrivateNets[0].Version != "0.29.9" || len(snap.PrivateNets[0].Missing) != 0 {
		t.Fatalf("networks = %+v", snap.PrivateNets)
	}
	ms := map[string]model.NetMachine{}
	for _, m := range snap.PrivateNets[0].Machines {
		ms[m.Name] = m
	}
	r := ms["router-01"]
	if !slices.Equal(r.Routes, []string{"10.77.0.0/24"}) || !slices.Equal(r.Waiting, []string{"10.78.0.0/24"}) || !r.ExitNode || r.ExitWaiting {
		t.Errorf("router-01 = %+v", r)
	}
	if r.KeyExpires != nil || !r.Online || r.Owner != "lab" || !slices.Contains(r.Addresses, "10.64.0.1") {
		t.Errorf("router-01 = %+v", r)
	}
	if m := ms["laptop"]; m.Online || m.KeyExpires == nil || m.LastSeen == nil {
		t.Errorf("laptop = %+v", m)
	}
	if !ms["phone"].Ephemeral {
		t.Error("phone is ephemeral")
	}
	var keys []string
	for _, h := range snap.Health {
		if h.Kind != model.HealthVPNKey || h.NotAfter == nil {
			t.Errorf("health = %+v", h)
		}
		keys = append(keys, h.Name)
	}
	slices.Sort(keys)
	if want := []string{model.VPNKeyOwn, "laptop", "web-01"}; !slices.Equal(keys, want) {
		t.Errorf("keys = %v, want %v", keys, want)
	}
}

func TestParseOlder(t *testing.T) {
	raw := collector.Raw{FileServer: []byte(`{"host":"hs.example.com","read":"2026-12-29T00:00:00Z"}`),
		FileNodes: []byte(`{"nodes":[{"id":"1","name":"a","ipAddresses":["10.64.0.1"],"expiry":"0001-01-01T00:00:00Z"},
			{"id":"2","name":"b","ipAddresses":[],"expiry":"2026-11-01T00:00:00Z"}]}`)}
	snap, err := Parse("hs", raw)
	if err != nil {
		t.Fatal(err)
	}
	p := snap.PrivateNets[0]
	if len(p.Missing) != 1 || p.Machines[0].Name != "a" || p.Machines[0].KeyExpires != nil {
		t.Errorf("%+v", p)
	}
	if len(snap.Health) != 0 {
		t.Errorf("a key that ended long ago is told: %+v", snap.Health)
	}
	if snap.Devices[0].Hostname != "hs.example.com" || snap.Devices[0].MgmtIP != "" {
		t.Errorf("server = %+v", snap.Devices[0])
	}
}

func TestKeyIs(t *testing.T) {
	const key = "hskey-api-AbCdEfGhIjKl-secretsecret"
	for prefix, want := range map[string]bool{"hskey-api-AbCdEfGhIjKl-***": true, "AbCdEfGhIjKl": true, "hskey-api-ZbCdEfGhIjKl-***": false, "": false, "***": false} {
		if got := (Key{Prefix: prefix}).is(key); got != want {
			t.Errorf("%q: %v", prefix, got)
		}
	}
	if !(Key{Prefix: "abcdefg"}).is("abcdefg.secret") {
		t.Error("an older key")
	}
}

func TestFetch(t *testing.T) {
	const key = "hskey-api-AbCdEfGhIjKl-secretsecret"
	var writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes.Add(1)
		}
		if r.Header.Get("Authorization") != "Bearer "+key {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/node":
			_, _ = fmt.Fprint(w, `{"nodes":[{"id":"1","name":"a","machineKey":"mkey:x","preAuthKey":{"key":"hskey-auth-y","ephemeral":false},"approvedRoutes":[]}]}`)
		case "/api/v1/apikey":
			_, _ = fmt.Fprint(w, `{"apiKeys":[{"prefix":"hskey-api-AbCdEfGhIjKl-***","expiration":"2027-01-01T00:00:00Z"},{"prefix":"hskey-api-someoneelse-***"}]}`)
		default:
			http.NotFound(w, r) // no /version
		}
	}))
	defer srv.Close()
	fetch := func(url, k string) (collector.Raw, error) {
		c, err := New(config.Headscale{Common: config.Common{Name: "hs", URL: url}, APIKey: k}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c.Fetch(context.Background())
	}
	raw, err := fetch(srv.URL+"/", key)
	if err != nil {
		t.Fatal(err)
	}
	for f, b := range raw {
		for _, s := range []string{"mkey", "hskey-auth", "someoneelse", "secretsecret"} {
			if strings.Contains(string(b), s) {
				t.Errorf("%s keeps %s", f, s)
			}
		}
	}
	if _, ok := raw[FileVersion]; ok || writes.Load() != 0 {
		t.Errorf("version %v, writes %d", ok, writes.Load())
	}
	if _, err := fetch(srv.URL, "wrong"); err == nil || !strings.Contains(err.Error(), "refused the API key") {
		t.Errorf("a wrong key: %v", err)
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `<html>`) }))
	defer page.Close()
	if _, err := fetch(page.URL, key); err == nil || !strings.Contains(err.Error(), "doesn't answer as a Headscale server") {
		t.Errorf("a web page: %v", err)
	}
}
