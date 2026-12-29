package diff

import (
	"slices"
	"strings"
	"testing"
	"time"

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

// oneCable leaves only port25's cable: the aggregate is a trunk of one port. Before the
// trunks were read, it was there twice: each switch reported it on its trunk.
func oneCable(trunksRead bool) func(string, *collector.Snapshot) {
	return func(_ string, s *collector.Snapshot) {
		unheard(s, "port26")
		for i := range s.Interfaces {
			x := &s.Interfaces[i]
			if x.Name == "port26" || !trunksRead {
				x.BondParent = ""
			}
			if x.Kind == model.IfBond && !trunksRead {
				x.Kind = model.IfVirtual
			}
		}
	}
}

// The second entry of a cable that was there twice is dropped, not down.
func TestCableOnceThereTwice(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(fortiSwitches(t, oneCable(false))), model.EventBaseline)
	before := slices.Clone(w.state.Links)
	if len(before) != 2 {
		t.Fatalf("%d links before, want the cable twice", len(before))
	}
	for range 4 {
		want(t, w.cycle(fortiSwitches(t, oneCable(true))))
		if len(w.state.Links) != 1 || w.state.Links[0].Status != LinkUp {
			t.Fatalf("links: %+v, want the one cable, up", w.state.Links)
		}
	}
	// One that went down before this was known goes as well.
	for _, l := range before {
		l.Status, l.Missing = LinkDown, 9
		w.state.Links = append(w.state.Links, l)
	}
	want(t, w.cycle(fortiSwitches(t, oneCable(true))))
	if len(w.state.Links) != 1 {
		t.Errorf("%d links, want the old entries gone: %+v", len(w.state.Links), w.state.Links)
	}
}

// An aggregate named from the other side while one of its cables goes: which one it was
// can't be told, but that one is out is still said.
func TestCableOutWhileTheOtherSideNamesThem(t *testing.T) {
	for _, quiet := range []string{"a", "b"} {
		w := newWorld(t)
		want(t, w.cycle(fortiSwitches(t, nil)), model.EventBaseline)
		var evs []model.Event
		for range 3 {
			evs = append(evs, w.cycle(fortiSwitches(t, func(name string, s *collector.Snapshot) {
				unheard(s, "port26")
				if name == quiet {
					unheard(s, "port25")
				}
			}))...)
		}
		want(t, evs, model.EventLinkDown)
	}
}

// A cable that was put on an interface which turns out to be no port loses that end:
// nothing says which port it is in. The same cable, so no event.
func TestCableOnNoPort(t *testing.T) {
	read := func(kind model.InterfaceKind) map[string]*collector.Snapshot {
		snaps := fortiSwitches(t, func(name string, s *collector.Snapshot) {
			if name != "b" {
				return
			}
			for i := range s.Interfaces {
				if strings.HasPrefix(s.Interfaces[i].Name, "internal") {
					s.Interfaces[i].Kind = kind
				}
			}
		})
		chassis := snaps["b"].Devices[0].ChassisID
		snaps["gw"] = &collector.Snapshot{Collector: "gw", Kind: "unifi",
			Devices:    []model.Device{{Key: "gw", Name: "gw", Kind: model.KindRouter, MACs: []string{"02:00:00:00:77:01"}, Status: model.StatusUp, Source: "unifi"}},
			Interfaces: []model.Interface{{DeviceKey: "gw", Name: "Port 8", Kind: model.IfEthernet, OperUp: true, Source: "unifi"}},
			Neighbors:  []model.Neighbor{{DeviceKey: "gw", LocalPort: "Port 8", Protocol: "lldp", ChassisID: chassis, PortID: chassis, Source: "unifi"}}}
		return snaps
	}
	far := func(w *world) string {
		for _, l := range w.state.Links {
			if l.A.Interface == "Port 8" {
				return l.B.Interface
			}
			if l.B.Interface == "Port 8" {
				return l.A.Interface
			}
		}
		return "no cable"
	}
	w := newWorld(t)
	want(t, w.cycle(read(model.IfEthernet)), model.EventBaseline)
	if got := far(w); !strings.HasPrefix(got, "internal") {
		t.Fatalf("before: on %q", got)
	}
	for range 3 {
		want(t, w.cycle(read(model.IfVirtual)))
	}
	if got := far(w); got != "" {
		t.Errorf("on %q, want no port", got)
	}
	// The switch isn't read for a while: what is known of its cables stays.
	links := len(w.state.Links)
	want(t, w.cycle(read(model.IfVirtual), "b"))
	want(t, w.cycle(read(model.IfVirtual)))
	if len(w.state.Links) != links {
		t.Errorf("%d links, want %d", len(w.state.Links), links)
	}
}

// Which ports the cables of a bond are in, once worked out from their traffic, holds for
// as long as they are up, also when it can't be told for a while.
func TestCableInABondStaysInItsPort(t *testing.T) {
	since := func(at time.Time) func(string, *collector.Snapshot) {
		return func(_ string, s *collector.Snapshot) {
			for i := range s.Traffic {
				s.Traffic[i].Since = at
			}
		}
	}
	counted, uncounted := since(time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)), since(time.Time{})
	ends := func(w *world) string {
		var out []string
		for _, l := range w.state.Links {
			out = append(out, l.A.Interface+"-"+l.B.Interface+" "+l.Status)
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	const exact, open = "port25-port25 up, port26-port26 up", "label-02-port25 up, label-02-port26 up"
	w := newWorld(t)
	want(t, w.cycle(fortiSwitches(t, uncounted)), model.EventBaseline)
	if got := ends(w); got != open {
		t.Fatalf("without counters: %s, want %s", got, open)
	}
	for i, edit := range []func(string, *collector.Snapshot){counted, uncounted, uncounted, counted} {
		want(t, w.cycle(fortiSwitches(t, edit)))
		if got := ends(w); got != exact {
			t.Errorf("cycle %d: %s, want %s", i, got, exact)
		}
	}

	// Its port has no link: someone may be plugging it in elsewhere, so it isn't taken for granted any more.
	w.cycle(fortiSwitches(t, func(name string, s *collector.Snapshot) {
		uncounted(name, s)
		for i := range s.Interfaces {
			if n := s.Interfaces[i].Name; n == "port25" || n == "port26" {
				s.Interfaces[i].OperUp = false
			}
		}
	}))
	if got := ends(w); got != open {
		t.Errorf("after the ports were down: %s, want %s", got, open)
	}
}

// The two cables of a bond were swapped: each is in another port than before.
func TestCablesSwappedInABond(t *testing.T) {
	w := newWorld(t)
	at := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	traffic := func(swapped bool) func(string, *collector.Snapshot) {
		return func(name string, s *collector.Snapshot) {
			var ps []*model.Traffic
			for i := range s.Traffic {
				s.Traffic[i].Since = at
				if p := s.Traffic[i].Port; p == "port25" || p == "port26" {
					ps = append(ps, &s.Traffic[i])
				}
			}
			if swapped && name == "a" {
				ps[0].In, ps[1].In = ps[1].In, ps[0].In
				ps[0].Out, ps[1].Out = ps[1].Out, ps[0].Out
			}
		}
	}
	want(t, w.cycle(fortiSwitches(t, traffic(false))), model.EventBaseline)
	want(t, w.cycle(fortiSwitches(t, traffic(true))), model.EventLinkMoved, model.EventLinkUp)
	for range 4 {
		want(t, w.cycle(fortiSwitches(t, traffic(true))))
	}
	var got []string
	for _, l := range w.state.Links {
		got = append(got, l.A.Interface+"-"+l.B.Interface+" "+l.Status)
	}
	slices.Sort(got)
	if want := []string{"port25-port26 up", "port26-port25 up"}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
