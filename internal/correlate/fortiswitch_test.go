package correlate

import (
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A recorded FortiGate 120G and two of its FortiSwitches (issue 59): dev-01 x4 in
// dev-03 port30, and dev-03 port25 and port26 in dev-04 as one aggregate. The
// switches report LLDP on their trunks. A trunk of one is its port; the aggregate's
// two cables are there once each, with the port one side names.
func TestFortiSwitchesRecorded(t *testing.T) {
	fg, a, b := "fortigate-120g-8.0.3", "fortiswitch-124g-8.0.0", "fortiswitch-124g-fpoe-8.0.0"
	for _, order := range [][]string{{fg, a, b}, {b, a, fg}, {a, fg, b}} {
		var in []*sb
		for _, dir := range order {
			in = append(in, recordedSNMP(t, dir, dir))
		}
		r := run(t, in...)
		got := linkStr(r)
		slices.Sort(got)
		want := []string{
			"dev-01:x4-dev-03:port30 lldp 100",
			"dev-03:label-02-dev-04:port25 lldp 100",
			"dev-03:label-02-dev-04:port26 lldp 100",
		}
		if !slices.Equal(got, want) {
			t.Errorf("order %v links:\n got %q\nwant %q\nnotes %v", order, got, want, r.Notes)
		}
		// The trunks to switches no source reads are known by their port.
		var unresolved []string
		for _, u := range r.Unresolved {
			unresolved = append(unresolved, r.Device(u.DeviceID).Name+" "+u.Port)
		}
		slices.Sort(unresolved)
		if want := []string{"dev-01 port24", "dev-03 port27", "dev-04 port27", "dev-04 port28", "dev-04 port29"}; !slices.Equal(unresolved, want) {
			t.Errorf("unresolved %q, want %q", unresolved, want)
		}
	}
}

// lagSwitch is a switch with ports p1…pn in the bond "lag", heard and hearing on it.
func lagSwitch(name string, m int, ports ...string) *sb {
	b := snap(name, "snmp").dev(model.Device{Key: "s", Name: name, Kind: model.KindSwitch, ChassisID: mac(m), MACs: []string{mac(m)}}).
		port("s", "lag", "", kind(model.IfBond))
	for _, p := range ports {
		b.port("s", p, "", kind(model.IfEthernet), bond("lag"))
	}
	return b
}

func TestLLDPOnBonds(t *testing.T) {
	const a, b = 1, 2
	for _, tc := range []struct {
		name string
		in   func() []*sb
		want []string
	}{
		{"both ends on a bond of two: each cable once, with the port one side names", func() []*sb {
			return []*sb{
				lagSwitch("sw-a", a, "p1", "p2").lldp("s", "lag", mac(b), "q1").lldp("s", "lag", mac(b), "q2"),
				lagSwitch("sw-b", b, "q1", "q2").lldp("s", "lag", mac(a), "p1").lldp("s", "lag", mac(a), "p2"),
			}
		}, []string{"sw-a:lag-sw-b:q1 lldp 100", "sw-a:lag-sw-b:q2 lldp 100"}},
		{"one side misses a cable: the side that has them all counts", func() []*sb {
			return []*sb{
				lagSwitch("sw-a", a, "p1", "p2").lldp("s", "lag", mac(b), "q2"),
				lagSwitch("sw-b", b, "q1", "q2").lldp("s", "lag", mac(a), "p1").lldp("s", "lag", mac(a), "p2"),
			}
		}, []string{"sw-a:p1-sw-b:lag lldp 100", "sw-a:p2-sw-b:lag lldp 100"}},
		{"one cable left: both ports are known", func() []*sb {
			return []*sb{
				lagSwitch("sw-a", a, "p1", "p2").lldp("s", "lag", mac(b), "q2"),
				lagSwitch("sw-b", b, "q1", "q2").lldp("s", "lag", mac(a), "p1"),
			}
		}, []string{"sw-a:p1-sw-b:q2 lldp 100"}},
		{"the other end reports its ports: they say which is which, crossed too", func() []*sb {
			return []*sb{
				lagSwitch("sw-a", a, "p1", "p2").lldp("s", "lag", mac(b), "q1").lldp("s", "lag", mac(b), "q2"),
				lagSwitch("sw-b", b, "q1", "q2").lldp("s", "q1", mac(a), "p2").lldp("s", "q2", mac(a), "p1"),
			}
		}, []string{"sw-a:p1-sw-b:q2 lldp 100", "sw-a:p2-sw-b:q1 lldp 100"}},
		{"only one end reports, on its bond", func() []*sb {
			return []*sb{
				lagSwitch("sw-a", a, "p1", "p2").lldp("s", "lag", mac(b), "q1").lldp("s", "lag", mac(b), "q2"),
				lagSwitch("sw-b", b, "q1", "q2"),
			}
		}, []string{"sw-a:lag-sw-b:q1 lldp 80", "sw-a:lag-sw-b:q2 lldp 80"}},
		{"a bond of one is its port", func() []*sb {
			return []*sb{
				lagSwitch("sw-a", a, "p1").lldp("s", "lag", mac(b), "q1"),
				lagSwitch("sw-b", b, "q1").lldp("s", "lag", mac(a), "p1"),
			}
		}, []string{"sw-a:p1-sw-b:q1 lldp 100"}},
		{"the other end names each port, and this one can't place what it hears: no cable more for it", func() []*sb {
			return []*sb{
				lagSwitch("sw-a", a, "p1", "p2").lldp("s", "lag", mac(b), "?1").lldp("s", "lag", mac(b), "?2"),
				lagSwitch("sw-b", b, "q1", "q2").lldp("s", "q1", mac(a), "p1").lldp("s", "q2", mac(a), "p2"),
			}
		}, []string{"sw-a:p1-sw-b:q1 lldp 80", "sw-a:p2-sw-b:q2 lldp 80"}},
		{"a neighbour that also announces a bridge has no cable more for it", func() []*sb {
			return []*sb{
				lagSwitch("sw-a", a, "p1", "p2").lldp("s", "lag", mac(b), "br0").lldp("s", "lag", mac(b), "q1").lldp("s", "lag", mac(b), "q2"),
				lagSwitch("sw-b", b, "q1", "q2").port("s", "br0", "", kind(model.IfBridge)),
			}
		}, []string{"sw-a:lag-sw-b:q1 lldp 80", "sw-a:lag-sw-b:q2 lldp 80"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range 2 {
				in := tc.in()
				wantLinks(t, run(t, in...), tc.want...)
				slices.Reverse(in)
				wantLinks(t, run(t, in...), tc.want...)
			}
		})
	}
}

// Two aggregates between the same switches: a cable never lands in the other one.
func TestLLDPOnTwoBondsBetweenTheSameSwitches(t *testing.T) {
	sw := func(name string, m, peer int, own, far string) *sb {
		b := snap(name, "snmp").dev(model.Device{Key: "s", Name: name, Kind: model.KindSwitch, MACs: []string{mac(m)}})
		for _, l := range []string{"1", "2"} {
			b.port("s", "lag"+l, "", kind(model.IfBond))
			for _, n := range []string{"a", "b"} {
				b.port("s", own+l+n, "", kind(model.IfEthernet), bond("lag"+l)).lldp("s", "lag"+l, mac(peer), far+l+n)
			}
		}
		return b
	}
	r := run(t, sw("sw-a", 1, 2, "p", "q"), sw("sw-b", 2, 1, "q", "p"))
	wantLinks(t, r, "sw-a:lag1-sw-b:q1a lldp 100", "sw-a:lag1-sw-b:q1b lldp 100", "sw-a:lag2-sw-b:q2a lldp 100", "sw-a:lag2-sw-b:q2b lldp 100")
	for _, l := range r.Links {
		if l.B.Bond != l.A.Interface {
			t.Errorf("%s in %s is linked to %s", l.B.Interface, l.B.Bond, l.A.Interface)
		}
		if len(l.Evidence) != 2 || !strings.Contains(l.Evidence[1], "isn't known") {
			t.Errorf("evidence %q should have both ends, and say what isn't known", l.Evidence)
		}
	}
}

// A cable added by hand says which port it is in: it takes the place of the one
// that LLDP only knows by its bond. In a bond of two, that leaves one port for the other.
func TestManualCableInABond(t *testing.T) {
	bonded := func(name string, m, far int, mine, theirs []string) *collector.Snapshot {
		b := lagSwitch(name, m, mine...)
		for _, p := range theirs {
			b.lldp("s", "lag", mac(far), p)
		}
		return b.s
	}
	byHand := func(pairs ...[2]string) *Manual {
		m := &Manual{CorrelateIDs: map[string]string{"A": "sw-a/s", "B": "sw-b/s"}}
		for _, p := range pairs {
			m.Links = append(m.Links, model.Link{A: model.Endpoint{DeviceID: "A", Interface: p[0]}, B: model.Endpoint{DeviceID: "B", Interface: p[1]}})
		}
		return m
	}
	for _, tc := range []struct {
		name string
		p, q []string
		man  *Manual
		want []string
	}{
		{"one of two", []string{"p1", "p2"}, []string{"q1", "q2"}, byHand([2]string{"p1", "q2"}),
			[]string{"sw-a:p1-sw-b:q2 manual 100", "sw-a:p2-sw-b:q1 lldp 100"}},
		{"one of three: two ports are left for two cables", []string{"p1", "p2", "p3"}, []string{"q1", "q2", "q3"}, byHand([2]string{"p1", "q2"}),
			[]string{"sw-a:lag-sw-b:q1 lldp 100", "sw-a:lag-sw-b:q3 lldp 100", "sw-a:p1-sw-b:q2 manual 100"}},
		{"two of three", []string{"p1", "p2", "p3"}, []string{"q1", "q2", "q3"}, byHand([2]string{"p1", "q2"}, [2]string{"p3", "q3"}),
			[]string{"sw-a:p1-sw-b:q2 manual 100", "sw-a:p2-sw-b:q1 lldp 100", "sw-a:p3-sw-b:q3 manual 100"}},
	} {
		for _, swap := range []bool{false, true} { // whichever side names the cables
			a, b := bonded("sw-a", 1, 2, tc.p, tc.q), bonded("sw-b", 2, 1, tc.q, tc.p)
			snaps := []*collector.Snapshot{a, b}
			if swap {
				snaps = []*collector.Snapshot{b, a}
			}
			r := CorrelateWith(snaps, tc.man)
			got := linkStr(r)
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("%s (swapped: %v) links:\n got %q\nwant %q\nnotes %v", tc.name, swap, got, tc.want, r.Notes)
			}
		}
	}
}

// A neighbour nobody knows on a bond of one, whose MAC table is on the bond: that
// is a switch that speaks LLDP, not a possible unmanaged one.
func TestUnknownNeighbourOnABondOfOneIsNoSuggestion(t *testing.T) {
	r := run(t, lagSwitch("sw-a", 1, "p1").lldp("s", "lag", mac(9), "q1").fdb("s", "lag", mac(0x21), mac(0x22), mac(0x23)))
	if len(r.Suggestions) != 0 {
		t.Errorf("suggested %+v", r.Suggestions)
	}
}

// A neighbour that gives its chassis' MAC for its port, as a UniFi gateway passes it on for
// a FortiSwitch: with the MAC on an interface that is no socket, the port isn't known.
func TestPortNamedByTheChassisMAC(t *testing.T) {
	for _, tc := range []struct {
		name string
		b    *sb
		want string
	}{
		{"on the switch's own address", lagSwitch("sw-b", 2, "q1", "q2").port("s", "internal", mac(2), kind(model.IfVirtual)), "gw:p1-sw-b:? lldp 80"},
		{"on a socket", lagSwitch("sw-b", 2, "q1", "q2").port("s", "nic", mac(2)), "gw:p1-sw-b:nic lldp 80"},
		{"only one socket: it is that one", snap("sw-b", "snmp").dev(model.Device{Key: "s", Name: "sw-b", ChassisID: mac(2), MACs: []string{mac(2)}}).
			port("s", "q1", "").port("s", "internal", mac(2), kind(model.IfVirtual)), "gw:p1-sw-b:q1 lldp 80"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gw := snap("gw", "unifi").dev(model.Device{Key: "s", Name: "gw", Kind: model.KindRouter, MACs: []string{mac(1)}}).
				port("s", "p1", "").lldp("s", "p1", mac(2), mac(2))
			wantLinks(t, run(t, gw, tc.b), tc.want)
		})
	}
}
