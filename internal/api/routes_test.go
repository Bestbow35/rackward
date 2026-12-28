package api

import (
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func dev(id, name string, kind model.DeviceKind, parent string, guest model.GuestKind) diff.Device {
	return diff.Device{Device: model.Device{ID: id, Name: name, Kind: kind, ParentID: parent, GuestKind: guest,
		Status: model.StatusUp}, Present: true}
}

func TestBuildRoutesChain(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	na := now.Add(2 * 24 * time.Hour)
	nb := now.Add(-88 * 24 * time.Hour)
	st := &diff.State{
		Devices: []diff.Device{
			dev("sw", "sw-core-01", model.KindSwitch, "", ""),
			dev("pve", "pve-01", model.KindServer, "", ""),
			dev("graf", "grafana", model.KindServer, "pve", model.GuestLXC),
			dev("caddy", "caddy", model.KindServer, "pve", model.GuestLXC),
			dev("nas", "nas-01", model.KindNAS, "", ""),
		},
		Interfaces: []model.Interface{
			{DeviceID: "sw", Name: "sfp-sfpplus3", Label: "SFP+3", Kind: model.IfEthernet},
			{DeviceID: "sw", Name: "sfp-sfpplus4", Label: "SFP+4", Kind: model.IfEthernet},
		},
		Addresses: []model.Address{
			{DeviceID: "graf", IP: "10.0.2.15"}, {DeviceID: "caddy", IP: "10.0.2.30"}, {DeviceID: "nas", IP: "10.0.0.20"},
		},
		Links: []diff.Link{
			{ID: "l1", Link: model.Link{A: model.Endpoint{DeviceID: "pve", Interface: "eno1", Bond: "bond0"}, B: model.Endpoint{DeviceID: "sw", Interface: "sfp-sfpplus3"}}},
			{ID: "l2", Link: model.Link{A: model.Endpoint{DeviceID: "sw", Interface: "sfp-sfpplus4"}, B: model.Endpoint{DeviceID: "pve", Interface: "eno2", Bond: "bond0"}}},
		},
		Health: []diff.HealthItem{{Health: model.Health{DeviceID: "caddy", Kind: model.HealthCert, Name: "grafana.lab.example.com",
			Status: model.HealthDegraded, Reasons: []string{"certificate expires in 2 days"}, NotBefore: &nb, NotAfter: &na,
			Detail: map[string]any{"issuer": "Test CA", "trusted": false}}, ReadAt: now}},
		Routes: []model.Route{
			{Proxy: "caddy", Host: "grafana.lab.example.com", Backend: "http://10.0.2.15:3000", TLS: true, Enabled: true, Source: "caddy-01", DeviceID: "caddy"},
			{Proxy: "cloudflare", Name: "home", Host: "files.example.com", Backend: "https://nas-01:443", TLS: true, Enabled: true, Source: "cf"},
			{Proxy: "caddy", Host: "x.lab.example.com", Backend: "http://10.9.9.9:80", Enabled: true, Source: "caddy-01", DeviceID: "caddy"},
		},
	}
	svcs := []store.Service{{ID: 7, DeviceID: "graf", Name: "HTTP :3000", Port: 3000, Check: store.Check{Status: "up", Target: "http://10.0.2.15:3000/"}}}
	rs := buildRoutes(st, svcs, now)
	if len(rs) != 3 {
		t.Fatalf("%+v", rs)
	}
	by := map[string]RouteDTO{}
	for _, r := range rs {
		by[r.Host] = r
	}
	g := by["grafana.lab.example.com"]
	kinds := ""
	for _, s := range g.Chain {
		kinds += s.Kind + ">"
	}
	if kinds != "domain>proxy>service>guest>host>port>" {
		t.Fatalf("chain %s: %+v", kinds, g.Chain)
	}
	if g.Chain[1].Label != "Caddy on caddy" || g.ServiceID != 7 || g.DeviceID != "graf" || g.URL != "https://grafana.lab.example.com" {
		t.Errorf("%+v", g)
	}
	if p := g.Chain[5]; p.Label != "sw-core-01 ports sfp-sfpplus3 (SFP+3), sfp-sfpplus4 (SFP+4)" || p.DeviceID != "sw" {
		t.Errorf("bond ports in one step: %+v", p)
	}
	if g.Cert == nil || g.Cert.Status != "degraded" || g.Cert.DaysLeft == nil || *g.Cert.DaysLeft != 2 || g.Cert.Issuer != "Test CA" {
		t.Errorf("cert %+v", g.Cert)
	}
	f := by["files.example.com"]
	if f.Chain[1].Kind != "tunnel" || f.DeviceID != "nas" || f.Chain[len(f.Chain)-1].Kind != "device" {
		t.Errorf("tunnel to a device by name: %+v", f.Chain)
	}
	if x := by["x.lab.example.com"]; x.Resolved || x.Chain[len(x.Chain)-1].Kind != "backend" {
		t.Errorf("unknown backend: %+v", x)
	}
}

// A domain whose backend is a NAS port an app answers on goes through the app.
func TestReachThroughAnAppOnItsHost(t *testing.T) {
	st := &diff.State{
		Devices: []diff.Device{
			{Device: model.Device{ID: "nas", Name: "nas-01", Kind: model.KindNAS, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "app", Name: "jellyfin", Kind: model.KindOther, ParentID: "nas", GuestKind: model.GuestApp,
				Status: model.StatusUp}, Present: true},
		},
		Addresses: []model.Address{{DeviceID: "nas", IP: "10.0.0.21"}},
	}
	svcs := []store.Service{{ID: 1, DeviceID: "app", Name: "HTTP :30013", Port: 30013,
		Check: store.Check{Target: "http://10.0.0.21:30013/"}}}
	steps, dev, _ := newChainer(st, svcs).reach("10.0.0.21", "30013", "http", "", "")
	var got []string
	for _, s := range steps {
		got = append(got, s.Kind+" "+s.Label)
	}
	want := []string{"service HTTP :30013", "guest jellyfin", "host nas-01"}
	if dev != "app" || !slices.Equal(got, want) {
		t.Errorf("device %q, chain %q, want %q", dev, got, want)
	}
}

// A proxy on the Docker host sends names to "localhost:3000": the chain goes to the container that publishes the port, not to one
// with an address of its own.
func TestRouteToLocalhostContainer(t *testing.T) {
	st := &diff.State{
		Devices: []diff.Device{
			dev("vm", "docker-01", model.KindServer, "", ""),
			dev("app", "app", model.KindServer, "vm", model.GuestContainer),
			dev("own", "own", model.KindServer, "vm", model.GuestContainer),
		},
		Addresses: []model.Address{{DeviceID: "vm", IP: "10.0.0.30"}, {DeviceID: "own", IP: "10.0.0.31"}},
		Routes: []model.Route{
			{Proxy: "caddy", Host: "app.example.com", Backend: "http://localhost:3000", Enabled: true, Source: "c", DeviceID: "vm"},
			{Proxy: "caddy", Host: "own.example.com", Backend: "http://localhost:3001", Enabled: true, Source: "c", DeviceID: "vm"},
		},
	}
	svcs := []store.Service{
		{ID: 1, DeviceID: "app", Name: "HTTP :3000", Port: 3000, Check: store.Check{Target: "http://10.0.0.30:3000/"}},
		{ID: 2, DeviceID: "own", Name: "HTTP :3001", Port: 3001, Check: store.Check{Target: "http://10.0.0.31:3001/"}},
	}
	for _, r := range buildRoutes(st, svcs, time.Now()) {
		if want := map[string]string{"app.example.com": "app", "own.example.com": "vm"}[r.Host]; r.DeviceID != want {
			t.Errorf("%s ends at %s, want %s (%+v)", r.Host, r.DeviceID, want, r.Chain)
		}
	}
}

// TestBuildRoutesProxiedName: with nothing checked behind a name, its own check stands for it, with the container it leads to
// or with the proxy (decision 0169).
func TestBuildRoutesProxiedName(t *testing.T) {
	st := &diff.State{
		Devices: []diff.Device{dev("host", "docker-01", model.KindServer, "", ""), dev("wiki", "wiki", model.KindServer, "host", model.GuestContainer)},
		Routes: []model.Route{{Proxy: "caddy", Source: "c", DeviceID: "host", Host: "wiki.example.com", Backend: "https://wiki:443", TLS: true, Enabled: true},
			{Proxy: "caddy", Source: "c", DeviceID: "host", Host: "lost.example.com", Backend: "http://elsewhere:80", TLS: true, Enabled: true}},
	}
	name := func(id int64, dev, host string) store.Service {
		return store.Service{ID: id, DeviceID: dev, Name: host, Port: 443, Source: store.ServiceName, Check: store.Check{Status: "up", Target: "https://" + host + "/"}}
	}
	// A second name of the wiki on the same port must not be taken for the port itself.
	rs := buildRoutes(st, []store.Service{name(1, "wiki", "docs.example.com"), name(2, "wiki", "wiki.example.com"), name(3, "host", "lost.example.com")}, time.Now())
	if r := rs[1]; r.ServiceID != 2 || r.DeviceID != "wiki" || r.Chain[0].ServiceID != 2 || r.Chain[0].Status != "up" {
		t.Errorf("wiki %+v", r)
	}
	if r := rs[0]; r.ServiceID != 3 || r.Resolved || r.Chain[0].Status != "up" {
		t.Errorf("lost %+v", r)
	}
}
