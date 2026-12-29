package netbird

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func machines(t *testing.T, raw collector.Raw) (map[string]model.NetMachine, *collector.Snapshot) {
	t.Helper()
	snap, err := Parse("nb", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.PrivateNets) != 1 || len(snap.Devices) != 1 {
		t.Fatalf("%d networks, %d devices", len(snap.PrivateNets), len(snap.Devices))
	}
	ms := map[string]model.NetMachine{}
	for _, m := range snap.PrivateNets[0].Machines {
		ms[m.Name] = m
	}
	return ms, snap
}

func TestParse(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/netbird/synthetic-0.86")
	if err != nil {
		t.Fatal(err)
	}
	ms, snap := machines(t, raw)
	if len(ms) != 4 || len(snap.PrivateNets[0].Missing) != 0 || snap.Devices[0].MgmtIP != "10.0.0.31" {
		t.Errorf("%+v", snap)
	}
	r := ms["router-01"]
	if !slices.Equal(r.Routes, []string{"10.77.0.0/24", "10.78.0.0/24", "nas.example.com"}) || !r.ExitNode || !r.Online || r.KeyExpires != nil || len(r.MACs) != 1 {
		t.Errorf("router-01 = %+v", r)
	}
	d := ms["desk"]
	if want := time.Date(2027, 2, 7, 6, 32, 40, 0, time.UTC); d.Owner != "sam" || d.KeyExpires == nil || !d.KeyExpires.Equal(want) || d.KeyShort {
		t.Errorf("desk = %+v", d)
	}
	var keys []string
	for _, h := range snap.Health {
		keys = append(keys, h.Name)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{model.VPNKeyOwn, "desk"}) {
		t.Errorf("keys = %v", keys)
	}
}

const peers = `[{"id":"a","name":"a","ip":"10.64.0.1","user_id":"u","login_expiration_enabled":true,"last_login":"2026-12-28T00:00:00Z"},
	{"id":"b","name":"b","ip":"10.64.0.2","user_id":"","login_expiration_enabled":true,"last_login":"2026-12-28T00:00:00Z"},
	{"id":"c","name":"c","ip":"10.64.0.3","user_id":"u","login_expiration_enabled":false,"last_login":"2026-12-28T00:00:00Z"}]`

func small(extra map[string]string) collector.Raw {
	raw := collector.Raw{FilePeers: []byte(peers), FileServer: []byte(`{"host":"api.example.com","read":"2026-12-29T00:00:00Z"}`)}
	for f, s := range extra {
		raw[f] = []byte(s)
	}
	return raw
}

// A day is NetBird's default: shown, but nothing to warn about.
func TestSignIns(t *testing.T) {
	ms, snap := machines(t, small(map[string]string{FileAccounts: `[{"settings":{"peer_login_expiration":86400,"peer_login_expiration_enabled":true}}]`,
		FileTokens: `[{"expiration_date":"2027-01-05T00:00:00Z"},{"expiration_date":"2027-02-05T00:00:00Z"}]`}))
	if a := ms["a"]; a.KeyExpires == nil || !a.KeyShort {
		t.Errorf("a = %+v", a)
	}
	if ms["b"].KeyExpires != nil || ms["c"].KeyExpires != nil {
		t.Error("a setup key, or a machine with the limit switched off, has no end")
	}
	if len(snap.Health) != 0 || len(snap.HealthRead) != 1 {
		t.Errorf("health = %+v", snap.Health)
	}
	ms, snap = machines(t, small(nil)) // the account isn't readable
	if ms["a"].KeyExpires != nil || len(snap.HealthRead) != 0 {
		t.Errorf("a = %+v, read = %v", ms["a"], snap.HealthRead)
	}
}

func TestOpen(t *testing.T) {
	ms, _ := machines(t, small(map[string]string{
		FileGroups: `[{"id":"g","peers":[{"id":"a"},{"id":"b"}]}]`,
		FileRoutes: `[{"enabled":false,"peer":"c","network":"10.1.0.0/16"},{"enabled":true,"peer":"c","network":"invalid Prefix","domains":["x.example.com"]},{"enabled":true,"peer":"gone","network":"10.2.0.0/16"}]`,
		FileNetworks: `[{"id":"n","routers":[{"enabled":true,"peer":"","peer_groups":["g"]},{"enabled":false,"peer":"c"}],
			"resources":[{"address":"10.3.0.5/32","enabled":true},{"address":"10.4.0.0/16","enabled":false}]}]`,
		FileExitNodes: `[{"enabled":true,"peers":[{"peer_id":"b","enabled":true},{"peer_id":"a","enabled":false}]},{"enabled":false,"peers":[{"peer_id":"c","enabled":true}]}]`,
	}))
	for n, want := range map[string][]string{"a": {"10.3.0.5/32"}, "b": {"10.3.0.5/32"}, "c": {"x.example.com"}} {
		if !slices.Equal(ms[n].Routes, want) {
			t.Errorf("%s opens %v, want %v", n, ms[n].Routes, want)
		}
	}
	if ms["a"].ExitNode || !ms["b"].ExitNode || ms["c"].ExitNode {
		t.Error("only b is an exit node")
	}
}

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Token good" {
			http.Error(w, `{"message":"token invalid","code":401}`, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/peers":
			_, _ = fmt.Fprint(w, `[{"id":"a","name":"a","connection_ip":"203.0.113.7","city_name":"Somewhere"}]`)
		case "/api/users":
			_, _ = fmt.Fprint(w, `[{"id":"me","name":"rackward","email":"someone@example.com","is_current":true}]`)
		case "/api/users/me/tokens", "/api/groups", "/api/routes":
			_, _ = fmt.Fprint(w, `[]`)
		case "/api/networks": // only the IDs of what is in it
			_, _ = fmt.Fprint(w, `[{"id":"n","routers":["r"],"resources":["x"]}]`)
		case "/api/networks/n/routers":
			_, _ = fmt.Fprint(w, `[{"enabled":true,"peer":"a"}]`)
		case "/api/networks/n/resources":
			_, _ = fmt.Fprint(w, `[{"address":"10.3.0.0/24","enabled":true}]`)
		default:
			http.Error(w, `{"message":"permission denied","code":403}`, http.StatusForbidden)
		}
	}))
	defer srv.Close()
	fetch := func(token string) (collector.Raw, error) {
		c, err := New(config.NetBird{Common: config.Common{Name: "nb", URL: srv.URL + "/"}, Token: token}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c.Fetch(context.Background())
	}
	raw, err := fetch("good")
	if err != nil {
		t.Fatal(err)
	}
	for f, b := range raw {
		for _, s := range []string{"203.0.113.7", "Somewhere", "someone@"} {
			if strings.Contains(string(b), s) {
				t.Errorf("%s keeps %s", f, s)
			}
		}
	}
	ms, snap := machines(t, raw)
	if !slices.Equal(ms["a"].Routes, []string{"10.3.0.0/24"}) {
		t.Errorf("a = %+v", ms["a"])
	}
	if miss := snap.PrivateNets[0].Missing; len(miss) != 1 || !strings.HasPrefix(miss[0], "when sign-ins end: ") {
		t.Errorf("missing = %v", miss)
	}
	if _, err := fetch("bad"); err == nil || !strings.Contains(err.Error(), "refused the token") {
		t.Errorf("a wrong token: %v", err)
	}
}
