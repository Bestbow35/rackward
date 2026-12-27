package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestRoutersRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	dev := next.Devices[0].ID
	exp := now.Add(time.Hour)
	ri := model.RouterInfo{DeviceID: dev, Kind: "openwrt", Source: "gw",
		Networks:   []model.Network{{Name: "lan", Interface: "br-lan", Role: model.RoleLAN, CIDR: "10.0.50.0/24", Up: true}},
		Leases:     []model.Lease{{IP: "10.0.50.12", MAC: "02:00:00:00:50:12", Expires: &exp, Static: true}},
		Forwards:   []model.Forward{{Protocol: "tcp", ExtPort: "7878", IntIP: "10.0.50.12", Enabled: true}},
		Peers:      []model.VPNPeer{{Kind: "wireguard", Tunnel: "wg0", ID: "K=", Connected: true}},
		VPNServers: []model.VPNServer{{Kind: "wireguard", Name: "wg0", Interface: "wan", Protocol: "udp", Port: "51820", Enabled: true}},
		UPnP: &model.UPnP{Enabled: true, Mappings: []model.UPnPMapping{{Protocol: "udp", ExtPort: "3074", IntIP: "10.0.50.30",
			IntPort: "3074", Description: "game"}}},
		Missing: []string{"arp table: permission denied"}}
	unknown := model.RouterInfo{DeviceID: "dev_gone", Kind: "pfsense", Source: "pf"}
	next.Routers = []model.RouterInfo{ri, unknown}
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Routers) != 2 {
		t.Fatalf("routers = %+v", got.Routers)
	}
	g := got.Routers[0]
	g.Leases[0].Expires = &exp // time zone of the decoded value
	if !reflect.DeepEqual(g, ri) {
		t.Errorf("round trip:\n got %+v\nwant %+v", g, ri)
	}
	// A device the store doesn't know: kept without a device, lists as [] not null.
	if u := got.Routers[1]; u.DeviceID != "" || u.Networks == nil || u.Leases == nil || u.UPnP != nil {
		t.Errorf("unknown device = %+v", u)
	}
	one, err := s.Routers(ctx, dev)
	if err != nil || len(one) != 1 || one[0].Source != "gw" {
		t.Errorf("by device = %+v, %v", one, err)
	}
}

// Exposures (M17) round-trip through the store.
func TestExposuresRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	next.Exposures = []diff.Exposure{{Key: "forward|gw|x", Kind: "forward", Source: "gw", Label: "TCP 443 → 10.0.0.5:443",
		Since: now.Add(-time.Hour), LastSeen: now, Missing: 1}}
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Exposures) != 1 || !reflect.DeepEqual(got.Exposures[0], next.Exposures[0]) {
		t.Errorf("exposures = %+v", got.Exposures)
	}
}

func TestBackupsRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	run := now.Add(-time.Hour)
	next.Backups = []model.BackupInfo{{Kind: "proxmox", Source: "pve", DeviceID: "dev_x", Name: "pve-01",
		Jobs:    []model.BackupJob{{ID: "j1", Type: model.JobBackup, Enabled: true, All: true, LastRun: &run, LastStatus: model.BackupFailed, Failed: []string{"a (ct/1)"}}},
		Copies:  []model.BackupCopy{{Target: "ct/1", Name: "a", LastRun: &run, LastStatus: model.BackupFailed, LastError: "x"}},
		Protect: []model.BackupTarget{{Target: "ct/1", Name: "a", DeviceID: "dev_a", Covered: true, JobRun: &run}},
		Stores:  []model.BackupStore{{Name: "main", Total: 10, Used: 5}}}}
	next.BackupStates = []diff.BackupState{{Key: "guest:dev_a", Status: "failed", Since: now, FirstSeen: now.Add(-48 * time.Hour)}}
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Backups, next.Backups) || !reflect.DeepEqual(got.BackupStates, next.BackupStates) {
		t.Errorf("backups = %+v\nstates = %+v", got.Backups, got.BackupStates)
	}
}

// Routes keep what a visitor must get past, and one port can be published over TCP and UDP to the same place (decision 0158).
func TestRoutesRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC), GoneAfter: 2})
	next.Routes = []model.Route{
		{Proxy: "pangolin", Source: "edge", Port: 2222, Protocol: "tcp", Backend: "10.0.0.26:22", Login: model.LoginNone, Enabled: true},
		{Proxy: "pangolin", Source: "edge", Port: 2222, Protocol: "udp", Backend: "10.0.0.26:22", Login: model.LoginNone, Enabled: true},
		{Proxy: "pangolin", Source: "edge", Name: "home", Host: "a.example.com", Backend: "10.0.0.5:3000", TLS: true, Login: "a PIN", Enabled: true},
	}
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Routes, next.Routes) {
		t.Errorf("round trip:\n got %+v\nwant %+v", got.Routes, next.Routes)
	}
}
