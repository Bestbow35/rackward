package exposure

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestCollect(t *testing.T) {
	routers := []model.RouterInfo{{Source: "gw", DeviceID: "dev_gw", Forwards: []model.Forward{
		{Name: "https", Protocol: "tcp", ExtPort: "443", IntIP: "10.0.0.2", Enabled: true},
		{Name: "web", Protocol: "tcp", ExtPort: "80", IntIP: "10.0.0.2", Enabled: true},
		{Name: "old", Protocol: "udp", ExtPort: "27015", IntIP: "10.0.0.9", Enabled: false},
	}, UPnP: &model.UPnP{Enabled: true, Mappings: []model.UPnPMapping{{Protocol: "udp", ExtPort: "3074", IntIP: "10.0.0.40"}}},
		VPNServers: []model.VPNServer{{Kind: "wireguard", Name: "wg0", Protocol: "udp", Port: "51820", Enabled: true},
			{Kind: "ipsec", Name: "s2s", Port: "500,4500", Peer: "198.51.100.7", Enabled: true},
			{Kind: "openvpn", Name: "off", Enabled: false}}}}
	routes := []model.Route{
		{Proxy: "npm", Source: "npm", DeviceID: "dev_proxy", Host: "app.example.com", Backend: "http://10.0.0.7:3000", TLS: true, Enabled: true},
		{Proxy: "npm", Source: "npm", DeviceID: "dev_proxy", Host: "plain.example.com", Backend: "http://10.0.0.8:80", Enabled: true},
		{Proxy: "caddy", Source: "caddy", DeviceID: "dev_other", Host: "internal.example.com", Backend: "http://10.0.0.9", TLS: true, Enabled: true},
		{Proxy: "cloudflare", Source: "cf", Name: "home", Host: "photos.example.com", Backend: "http://localhost:2283", Enabled: true},
		{Proxy: "cloudflare", Source: "cf", Name: "home", Host: "off.example.com", Backend: "http://localhost:1", Enabled: false},
	}
	owner := func(ip string) string {
		if ip == "10.0.0.2" {
			return "dev_proxy"
		}
		return ""
	}
	items := Collect(routers, routes, owner, nil)
	byKind := map[string][]Item{}
	for _, x := range items {
		byKind[x.Kind] = append(byKind[x.Kind], x)
	}
	if len(byKind[KindForward]) != 2 || len(byKind[KindUPnP]) != 1 || len(byKind[KindVPN]) != 2 || len(byKind[KindTunnel]) != 1 {
		t.Errorf("items %+v", items)
	}
	// The HTTPS name rides the 443 forward, the plain one the 80 forward; Caddy's isn't forwarded.
	if d := byKind[KindDomain]; len(d) != 2 || d[0].Host != "app.example.com" || d[0].ExtPort != "443" ||
		d[1].Host != "plain.example.com" || d[1].ExtPort != "80" || !strings.Contains(d[0].Via, "TCP 443 → 10.0.0.2") {
		t.Errorf("domains %+v", d)
	}
	if f := byKind[KindForward][0]; f.Label != "TCP 443 → 10.0.0.2:443 (https)" || f.TargetPort != 443 || f.RouterID != "dev_gw" {
		t.Errorf("forward %+v", f)
	}
	if v := byKind[KindVPN]; v[0].Label != "IPsec s2s (TCP/UDP 500,4500) from 198.51.100.7" || v[1].Label != "WireGuard wg0 (UDP 51820)" {
		t.Errorf("vpn %+v", v)
	}
	if tu := byKind[KindTunnel][0]; !tu.TLS || tu.Host != "photos.example.com" || !strings.Contains(tu.Via, "home") {
		t.Errorf("tunnel %+v", tu)
	}
	keys := map[string]bool{}
	for _, x := range items {
		if keys[x.Key] {
			t.Errorf("duplicate key %s", x.Key)
		}
		keys[x.Key] = true
	}
}

// Pangolin (decision 0158): names and plain ports, public without a forward.
func TestCollectPangolin(t *testing.T) {
	items := Collect(nil, []model.Route{
		{Proxy: "pangolin", Source: "edge", Name: "home", Host: "a.example.com", Backend: "10.0.0.5:3000", TLS: true, Login: "a PIN", Enabled: true},
		{Proxy: "pangolin", Source: "edge", Name: "home", Host: "a.example.com", Backend: "10.0.0.6:3000", TLS: true, Login: "a PIN", Enabled: true},
		{Proxy: "pangolin", Source: "edge", Host: "b.example.com", Login: model.LoginNone, Enabled: true},
		{Proxy: "pangolin", Source: "edge", Name: "home", Port: 2222, Protocol: "tcp", Backend: "10.0.0.5:22", Login: model.LoginNone, Enabled: true},
		{Proxy: "pangolin", Source: "edge", Name: "home", Port: 2222, Protocol: "udp", Backend: "10.0.0.5:22", Login: model.LoginNone, Enabled: true},
	}, nil, nil)
	var got []string
	for _, x := range items {
		got = append(got, x.Key+" / "+x.Label+" / "+x.Via+" / "+x.ExtPort)
	}
	want := []string{
		"tunnel|edge|a.example.com / a.example.com / Pangolin home / 443",
		"tunnel|edge|b.example.com / b.example.com / Pangolin edge / 80",
		"tunnel|edge|tcp 2222 / TCP 2222 → 10.0.0.5:22 / Pangolin home / 2222",
		"tunnel|edge|udp 2222 / UDP 2222 → 10.0.0.5:22 / Pangolin home / 2222",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s", strings.Join(got, "\n"))
	}
	if h, p := BackendHostPort("10.0.0.5:3000"); h != "10.0.0.5" || p != 3000 {
		t.Errorf("a backend without a scheme: %s %d", h, p)
	}
}

func TestGrade(t *testing.T) {
	for _, c := range []struct {
		name  string
		f     Facts
		level string
		says  string
	}{
		{"unknown app behind a sign-in", Facts{Kind: KindTunnel, Port: 3000, TLS: true, Resolved: true, Login: "a Pangolin sign-in"}, LevelOK,
			"asks for a login first: a Pangolin sign-in"},
		{"no-login app behind a sign-in", Facts{Kind: KindTunnel, Port: 3000, TLS: true, App: "homepage", AppName: "Homepage", Resolved: true, Login: "a PIN"},
			LevelOK, "a PIN"},
		{"admin app behind a sign-in", Facts{Kind: KindTunnel, Port: 8006, TLS: true, App: "proxmox", AppName: "Proxmox VE", Resolved: true, Login: "a PIN"},
			LevelWarning, "manages your lab"},
		{"nothing asks", Facts{Kind: KindTunnel, Port: 3000, TLS: true, Resolved: true, Login: model.LoginNone}, LevelWarning, "nothing in front asks"},
		{"no-login app, nothing asks", Facts{Kind: KindTunnel, Port: 3000, TLS: true, App: "homepage", AppName: "Homepage", Login: model.LoginNone},
			LevelDanger, "no login by default"},
		{"ssh on a tunnel's port", Facts{Kind: KindTunnel, RawPort: true, Protocol: "tcp", Port: 22, ExtPort: 2222, Resolved: true, Login: model.LoginNone},
			LevelDanger, "SSH"},
		{"a game on a tunnel's port", Facts{Kind: KindTunnel, RawPort: true, Protocol: "udp", Port: 27015, ExtPort: 27015, Resolved: true, Login: model.LoginNone},
			LevelWarning, "no service Rackward knows"},
		{"ssh", Facts{Kind: KindForward, Port: 22, ExtPort: 2222, Scheme: "tcp", Resolved: true}, LevelDanger, "SSH"},
		{"docker api", Facts{Kind: KindForward, Port: 2375, ExtPort: 2375, Resolved: true}, LevelDanger, "Docker API"},
		{"proxmox", Facts{Kind: KindForward, Port: 8006, Scheme: "https", App: "proxmox", AppName: "Proxmox VE", Resolved: true},
			LevelDanger, "Proxmox VE manages your lab"},
		{"homepage", Facts{Kind: KindTunnel, Port: 3000, TLS: true, App: "homepage", AppName: "Homepage", Resolved: true},
			LevelDanger, "no login"},
		{"a web server's start page", Facts{Kind: KindTunnel, Port: 80, TLS: true, App: "nginx", AppName: "nginx", Resolved: true, Login: model.LoginNone},
			LevelWarning, "nothing in front asks"},
		{"plex", Facts{Kind: KindForward, Port: 32400, ExtPort: 32400, Scheme: "http", App: "plex", AppName: "Plex", Resolved: true},
			LevelWarning, "plain HTTP"},
		{"immich over a tunnel", Facts{Kind: KindTunnel, Port: 2283, TLS: true, App: "immich", AppName: "Immich", Resolved: true},
			LevelOK, "Immich has its own login"},
		{"basic auth", Facts{Kind: KindDomain, Port: 80, TLS: true, Scheme: "http", Status: 401, Resolved: true}, LevelOK, "HTTP 401"},
		{"unknown web", Facts{Kind: KindDomain, Port: 8080, TLS: true, Scheme: "http", Resolved: true}, LevelWarning,
			"can't tell whether it asks for a login"},
		{"nothing there", Facts{Kind: KindForward, Port: 9999, Resolved: false}, LevelWarning, "no known device"},
		{"vpn", Facts{Kind: KindVPN}, LevelOK, "needs its key"},
		{"site to site", Facts{Kind: KindVPN, Peer: "198.51.100.7"}, LevelOK, "accepts only 198.51.100.7"},
		{"upnp", Facts{Kind: KindUPnP, Port: 3074, Resolved: true}, LevelWarning, "UPnP"},
	} {
		level, why := Grade(c.f)
		if level != c.level || !strings.Contains(strings.Join(why, "; "), c.says) {
			t.Errorf("%s: %s %v", c.name, level, why)
		}
	}
}
