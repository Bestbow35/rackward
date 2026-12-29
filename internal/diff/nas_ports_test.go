package diff

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestNASPortLifecycle(t *testing.T) {
	const mac = "02:00:00:00:88:02"
	d := collector.NewSnapshot("storage", "synology")
	d.Devices = []model.Device{{Key: "nas", Kind: model.KindNAS, Source: "synology", Serial: "NAS-A", Status: model.StatusUp}}
	s := collector.NewSnapshot("switch", "snmp")
	s.Devices = []model.Device{{Key: "sw", Kind: model.KindSwitch, Source: "snmp"}}
	s.Interfaces = []model.Interface{{DeviceKey: "sw", Name: "g2", Kind: model.IfEthernet, OperUp: true}}
	learned := []model.FDBEntry{{DeviceKey: "sw", MAC: mac, Port: "g2"}}
	st := &State{}
	tick := func() []model.Event {
		t.Helper()
		r := correlate.CorrelateWith([]*collector.Snapshot{d, s}, ManualInput(st))
		var events []model.Event
		st, events = Diff(st, r, Options{Now: time.Now(), GoneAfter: 3})
		return events
	}
	tick()
	id := ""
	for _, dev := range st.Devices {
		if dev.Kind == model.KindNAS {
			id = dev.ID
		}
	}
	if id == "" {
		t.Fatal("missing NAS")
	}
	st.NASPorts = map[string][]model.NASPort{id: {{MAC: mac, Port: 2}}}
	s.FDB = learned
	tick()
	if len(st.Links) != 1 {
		t.Fatal("missing cable")
	}
	// Forget the jack while retaining the MAC. A prior precise result
	// cannot supply a port the user has just cleared.
	st.NASPorts[id][0].Port = 0
	tick()
	if len(st.Links) != 1 {
		t.Fatal("missing cable after removing label")
	}
	l := st.Links[0]
	if l.A.DeviceID == id && l.A.Interface != "" || l.B.DeviceID == id && l.B.Interface != "" {
		t.Errorf("stale port: %+v", l)
	}
	st.NASPorts[id][0].Port = 2
	tick()
	s.FDB = nil
	for range 4 {
		for _, e := range tick() {
			if e.Kind == model.EventPortDown || e.Kind == model.EventPortUp || e.Kind == model.EventLinkDown {
				t.Errorf("FDB expiry reported as a physical outage: %s", e.Summary)
			}
		}
	}
	// A real switch port failure must still be reported.
	s.FDB = learned
	tick()
	s.FDB = nil
	s.Interfaces[0].OperUp = false
	var down bool
	for range 3 {
		for _, e := range tick() {
			if e.Kind == model.EventLinkDown {
				down = true
			}
		}
	}
	if !down {
		t.Fatal("switch port failure hidden")
	}
	s.FDB = learned
	d.Devices[0].Serial = "NAS-B"
	tick()
	if len(st.NASPorts) != 0 || len(ManualInput(st).NASPorts) != 0 {
		t.Fatal("saved assignment leaked across a replacement")
	}
}

// A NAS may be listed twice until DSM first identifies its NIC. A failed
// DSM read must not let that old client take the cable back from the NAS.
func TestNASClientAfterFailedScan(t *testing.T) {
	const mac = "02:00:00:00:21:02"
	d := collector.NewSnapshot("storage", "synology")
	d.Devices = []model.Device{{Key: "nas", Kind: model.KindNAS, Source: "synology", Serial: "NAS-A", Status: model.StatusUp}}
	s := collector.NewSnapshot("network", "unifi")
	s.Devices = []model.Device{
		{Key: "sw", Kind: model.KindSwitch, Source: "unifi"},
		{Key: "client", Kind: model.KindClient, Source: "unifi", Observed: true, MACs: []string{mac}},
	}
	s.Interfaces = []model.Interface{{DeviceKey: "sw", Name: "g2", Kind: model.IfEthernet, OperUp: true}, {DeviceKey: "sw", Name: "g3", Kind: model.IfEthernet, OperUp: true}}
	s.FDB = []model.FDBEntry{{DeviceKey: "sw", MAC: mac, Port: "g2"}}
	var tick int
	run := func(st *State, failed bool) (*State, []model.Event) {
		tick++
		snaps := []*collector.Snapshot{s}
		if !failed {
			snaps = append(snaps, d)
		}
		res := correlate.CorrelateWith(snaps, ManualInput(st))
		return Diff(st, res, Options{Now: time.Unix(int64(tick)*300, 0), GoneAfter: 3, Failed: map[string]bool{"storage": failed}})
	}
	st, _ := run(&State{}, false)
	var cid, nid string
	for _, dev := range st.Devices {
		switch dev.Kind {
		case model.KindNAS:
			nid = dev.ID
		case model.KindClient:
			cid = dev.ID
		}
	}
	if cid == "" || nid == "" || len(st.Links) != 1 || st.Links[0].B.DeviceID != cid {
		t.Fatalf("expected separate client: %+v", st.Links)
	}
	d.Interfaces = []model.Interface{{DeviceKey: "nas", Name: "eth0", MAC: mac, Kind: model.IfEthernet, Source: "synology", OperUp: true, PortIndex: 1}}
	joined, _ := run(st, false)
	if len(joined.Links) != 1 || joined.Links[0].B.DeviceID != nid || joined.Links[0].B.Interface != "eth0" {
		t.Fatalf("expected a NAS cable: %+v", joined.Links)
	}
	st = joined
	for _, failed := range []bool{true, true, true, true, false} {
		next, events := run(st, failed)
		if len(next.Links) != 1 || next.Links[0].ID != joined.Links[0].ID || next.Links[0].Status != LinkUp {
			t.Fatalf("cable changed during outage or recovery: %+v", next.Links)
		}
		for _, dev := range next.Devices {
			if dev.ID == cid && dev.Present || dev.ID == nid && !dev.Present {
				t.Errorf("wrong device present: %+v", dev)
			}
			if dev.ID == nid && failed && !dev.LastSeen.Equal(time.Unix(600, 0)) {
				t.Error("observed client advanced DSM last seen")
			}
		}
		for _, e := range events {
			switch e.Kind {
			case model.EventDeviceGone, model.EventDeviceBack, model.EventLinkMoved, model.EventLinkDown, model.EventLinkUp:
				t.Errorf("spurious change: %s", e.Summary)
			}
		}
		st = next
	}
	for _, tc := range []string{"other source failed", "current conflict", "shared port MAC", "wireless", "changed client MAC", "different switch", "DSM removed NIC"} {
		t.Run(tc, func(t *testing.T) {
			input := *st
			input.Interfaces = append([]model.Interface(nil), st.Interfaces...)
			snapshots := []*collector.Snapshot{s}
			failed := map[string]bool{"storage": true}
			if tc == "DSM removed NIC" {
				noPorts := *d
				noPorts.Interfaces = nil
				snapshots = append(snapshots, &noPorts)
				failed = nil
			}
			result := correlate.CorrelateWith(snapshots, ManualInput(&input))
			client := result.Device("network/client")
			if client == nil {
				t.Fatal("missing client")
			}
			switch tc {
			case "other source failed":
				failed = map[string]bool{"another": true}
			case "current conflict":
				result.Devices = append(result.Devices, model.Device{ID: "other/server", MACs: []string{mac}, Kind: model.KindServer})
			case "shared port MAC":
				input.Interfaces = append(input.Interfaces, model.Interface{DeviceID: nid, Name: "eth1", MAC: mac, Kind: model.IfEthernet, Source: "synology"})
			case "wireless":
				result.Interfaces = append(result.Interfaces, model.Interface{DeviceID: client.ID, Kind: model.IfWireless, MAC: mac})
			case "changed client MAC":
				client.MACs = []string{"02:00:00:00:21:03"}
			case "different switch":
				input.Links = append([]Link(nil), st.Links...)
				input.Links[0].A.DeviceID = "other-sw"
			}
			got, _ := Diff(&input, result, Options{Now: time.Unix(3000, 0), GoneAfter: 3, Failed: failed})
			for _, dev := range got.Devices {
				if dev.ID == cid && dev.Present {
					return
				}
			}
			t.Fatal("unconfirmed match hid a client")
		})
	}
	// A real move to another port must still be visible on a failed cycle.
	s.FDB[0].Port = "g3"
	moved, _ := run(st, true)
	for _, l := range moved.Links {
		if l.A.Interface == "g3" && l.B.DeviceID == cid && l.Status == LinkUp {
			return
		}
	}
	t.Errorf("switch port change hidden: %+v", moved.Links)
}
