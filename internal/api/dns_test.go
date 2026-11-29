package api

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// GET /api/dns joins a DNS / DHCP server's leases (by MAC, else address) and
// records (by address) to devices, and counts how much of each pool is leased.
func TestBuildDNS(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	future, past := now.Add(time.Hour), now.Add(-time.Hour)
	st := &diff.State{
		Devices: []diff.Device{
			{Device: model.Device{ID: "dev_pi", Name: "dns-01", Status: model.StatusUp}, Present: true},
			{Device: model.Device{ID: "dev_nas", Name: "nas-01", MgmtIP: "10.0.0.20"}, Present: true},
			{Device: model.Device{ID: "dev_lap", Name: "laptop", MACs: []string{"02:00:00:00:01:01"}}, Present: true},
		},
		Health: []diff.HealthItem{{Health: model.Health{DeviceID: "dev_pi", Kind: model.HealthDNS, Name: "blocking",
			Status: model.HealthWarning, Reasons: []string{"blocking is off"}}}},
		DNS: []model.DNSServer{{DeviceID: "dev_pi", Kind: "pihole", Source: "pihole", DNS: true, DHCP: true, Blocking: "off",
			Records: []model.DNSRecord{{Name: "nas.lan", Type: "A", Value: "10.0.0.20", Enabled: true},
				{Name: "www.lan", Type: "CNAME", Value: "nas.lan", Enabled: true}},
			Pools: []model.DHCPPool{{Start: "10.0.0.100", End: "10.0.0.109"}},
			Leases: []model.Lease{
				{IP: "10.0.0.101", MAC: "02:00:00:00:01:01", Hostname: "laptop-01", Expires: &future},
				{IP: "10.0.0.102", MAC: "02:00:00:00:01:02", Expires: &past},
				{IP: "10.0.0.20", Hostname: "nas", Static: true}}}},
	}
	out := buildDNS(st, "", now)
	if len(out) != 1 {
		t.Fatalf("servers = %+v", out)
	}
	s := out[0]
	if s.KindLabel != "Pi-hole" || s.DeviceName != "dns-01" || s.Status != "up" || len(s.Health) != 1 || s.Health[0].Status != "warning" {
		t.Errorf("server = %+v", s)
	}
	if s.Records[0].DeviceID != "dev_nas" || s.Records[1].DeviceID != "" {
		t.Errorf("records = %+v", s.Records)
	}
	if s.Leases[0].DeviceID != "dev_lap" || s.Leases[1].DeviceID != "" || !s.Leases[1].Expired || s.Leases[2].DeviceID != "dev_nas" {
		t.Errorf("leases = %+v", s.Leases)
	}
	// One live dynamic lease in a pool of ten (the expired one and the reservation outside it don't count).
	if p := s.Pools[0]; p.Size != 10 || p.Leased != 1 {
		t.Errorf("pool = %+v", p)
	}
	if got := buildDNS(st, "dev_nas", now); len(got) != 0 {
		t.Errorf("filtered = %+v", got)
	}
}
