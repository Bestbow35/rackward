package correlate

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A switch without a MAC table (TP-Link Easy Smart, decision 0171): only the
// tables of the switches around it say where it is.
func easySmart(key, name string, m int) *sb {
	b := snap(key, "tplink_easysmart")
	b.s.NoMACTable, b.s.Gateway = true, "10.0.0.1"
	return b.dev(model.Device{Key: "self", Name: name, MACs: []string{mac(m)}}).
		port("self", "Port1", "", kind(model.IfRJ45)).port("self", "Port3", "", kind(model.IfRJ45))
}

func clients(names ...string) *sb {
	b := snap("ctl", "unifi")
	for i, n := range names {
		b.dev(model.Device{Key: n, Kind: model.KindClient, Name: n, Observed: true}).port(n, "", mac(0x41+i))
	}
	return b
}

func core(ports ...string) *sb {
	b := snap("sw", "swos").dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}})
	for _, p := range ports {
		b.port("s", p, "")
	}
	return b
}

func TestSwitchWithoutMACTable(t *testing.T) {
	r := run(t, core("Port5", "Port6").fdb("s", "Port5", mac(8), mac(0x41), mac(0x42)).fdb("s", "Port6", mac(0x43)),
		easySmart("es", "wall", 8), clients("pc", "tv", "nas"))
	wantLinks(t, r, "sw-core:Port5-wall:? fdb 50", "sw-core:Port6-nas:? fdb 50", "wall:?-pc:? fdb 50", "wall:?-tv:? fdb 50")
	if len(r.Suggestions) != 0 {
		t.Errorf("suggestions = %+v", r.Suggestions)
	}
	// Nothing else behind it: one link, once.
	r = run(t, core("Port5").fdb("s", "Port5", mac(8)), easySmart("es", "wall", 8))
	wantLinks(t, r, "sw-core:Port5-wall:? fdb 50")
	if n := len(r.Links[0].Evidence); n != 1 {
		t.Errorf("evidence = %q", r.Links[0].Evidence)
	}
}

// What can't be told apart isn't guessed.
func TestSwitchWithoutMACTableUnclear(t *testing.T) {
	// Two of them behind one port: which is behind which?
	wantLinks(t, run(t, core("Port5").fdb("s", "Port5", mac(8), mac(9), mac(0x41)), easySmart("a", "wall", 8), easySmart("b", "attic", 9), clients("pc")))
	// An access point beside it: its Wi-Fi clients are in the same table.
	ap := snap("ap", "unifi").dev(model.Device{Key: "ap", Kind: model.KindAP, Name: "ap", MACs: []string{mac(7)}})
	wantLinks(t, run(t, core("Port5").fdb("s", "Port5", mac(8), mac(7), mac(0x41)), easySmart("es", "wall", 8), ap, clients("pc")))
	// Seen on a port of two switches whose own link nobody reports.
	other := snap("b", "snmp").dev(model.Device{Key: "B", Name: "sw-b", MACs: []string{mac(2)}}).port("B", "2", "").fdb("B", "2", mac(8), mac(0x42))
	wantLinks(t, run(t, core("Port5").fdb("s", "Port5", mac(8), mac(0x41)), other, easySmart("es", "wall", 8), clients("pc", "tv")))
}

// The switch that has it on a port of its own wins from one that sees it
// through that switch.
func TestSwitchWithoutMACTableBehindASecondSwitch(t *testing.T) {
	b := snap("b", "snmp").dev(model.Device{Key: "B", Name: "sw-b", MACs: []string{mac(2)}}).port("B", "9", "").port("B", "2", "").
		fdb("B", "9", mac(1)).fdb("B", "2", mac(8), mac(0x41))
	wantLinks(t, run(t, core("Port5").fdb("s", "Port5", mac(2), mac(8), mac(0x41)), b, easySmart("es", "wall", 8), clients("pc")),
		"sw-b:2-wall:? fdb 50", "sw-b:9-sw-core:Port5 fdb 50", "wall:?-pc:? fdb 50")
}

func TestSwitchWithoutMACTableCabledByHand(t *testing.T) {
	c := core("Port5", "Port6").fdb("s", "Port5", mac(8), mac(0x41), mac(0x42))
	snaps := []*collector.Snapshot{c.s, easySmart("es", "wall", 8).s, clients("pc", "tv").s}
	link := func(a, ap, b, bp string) model.Link {
		return model.Link{A: model.Endpoint{DeviceID: a, Interface: ap}, B: model.Endpoint{DeviceID: b, Interface: bp}, Source: model.LinkManual}
	}
	with := func(links ...model.Link) *Result {
		man := manualSet(nil, nil, links...)
		for id, to := range map[string]string{"core": "sw/s", "wall": "es/self", "pc": "ctl/pc"} {
			man.CorrelateIDs[id] = to
		}
		return CorrelateWith(snaps, man)
	}
	// The uplink by hand gives the port; what is behind it stays.
	wantLinks(t, with(link("core", "Port5", "wall", "Port1")), "sw-core:Port5-wall:Port1 manual 100", "wall:?-pc:? fdb 50", "wall:?-tv:? fdb 50")
	// A device by hand gets its port, and isn't there twice.
	wantLinks(t, with(link("wall", "Port3", "pc", "")), "sw-core:Port5-wall:? fdb 50", "wall:?-tv:? fdb 50", "wall:Port3-pc:? manual 100")
	// Both, the uplink without the core's port.
	wantLinks(t, with(link("core", "", "wall", "Port1"), link("wall", "Port3", "pc", "")),
		"sw-core:?-wall:Port1 manual 100", "wall:?-tv:? fdb 50", "wall:Port3-pc:? manual 100")
	// By hand, a device nobody knows doesn't matter: the cable is certain.
	c.fdb("s", "Port5", mac(0x7777))
	wantLinks(t, with(link("core", "Port5", "wall", "Port1")), "sw-core:Port5-wall:Port1 manual 100", "wall:?-pc:? fdb 50", "wall:?-tv:? fdb 50")
	// Someone says another port leads there: believed over the table.
	wantLinks(t, with(link("core", "Port6", "wall", "Port1")), "sw-core:Port6-wall:Port1 manual 100")
	// Also when wall is alone in it.
	snaps[0] = core("Port5", "Port6").fdb("s", "Port5", mac(8)).s
	wantLinks(t, with(link("core", "Port6", "wall", "Port1")), "sw-core:Port6-wall:Port1 manual 100")
}

// What may be a switch or router in between isn't ignored.
func TestSwitchWithoutMACTableSomethingBetween(t *testing.T) {
	held := func() *sb { return core("Port5").fdb("s", "Port5", mac(8), mac(0x41), mac(0x42)) }
	r := run(t, held().fdb("s", "Port5", mac(0x7777)), easySmart("es", "wall", 8), clients("pc", "tv"))
	wantLinks(t, r)
	if n := strings.Join(r.Notes, "\n"); !strings.Contains(n, "wall: not linked: sw-core Port5 also holds 1 unknown MACs") {
		t.Errorf("notes = %q", n)
	}
	// The router, known only as a client: it has the gateway's address.
	wantLinks(t, run(t, held(), easySmart("es", "wall", 8), clients("pc", "isp").addr("isp", "10.0.0.1")))
	// A switch whose own table couldn't be read this time isn't such a switch.
	es := easySmart("es", "wall", 8)
	es.s.NoMACTable = false
	wantLinks(t, run(t, held(), es, clients("pc", "tv")))
}

// Another switch's table decides which side of it the switch is on.
func TestSwitchWithoutMACTableWrongSide(t *testing.T) {
	ap := snap("ap", "unifi").dev(model.Device{Key: "ap", Kind: model.KindAP, Name: "ap", MACs: []string{mac(7)}})
	// core: sw-b on 5, wall and an AP on 6, pc on 7. sw-b forgot core's own MAC.
	b := func(m ...string) *sb {
		return snap("b", "snmp").dev(model.Device{Key: "B", Name: "sw-b", MACs: []string{mac(2)}}).port("B", "9", "").fdb("B", "9", m...)
	}
	c := func(p5 ...string) *sb {
		return core("Port5", "Port6", "Port7").fdb("s", "Port5", p5...).fdb("s", "Port6", mac(8), mac(7)).fdb("s", "Port7", mac(0x41))
	}
	wantLinks(t, run(t, c(mac(2)), b(mac(8), mac(0x41)), ap, easySmart("es", "wall", 8), clients("pc")), "sw-core:Port7-pc:? fdb 50")
	// core forgot sw-b as well: still nothing says wall is next to it.
	wantLinks(t, run(t, c(), b(mac(8), mac(0x41)), ap, easySmart("es", "wall", 8), clients("pc")), "sw-core:Port7-pc:? fdb 50")
	// On a port of its own on two switches: neither.
	wantLinks(t, run(t, core("Port5").fdb("s", "Port5", mac(8)), b(mac(8)), easySmart("es", "wall", 8)))
	// core forgot sw-b, but LLDP says it is on Port5.
	wantLinks(t, run(t, core("Port5").fdb("s", "Port5", mac(8), mac(0x41)).lldp("s", "Port5", mac(2), "1"),
		b(mac(8), mac(0x41)).port("B", "1", ""), easySmart("es", "wall", 8), clients("pc")),
		"sw-b:1-sw-core:Port5 lldp 80", "sw-b:9-wall:? fdb 50", "wall:?-pc:? fdb 50")
	// A device linked to a port of its own isn't behind wall as well.
	wantLinks(t, run(t, core("Port5", "Port7").fdb("s", "Port5", mac(8), mac(0x41)).fdb("s", "Port7", mac(0x41)), easySmart("es", "wall", 8), clients("pc")),
		"sw-core:Port5-wall:? fdb 50", "sw-core:Port7-pc:? fdb 50")
}
