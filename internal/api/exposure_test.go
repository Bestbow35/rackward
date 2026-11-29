package api

import (
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestBuildExposure(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	st := &diff.State{
		Devices: []diff.Device{
			dev("gw", "gw-01", model.KindRouter, "", ""), dev("pve", "pve-01", model.KindServer, "", ""),
			dev("plex", "media-01", model.KindServer, "pve", model.GuestLXC), dev("npm", "proxy-01", model.KindServer, "pve", model.GuestLXC),
		},
		Addresses: []model.Address{{DeviceID: "plex", IP: "10.0.1.24"}, {DeviceID: "npm", IP: "10.0.1.23"}, {DeviceID: "pve", IP: "10.0.1.19"}},
		Routers: []model.RouterInfo{{Source: "gw-01", DeviceID: "gw", Kind: "unifi",
			Forwards: []model.Forward{
				{Name: "plex", Protocol: "tcp", ExtPort: "32400", IntIP: "10.0.1.24", Enabled: true},
				{Name: "https", Protocol: "tcp", ExtPort: "443", IntIP: "10.0.1.23", Enabled: true},
				{Name: "pve", Protocol: "tcp", ExtPort: "8006", IntIP: "10.0.1.19", Enabled: true},
				{Name: "old", Protocol: "udp", ExtPort: "27015", IntIP: "10.0.1.71", Enabled: false},
			},
			VPNServers: []model.VPNServer{{Kind: "wireguard", Name: "wg0", Protocol: "udp", Port: "51820", Enabled: true}},
			UPnP:       &model.UPnP{Enabled: true, Mappings: []model.UPnPMapping{}, MappingsUnknown: true}}},
		Routes: []model.Route{{Proxy: "npm", Source: "npm", DeviceID: "npm", Host: "app.example.com", Backend: "http://10.0.1.24:32400",
			TLS: true, Enabled: true}},
		Exposures: []diff.Exposure{{Key: "vpn|gw-01|wireguard|wg0", Since: now.Add(-time.Hour)}},
	}
	svcs := []store.Service{{ID: 3, DeviceID: "plex", Name: "Plex", Port: 32400, Protocol: "http"},
		{ID: 4, DeviceID: "pve", Name: "Proxmox", Port: 8006, Protocol: "https"}}
	idents := map[string]store.WebIdent{"service:3": {App: "plex", Status: 401}, "service:4": {App: "proxmox", Status: 200}}
	rep := buildExposure(st, svcs, idents, now)
	if rep.Counts.Danger != 1 || len(rep.Items) != 5 || rep.Have.Routers != 1 || rep.Have.Proxies != 1 {
		t.Fatalf("counts %+v have %+v items %d", rep.Counts, rep.Have, len(rep.Items))
	}
	first := rep.Items[0]
	if first.Level != "danger" || first.DeviceName != "pve-01" || !strings.Contains(strings.Join(first.Reasons, " "), "Proxmox VE") {
		t.Errorf("worst first: %+v", first)
	}
	byKey := map[string]ExposureDTO{}
	for _, x := range rep.Items {
		byKey[x.Kind+" "+x.Label] = x
	}
	p := byKey["forward TCP 32400 → 10.0.1.24:32400 (plex)"]
	if p.ServiceID != 3 || p.App != "plex" || p.DeviceName != "media-01" || len(p.Chain) < 3 || p.Chain[0].Kind != "forward" {
		t.Errorf("plex %+v", p)
	}
	d := byKey["domain app.example.com"]
	if d.Level != "ok" || d.Chain[0].Kind != "forward" || d.ServiceID != 3 {
		t.Errorf("proxied name %+v", d)
	}
	if v := byKey["vpn WireGuard wg0 (UDP 51820)"]; v.Since == nil || v.Level != "ok" {
		t.Errorf("vpn %+v", v)
	}
	if len(rep.Off) != 1 || len(rep.UPnP) != 1 || !rep.UPnP[0].MappingsUnknown {
		t.Errorf("off %v upnp %+v", rep.Off, rep.UPnP)
	}
}
