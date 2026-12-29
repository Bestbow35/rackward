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
