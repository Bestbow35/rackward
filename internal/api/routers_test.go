package api

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestBuildRouters(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	st := &diff.State{
		Devices: []diff.Device{
			{Device: model.Device{ID: "dev_rtr", Name: "gw-lab-01", Kind: model.KindRouter, Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "dev_radarr", Name: "radarr", MgmtIP: "10.0.50.12", Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "dev_plug", Name: "plug-01", Status: model.StatusUp}, Present: true},
		},
		Interfaces: []model.Interface{{DeviceID: "dev_plug", MAC: "02:00:00:00:20:07"}},
		Addresses:  []model.Address{{DeviceID: "dev_rtr", IP: "10.0.50.1"}, {DeviceID: "dev_radarr", IP: "10.0.50.12"}},
		Health: []diff.HealthItem{{Health: model.Health{DeviceID: "dev_rtr", Kind: model.HealthGateway, Name: "wan",
			Status: model.HealthDegraded, Reasons: []string{"WAN down"}}, Since: past}},
		Routers: []model.RouterInfo{{DeviceID: "dev_rtr", Kind: "openwrt", Source: "gw",
			Networks: []model.Network{
				{Name: "wan", Role: model.RoleWAN, Address: "10.0.0.140", CIDR: "10.0.0.0/24"},
				{Name: "lan", Role: model.RoleLAN, Address: "10.0.50.1", CIDR: "10.0.50.0/24"}},
			Leases: []model.Lease{
				{IP: "10.0.20.57", MAC: "02:00:00:00:20:07", Expires: &past},
				{IP: "10.0.50.12", MAC: "02:00:00:00:50:12", Expires: &future}},
			Forwards: []model.Forward{
				{Protocol: "tcp", ExtPort: "7878", IntIP: "10.0.50.12", Enabled: true},
				{Protocol: "tcp", ExtPort: "8080", IntIP: "10.0.50.99", Enabled: true}},
			Peers:   []model.VPNPeer{{Kind: "wireguard", Tunnel: "wg0", ID: "K=", StateUnknown: true}},
			Missing: []string{"wireguard status: permission denied"}},
		},
	}
	svcs := []store.Service{{ID: 7, DeviceID: "dev_radarr", Port: 7878, Name: "HTTP :7878"}}
	out := buildRouters(st, svcs, "", now)
	if len(out) != 1 {
		t.Fatalf("routers = %+v", out)
	}
	r := out[0]
	if r.DeviceName != "gw-lab-01" || r.KindLabel != "OpenWrt" || r.Status != "up" || len(r.Gateways) != 1 ||
		r.Gateways[0].Summary != "WAN down" {
		t.Errorf("router = %+v", r)
	}
	if r.Networks[0].AddressKind != "private" || r.Networks[1].AddressKind != "" || r.Networks[1].Hosts != 1 || r.Networks[1].Leases != 1 {
		t.Errorf("networks = %+v", r.Networks)
	}
	if l := r.Leases[0]; l.DeviceID != "dev_plug" || !l.Expired {
		t.Errorf("lease by MAC = %+v", l)
	}
	if l := r.Leases[1]; l.DeviceID != "dev_radarr" || l.Expired {
		t.Errorf("lease by IP = %+v", l)
	}
	if f := r.Forwards[0]; f.DeviceName != "radarr" || f.ServiceID != 7 {
		t.Errorf("forward = %+v", f)
	}
	if f := r.Forwards[1]; f.DeviceID != "" {
		t.Errorf("unknown target = %+v", f)
	}
	if r.Peers[0].StatusKnown {
		t.Errorf("peer status = %+v", r.Peers[0])
	}
	if got := buildRouters(st, nil, "dev_other", now); len(got) != 0 {
		t.Errorf("device filter = %+v", got)
	}
	for in, want := range map[string]string{"203.0.113.7": "public", "100.72.1.1": "cgnat", "192.168.1.2": "private", "x": ""} {
		if got := addressKind(in); got != want {
			t.Errorf("addressKind(%s) = %q", in, got)
		}
	}
}
