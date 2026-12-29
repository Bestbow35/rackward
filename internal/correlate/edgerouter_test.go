package correlate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/router"
	"github.com/Bestbow35/rackward/internal/collector/snmp"
	"github.com/Bestbow35/rackward/internal/model"
)

// One EdgeRouter X read over its web API and over SNMP (decisions 0180, 0181):
// one router, and the hosts in its ARP table with the names of its leases.
func TestEdgeRouterTwoSources(t *testing.T) {
	read := func(dir string, parse collector.ParseFunc) *collector.Snapshot {
		raw, err := collector.ReadRaw("../../testdata/" + dir)
		if err != nil {
			t.Fatal(err)
		}
		s, err := parse(dir, raw)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	web, arp := read("edgeos/3.0.1", router.ParseEdgeOS), read("snmp/edgeos-3.0.1", snmp.Parse)
	for _, snaps := range [][]*collector.Snapshot{{web, arp}, {arp, web}, {arp}} {
		res := Correlate(snaps)
		clients, named := 0, 0
		var r *model.Device
		for i, d := range res.Devices {
			if d.Kind != model.KindClient {
				if r != nil {
					t.Fatalf("two routers: %+v and %+v", r, d)
				}
				r = &res.Devices[i]
				continue
			}
			clients++
			if d.Name != "" {
				named++
			}
		}
		if r == nil || r.Kind != model.KindRouter || r.Vendor != "Ubiquiti" || r.OS != "EdgeOS" || r.OSVersion != "3.0.1" {
			t.Fatalf("router = %+v", r)
		}
		want := 6
		if len(snaps) == 1 { // SNMP alone knows no names
			want = 0
		}
		if clients != 6 || named != want {
			t.Errorf("%d clients, %d named, want 6 and %d", clients, named, want)
		}
		ports, up := 0, 0
		for _, i := range res.Interfaces {
			if i.DeviceID == r.ID && i.Kind.IsPhysical() {
				ports++
				if i.OperUp {
					up++
				}
			}
		}
		if ports != 5 || up != 2 {
			t.Errorf("%d of %d ports up, want 2 of 5", up, ports)
		}
	}
}
