package diff

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Two MAC-table entries can give way to a single observation of the whole
// aggregate. Keeping either old entry as a quiet cable counts its speed twice.
func TestNASBondReplacesMemberObservations(t *testing.T) {
	scan := func(members, degraded bool) map[string]*collector.Snapshot {
		fdb := map[string]string{nic0: "Port 11"}
		if members {
			fdb[nic1] = "Port 12"
		}
		ss := lag(fdb)
		sw, nas := ss["sw"], ss["pve"]
		sw.Devices[0].Source = "unifi"
		nas.Collector, nas.Kind = "dsm", "synology"
		nas.Devices[0] = model.Device{Key: "h", Name: "nas", Kind: model.KindNAS, Source: "synology", Status: model.StatusUp}
		nas.Interfaces[0].Name, nas.Interfaces[1].Name = "eth0", "eth1"
		if !members {
			nas.Interfaces[0].MAC, nas.Interfaces[1].MAC = "", ""
			nas.Interfaces[2].MAC = nic0
		}
		for _, s := range []*collector.Snapshot{sw, nas} {
			for i := range s.Interfaces {
				s.Interfaces[i].Source = s.Kind
				s.Interfaces[i].SpeedMbps = 1000
			}
			s.Interfaces[2].SpeedMbps = 2000
			if degraded {
				s.Interfaces[1].OperUp = false
				s.Interfaces[1].SpeedMbps = 0
				s.Interfaces[2].SpeedMbps = 1000
			}
		}
		return map[string]*collector.Snapshot{"sw": sw, "dsm": nas}
	}
	w := newWorld(t)
	want(t, w.cycle(scan(true, false)), model.EventBaseline)
	if upLinks(w) != 2 {
		t.Fatalf("want two MAC-table observations, got %+v", w.state.Links)
	}
	check := func(port string) {
		t.Helper()
		if len(w.state.Links) != 1 || upLinks(w) != 1 || w.state.Links[0].A.Interface != port || w.state.Links[0].B.Interface != "bond0" {
			t.Fatalf("want only %s to bond0, got %+v", port, w.state.Links)
		}
	}
	for range 2 {
		want(t, w.cycle(scan(false, false)))
		check("LAG 11")
	}
	want(t, w.cycle(scan(false, true)), model.EventPortDown, model.EventPortDown)
	check("Port 11")
	want(t, w.cycle(scan(false, true)))
	check("Port 11")
	want(t, w.cycle(scan(false, false)), model.EventPortUp, model.EventPortUp)
	check("LAG 11")
	want(t, w.cycle(scan(false, false)))
	check("LAG 11")

	// If individual ports are reported again, keep both of them.
	want(t, w.cycle(scan(true, false)), model.EventLinkUp)
	want(t, w.cycle(scan(true, false)))
	if len(w.state.Links) != 2 || upLinks(w) != 2 {
		t.Fatalf("want both member links back, got %+v", w.state.Links)
	}
}
