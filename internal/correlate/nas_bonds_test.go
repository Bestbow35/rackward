package correlate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestNASBondLinks(t *testing.T) {
	pair := func() (*sb, *sb) {
		gig := func(i *model.Interface) { i.SpeedMbps = 1000 }
		sw := snap("net", "unifi").dev(model.Device{Key: "s", Name: "sw", Kind: model.KindRouter}).
			port("s", "LAG 1", "", kind(model.IfBond)).
			port("s", "Port 1", "", bond("LAG 1"), gig).port("s", "Port 2", "", bond("LAG 1"), gig).
			dev(model.Device{Key: "a", Kind: model.KindClient, Observed: true}).port("a", "", mac(1)).
			dev(model.Device{Key: "b", Name: "client", Kind: model.KindClient, Observed: true}).port("b", "", mac(2)).
			fdb("s", "Port 1", mac(1))
		nas := snap("dsm", "synology").dev(model.Device{Key: "n", Name: "nas", Kind: model.KindNAS, Serial: "NAS-A"}).
			port("n", "ovs_bond0", mac(1), kind(model.IfBond), func(i *model.Interface) { i.SpeedMbps = 2000 }).
			port("n", "eth0", "", bond("ovs_bond0"), gig).port("n", "eth1", "", bond("ovs_bond0"), gig)
		return sw, nas
	}
	sw, nas := pair()
	for _, r := range []*Result{run(t, sw, nas), run(t, nas, sw)} {
		wantLinks(t, r, "sw:LAG 1-nas:ovs_bond0 fdb 50")
		if c := r.Device("net/b"); len(r.Devices) != 3 || c == nil || !c.Observed {
			t.Fatalf("unconfirmed client lost: %+v", r.Devices)
		}
	}
	t.Run("another client keeps its own link", func(t *testing.T) {
		s, n := pair()
		s.fdb("s", "Port 2", mac(2))
		wantLinks(t, run(t, s, n), "sw:Port 1-nas:ovs_bond0 fdb 50", "sw:Port 2-client:? fdb 50")
	})
	t.Run("a second NAS claims the same address", func(t *testing.T) {
		s, n := pair()
		other := snap("other", "synology").dev(model.Device{Key: "m", Kind: model.KindNAS, Serial: "NAS-B"}).
			port("m", "bond2", mac(1), kind(model.IfBond))
		for _, inputs := range [][]*collector.Snapshot{{s.s, n.s, other.s}, {other.s, n.s, s.s}} {
			r := Correlate(inputs)
			if len(Duplicates(r)) == 0 {
				t.Fatal("expected conflicting MACs")
			}
			for _, l := range r.Links {
				if l.A.Interface == "LAG 1" || l.B.Interface == "LAG 1" {
					t.Fatalf("ambiguous owner: %+v", l)
				}
			}
		}
	})
	for name, change := range map[string]func(*sb, *sb){
		"switch port down": func(s, n *sb) { s.s.Interfaces[2].OperUp = false },
		"NAS port down":    func(s, n *sb) { n.s.Interfaces[2].OperUp = false },
		"speed mismatch":   func(s, n *sb) { n.s.Interfaces[2].SpeedMbps = 100 },
		"missing LAG":      func(s, n *sb) { s.s.Interfaces = s.s.Interfaces[1:] },
		"duplicate MAC":    func(s, n *sb) { s.fdb("s", "Port 3", mac(1)) },
		"unknown MAC":      func(s, n *sb) { s.fdb("s", "Port 2", mac(3)) },
		"infrastructure":   func(s, n *sb) { s.s.Devices[2].Kind = model.KindAP; s.fdb("s", "Port 2", mac(2)) },
		"wrong total":      func(s, n *sb) { n.s.Interfaces[0].SpeedMbps = 1000 },
		"missing member":   func(s, n *sb) { n.s.Interfaces = n.s.Interfaces[:2] },
		"missing speed":    func(s, n *sb) { s.s.Interfaces[2].SpeedMbps = 0 },
		"other switch":     func(s, n *sb) { s.s.Interfaces[0].Source = "other" },
		"switch partner":   func(s, n *sb) { s.s.Interfaces[0].LACPPartner = mac(9) },
		"NAS partner":      func(s, n *sb) { n.s.Interfaces[0].LACPPartner = mac(9) },
		"another switch has LLDP": func(s, n *sb) {
			s.dev(model.Device{Key: "s2", Name: "sw2", Kind: model.KindSwitch}).
				port("s2", "p1", "").lldp("s2", "p1", mac(1), "eth1")
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, n := pair()
			change(s, n)
			for _, l := range run(t, s, n).Links {
				if l.A.Interface == "LAG 1" || l.B.Interface == "LAG 1" {
					t.Errorf("unjustified aggregate link: %+v", l)
				}
			}
		})
	}

	sw.fdb("s", "Port 2", mac(2))
	in := []*collector.Snapshot{sw.s, nas.s}
	m := &Manual{NASPorts: map[string]NASPorts{"dsm/n": {Serial: "NAS-A", Ports: []model.NASPort{{MAC: mac(1), Port: 1}}}}}
	r := CorrelateWith(in, m)
	if p := r.Interface("dsm/n", "eth0"); p == nil || p.MAC != mac(1) || p.Source != model.SourceNASPort {
		t.Fatalf("confirmed member lost: %+v", p)
	}
	wantLinks(t, r, "sw:Port 1-nas:ovs_bond0 fdb 50", "sw:Port 2-client:? fdb 50")
	m = manualSet(nil, nil, model.Link{A: model.Endpoint{DeviceID: "s", Interface: "Port 1"}, B: model.Endpoint{DeviceID: "n", Interface: "eth1"}})
	m.CorrelateIDs["s"], m.CorrelateIDs["n"] = "net/s", "dsm/n"
	wantLinks(t, CorrelateWith(in, m), "sw:Port 1-nas:eth1 manual 100", "sw:Port 2-client:? fdb 50")
	sw.lldp("s", "Port 1", mac(1), "eth1")
	wantLinks(t, run(t, sw, nas), "sw:Port 1-nas:eth1 lldp 80", "sw:Port 2-client:? fdb 50")
}
