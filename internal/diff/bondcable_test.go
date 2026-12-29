package diff

import (
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// fortiSwitches are the two recorded FortiSwitches with a two-cable aggregate
// (port25 and port26 on both), changed by edit.
func fortiSwitches(t *testing.T, edit func(name string, s *collector.Snapshot)) map[string]*collector.Snapshot {
	t.Helper()
	out := map[string]*collector.Snapshot{}
	for name, dir := range map[string]string{"a": "fortiswitch-124g-8.0.0", "b": "fortiswitch-124g-fpoe-8.0.0"} {
		raw, err := collector.ReadRaw("../../testdata/snmp/" + dir)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := collector.ParserFor("snmp")
		s, err := p(name, raw)
		if err != nil {
			t.Fatal(err)
		}
		if edit != nil {
			edit(name, s)
		}
		out[name] = s
	}
	return out
}

// unheard drops what a switch hears of the other one's port.
func unheard(s *collector.Snapshot, port string) {
	s.Neighbors = slices.DeleteFunc(s.Neighbors, func(n model.Neighbor) bool {
		return n.PortID == port && (n.SysName == "dev-03" || n.SysName == "dev-04")
	})
}

// A cable in an aggregate is known by the aggregate or, when it is the only one
// left, by its port. That is the same cable: only the one that is out is reported.
func TestCableInABondIsNotMoved(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(fortiSwitches(t, nil)), model.EventBaseline)

	oneOut := func(_ string, s *collector.Snapshot) {
		unheard(s, "port26")
		for i := range s.Interfaces {
			if s.Interfaces[i].Name == "port26" {
				s.Interfaces[i].OperUp = false
			}
		}
	}
	want(t, w.cycle(fortiSwitches(t, oneOut)), model.EventPortDown, model.EventPortDown)
	evs := w.cycle(fortiSwitches(t, oneOut))
	want(t, evs, model.EventLinkDown)
	if !strings.Contains(evs[0].Summary, "port26") {
		t.Errorf("down: %s, want port26's cable", evs[0].Summary)
	}
	evs = w.cycle(fortiSwitches(t, nil))
	want(t, evs, model.EventLinkUp, model.EventPortUp, model.EventPortUp)
	if s := kinds(evs); strings.Contains(s, "port25") {
		t.Errorf("up:\n%s\nport25 was never down", s)
	}

	// One switch misses the other's port for a moment: the cables are named from the other side.
	want(t, w.cycle(fortiSwitches(t, func(name string, s *collector.Snapshot) {
		if name == "a" {
			unheard(s, "port26")
		}
	})))
	want(t, w.cycle(fortiSwitches(t, nil)))
	want(t, w.cycle(fortiSwitches(t, nil)))
	if len(w.state.Links) != 2 {
		t.Errorf("%d links, want the two cables", len(w.state.Links))
	}
}

// Before the trunks were read, one of the two cables was there twice, once from each
// switch, and the other not at all. Reading them is no change to the cabling.
func TestCableInABondKnownFromNowOn(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(fortiSwitches(t, func(_ string, s *collector.Snapshot) {
		for i := range s.Interfaces {
			if x := &s.Interfaces[i]; x.Kind == model.IfBond {
				x.Kind = model.IfVirtual
			}
			s.Interfaces[i].BondParent = ""
		}
	})), model.EventBaseline)
	for range 4 {
		want(t, w.cycle(fortiSwitches(t, nil)))
	}
	if len(w.state.Links) != 2 {
		t.Errorf("%d links, want the two cables", len(w.state.Links))
	}
}
