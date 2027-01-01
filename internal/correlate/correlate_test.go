package correlate

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/all"
	"github.com/Bestbow35/rackward/internal/model"
)

// --- tiny snapshot builder ---

type sb struct{ s *collector.Snapshot }

func snap(name, kind string) *sb { return &sb{collector.NewSnapshot(name, kind)} }

func (b *sb) dev(d model.Device) *sb {
	if d.Source == "" {
		d.Source = b.s.Kind
	}
	if d.Kind == "" {
		d.Kind = model.KindSwitch
	}
	if d.IsGuest() {
		b.s.Guests = append(b.s.Guests, d)
	} else {
		b.s.Devices = append(b.s.Devices, d)
	}
	return b
}

func (b *sb) port(dev, name, mac string, mods ...func(*model.Interface)) *sb {
	i := model.Interface{DeviceKey: dev, Name: name, MAC: mac, Kind: model.IfSFPPlus, OperUp: true, Source: b.s.Kind}
	for _, m := range mods {
		m(&i)
	}
	b.s.Interfaces = append(b.s.Interfaces, i)
	return b
}

func (b *sb) lldp(dev, local, chassis, port string) *sb {
	b.s.Neighbors = append(b.s.Neighbors, model.Neighbor{DeviceKey: dev, LocalPort: local, Protocol: "lldp", ChassisID: chassis, PortID: port, Source: b.s.Kind})
	return b
}

func (b *sb) fdb(dev, port string, macs ...string) *sb {
	for _, m := range macs {
		b.s.FDB = append(b.s.FDB, model.FDBEntry{DeviceKey: dev, Port: port, MAC: m, Source: b.s.Kind})
	}
	return b
}

func (b *sb) addr(dev, ip string) *sb {
	b.s.Addresses = append(b.s.Addresses, model.Address{DeviceKey: dev, IP: ip, Source: b.s.Kind})
	return b
}

func mac(n int) string { return fmt.Sprintf("02:00:00:00:%02x:%02x", n>>8, n&0xff) }

func bond(name string) func(*model.Interface) {
	return func(i *model.Interface) { i.BondParent = name }
}
func kind(k model.InterfaceKind) func(*model.Interface) {
	return func(i *model.Interface) { i.Kind = k }
}
func partner(m string) func(*model.Interface) {
	return func(i *model.Interface) { i.LACPPartner = m }
}

func run(t *testing.T, bs ...*sb) *Result {
	t.Helper()
	var snaps []*collector.Snapshot
	for _, b := range bs {
		snaps = append(snaps, b.s)
	}
	r := Correlate(snaps)
	if d := Duplicates(r); len(d) > 0 {
		t.Errorf("duplicates: %v", d)
	}
	return r
}

// linkStr renders links as "devA:portA-devB:portB src conf" with names.
func linkStr(r *Result) []string {
	var out []string
	for _, l := range r.Links {
		n := func(e model.Endpoint) string {
			p := e.Interface
			if p == "" {
				p = "?"
			}
			return r.Device(e.DeviceID).Name + ":" + p
		}
		out = append(out, fmt.Sprintf("%s-%s %s %d", n(l.A), n(l.B), l.Source, l.Confidence))
	}
	return out
}

func wantLinks(t *testing.T, r *Result, want ...string) {
	t.Helper()
	got := linkStr(r)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("links:\n got %q\nwant %q\nnotes %v", got, want, r.Notes)
	}
}

// --- identity ---

func TestMergeByMACAcrossSources(t *testing.T) {
	ctl := snap("ctl", "unifi").
		dev(model.Device{Key: "c1", Kind: model.KindClient, Name: "alias-from-controller", Observed: true}).
		port("c1", "", mac(1))
	hv := snap("hv", "proxmox").
		dev(model.Device{Key: "n1", Kind: model.KindServer, Name: "pve-01"}).
		port("n1", "eno1", mac(1))
	r := run(t, ctl, hv)
	if len(r.Devices) != 1 {
		t.Fatalf("devices = %d", len(r.Devices))
	}
	d := r.Devices[0]
	if d.Name != "pve-01" || d.Kind != model.KindServer || d.Observed || len(d.Sources) != 2 {
		t.Errorf("self-reported fields must win over a client observation: %+v", d)
	}
}

// Every Junos EX switch has the same MAC on its internal bme0 interface. Two
// switches sharing only that are still two switches.
func TestJunosInternalMACDoesNotMergeSwitches(t *testing.T) {
	const bme0 = "00:0b:ca:fe:00:00"
	a := snap("sw1", "snmp").dev(model.Device{Key: "a", Name: "sw-1"}).port("a", "bme0", bme0).port("a", "ge-0/0/0", mac(1))
	b := snap("sw2", "snmp").dev(model.Device{Key: "b", Name: "sw-2"}).port("b", "bme0", bme0).port("b", "ge-0/0/0", mac(2))
	r := run(t, a, b)
	if len(r.Devices) != 2 {
		t.Fatalf("got %d devices, want 2: %v", len(r.Devices), r.Notes)
	}
}

// Any shared MAC, not only the ones UsableMAC knows: two devices that each
// announce a different LLDP chassis ID stay two, and the refusal is noted.
func TestDifferentChassisIDsVetoSharedMAC(t *testing.T) {
	shared := mac(99) // a vendor's internal MAC nobody has listed yet
	a := snap("sw1", "snmp").dev(model.Device{Key: "a", Name: "sw-1", ChassisID: mac(1)}).port("a", "int0", shared)
	b := snap("sw2", "snmp").dev(model.Device{Key: "b", Name: "sw-2", ChassisID: mac(2)}).port("b", "int0", shared)
	r := run(t, a, b)
	if len(r.Devices) != 2 {
		t.Fatalf("got %d devices, want 2", len(r.Devices))
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "different LLDP chassis IDs") {
		t.Errorf("no note for the refused merge: %v", r.Notes)
	}

	// The same chassis from two sources is one device; so is a shared serial
	// (a stronger identity than LLDP); and an observed record's chassis is
	// another device's view, not its own.
	for name, b := range map[string]*sb{
		"same chassis": snap("sw2", "unifi").dev(model.Device{Key: "b", ChassisID: mac(1)}).port("b", "int0", shared),
		"same serial": snap("sw2", "unifi").dev(model.Device{Key: "b", ChassisID: mac(2), Serial: "SN-1"}).
			port("b", "int0", shared),
		"observed": snap("sw2", "unifi").dev(model.Device{Key: "b", ChassisID: mac(2), Observed: true}).
			port("b", "int0", shared),
	} {
		a := snap("sw1", "snmp").dev(model.Device{Key: "a", ChassisID: mac(1), Serial: "SN-1"}).port("a", "int0", shared)
		if name != "same serial" {
			a.s.Devices[0].Serial = ""
		}
		if r := run(t, a, b); len(r.Devices) != 1 {
			t.Errorf("%s: got %d devices, want 1: %v", name, len(r.Devices), r.Notes)
		}
	}
}

func TestSystemSerialHints(t *testing.T) {
	controller := func(name, sn string) *sb {
		b := snap(name, "redfish").dev(model.Device{Key: "system", Kind: model.KindServer})
		b.s.SerialHints = map[string]string{"system": sn}
		return b
	}
	host := func(sn string) *sb {
		return snap("nas", "truenas").dev(model.Device{Key: "host", Kind: model.KindNAS, Serial: sn})
	}

	// A Dell board serial and the service tag differ (decision 0036).
	// Even a different NAS with that board serial mustn't take the iDRAC.
	bmc := controller("idrac", "SN-BOARD").port("system", "nic", mac(1))
	nas := host("SN-TAG").port("host", "eth0", mac(1))
	other := snap("other", "unraid").dev(model.Device{Key: "other", Kind: model.KindNAS, Serial: "SN-BOARD"})
	r := run(t, bmc, nas, other)
	if d := r.Device("idrac/system"); len(r.Devices) != 2 || d == nil || d.Serial != "SN-TAG" || !slices.Equal(d.Sources, []string{"idrac", "nas"}) {
		t.Errorf("MAC match changed: %+v", r.Devices)
	}

	for _, sn := range []string{"", "0", "Default string", "To Be Filled By O.E.M.", "unknown", "Not specified",
		"00000000", "xxxxxxxx", "Not available", "123456789"} {
		if got := run(t, controller("ilo", sn), host(sn)); len(got.Devices) != 2 {
			t.Errorf("joined by placeholder %q", sn)
		}
	}
	a, b := controller("a", "SN-FAKE"), controller("b", "sn-fake")
	if got := run(t, a, b, host("SN-FAKE")); len(got.Devices) != 3 {
		t.Errorf("ambiguous controllers: %+v", got.Devices)
	}
	two := host("SN-FAKE").dev(model.Device{Key: "second", Kind: model.KindNAS, Serial: "SN-FAKE"})
	// Deliberately duplicated serials in one source: don't use run's uniqueness check.
	if got := Correlate([]*collector.Snapshot{a.s, two.s}); len(got.Devices) != 3 {
		t.Errorf("ambiguous hosts: %+v", got.Devices)
	}
	// A second view of the OS alone doesn't count as another physical host.
	os := snap("node", "node_exporter").dev(model.Device{Key: "node", Kind: model.KindServer,
		MayBeGuest: true, Yields: true, MgmtIP: "10.0.0.10"})
	if got := run(t, a, host("SN-FAKE").addr("host", "10.0.0.10"), os); len(got.Devices) != 1 {
		t.Errorf("host with node_exporter: %+v", got.Devices)
	}
}

func TestMergeBySerialAndIP(t *testing.T) {
	a := snap("a", "swos").dev(model.Device{Key: "s", Serial: "SN-1", MACs: []string{mac(1)}})
	b := snap("b", "snmp").dev(model.Device{Key: "s", Serial: "sn-1", MACs: []string{mac(2)}})
	c := snap("c", "unifi").dev(model.Device{Key: "x", Kind: model.KindClient, Observed: true, MgmtIP: "10.0.0.7"})
	d := snap("d", "proxmox").dev(model.Device{Key: "y", Kind: model.KindServer}).addr("y", "10.0.0.7")
	if r := run(t, a, b, c, d); len(r.Devices) != 2 {
		t.Errorf("want 2 devices (serial merge, mgmt-IP merge), got %d", len(r.Devices))
	}
}

func TestMergeVetoes(t *testing.T) {
	// Same source → never merged, even with a shared MAC.
	same := snap("a", "unifi").
		dev(model.Device{Key: "1", MACs: []string{mac(1)}}).
		dev(model.Device{Key: "2", MACs: []string{mac(1)}})
	r := Correlate([]*collector.Snapshot{same.s})
	if len(r.Devices) != 2 || len(r.Notes) == 0 {
		t.Errorf("same-source records merged: %d devices, notes %v", len(r.Devices), r.Notes)
	}
	// Different serials → not merged.
	a := snap("a", "swos").dev(model.Device{Key: "s", Serial: "SN-1", MACs: []string{mac(3)}})
	b := snap("b", "mikrotik").dev(model.Device{Key: "s", Serial: "SN-2", MACs: []string{mac(3)}})
	if r := Correlate([]*collector.Snapshot{a.s, b.s}); len(r.Devices) != 2 {
		t.Error("devices with different serials merged")
	}
	// A guest never merges with a physical device.
	g := snap("hv", "proxmox").
		dev(model.Device{Key: "n", Kind: model.KindServer}).
		dev(model.Device{Key: "vm", GuestKind: model.GuestVM, GuestID: "100", ParentKey: "n"}).
		port("vm", "net0", mac(4), kind(model.IfVirtual))
	p := snap("sw", "mikrotik").dev(model.Device{Key: "s", MACs: []string{mac(4)}})
	if r := Correlate([]*collector.Snapshot{g.s, p.s}); len(r.Devices) != 3 {
		t.Errorf("guest merged into a physical device: %d devices", len(r.Devices))
	}
}

func TestClientMergesIntoGuest(t *testing.T) {
	hv := snap("hv", "proxmox").
		dev(model.Device{Key: "n", Kind: model.KindServer, Name: "pve-01"}).
		dev(model.Device{Key: "vm", Name: "media-vm", GuestKind: model.GuestVM, GuestID: "101", ParentKey: "n"}).
		port("vm", "net0", mac(5), kind(model.IfVirtual))
	ctl := snap("ctl", "unifi").
		dev(model.Device{Key: "c", Kind: model.KindClient, Name: "media-client", Observed: true}).port("c", "", mac(5))
	r := run(t, hv, ctl)
	if len(r.Devices) != 2 {
		t.Fatalf("devices = %d", len(r.Devices))
	}
	for _, d := range r.Devices {
		if d.Name == "media-vm" && (!d.IsGuest() || r.Device(d.ParentID).Name != "pve-01") {
			t.Errorf("guest = %+v", d)
		}
	}
}

// A controller lists each network card of a VM as a client of its own.
func TestClientsOfOneGuestMerge(t *testing.T) {
	hv := func() *sb {
		return snap("hv", "proxmox").
			dev(model.Device{Key: "n", Kind: model.KindServer}).
			dev(model.Device{Key: "vm", Name: "vm-01", GuestKind: model.GuestVM, GuestID: "100", ParentKey: "n"}).
			port("vm", "net0", mac(1), kind(model.IfVirtual)).
			port("vm", "net1", mac(2), kind(model.IfVirtual))
	}
	clients := func(macs ...string) *sb {
		b := snap("ctl", "unifi")
		for _, m := range macs {
			b.dev(model.Device{Key: m, Kind: model.KindClient, Observed: true, MACs: []string{m}})
		}
		return b
	}
	for name, order := range map[string][]*sb{
		"guest first":   {hv(), clients(mac(1), mac(2))},
		"clients first": {clients(mac(1), mac(2)), hv()},
	} {
		r := run(t, order...)
		if len(r.Devices) != 2 || len(r.Notes) != 0 {
			t.Errorf("%s: %d devices, want the host and the guest; notes %v", name, len(r.Devices), r.Notes)
		}
	}
	// Another client, and clients nobody claims, stay their own.
	if r := run(t, hv(), clients(mac(1), mac(2), mac(3))); len(r.Devices) != 3 {
		t.Errorf("%d devices, want 3", len(r.Devices))
	}
	if r := run(t, clients(mac(1), mac(2))); len(r.Devices) != 2 {
		t.Errorf("%d devices, want 2", len(r.Devices))
	}
}

// A router's ARP table (or a controller's client list) shows a guest's address
// on a MAC the guest doesn't have: two devices share the address (an IP
// conflict, or a stale entry), so they must not become one device.
func TestIPMergeNeedsAgreeingMACs(t *testing.T) {
	hv := func() *sb {
		b := snap("hv", "proxmox").
			dev(model.Device{Key: "n", Kind: model.KindServer, Name: "pve-01", MgmtIP: "10.0.0.2"}).
			dev(model.Device{Key: "vm", Name: "web-vm", GuestKind: model.GuestVM, GuestID: "101", ParentKey: "n"}).
			port("vm", "net0", mac(5), kind(model.IfVirtual)).
			port("n", "vmbr0", "", kind(model.IfVirtual)) // a bridge: no MAC from the API
		b.s.Addresses = append(b.s.Addresses,
			model.Address{DeviceKey: "vm", Interface: "net0", IP: "10.0.0.50", Source: "proxmox"},
			model.Address{DeviceKey: "n", Interface: "vmbr0", IP: "10.0.0.2", Source: "proxmox"})
		return b
	}
	arp := func(m, ip string) *sb {
		return snap("gw", "unifi").
			dev(model.Device{Key: "client:" + m, Kind: model.KindClient, Observed: true, MgmtIP: ip}).
			port("client:"+m, "", m).addr("client:"+m, ip)
	}

	// The guest's address on another MAC: two devices, both carrying it.
	r := run(t, hv(), arp(mac(9), "10.0.0.50"))
	if len(r.Devices) != 3 {
		t.Fatalf("devices = %d, want 3 (host, guest, the other device); notes %v", len(r.Devices), r.Notes)
	}
	holders := map[string]bool{}
	for _, a := range r.Addresses {
		if a.IP == "10.0.0.50" {
			holders[a.DeviceID] = true
		}
	}
	if len(holders) != 2 {
		t.Errorf("10.0.0.50 held by %d devices, want 2 (so the IP conflict shows)", len(holders))
	}
	for _, d := range r.Devices {
		if d.Name == "web-vm" && slices.Contains(d.MACs, mac(9)) {
			t.Errorf("the guest took the other device's MAC: %+v", d)
		}
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), "not merged") {
		t.Errorf("no note about the refused merge: %v", r.Notes)
	}

	// No MAC known for the interface holding the address (the host's bridge):
	// the address alone still merges, as before.
	if r := run(t, hv(), arp(mac(7), "10.0.0.2")); len(r.Devices) != 2 {
		t.Errorf("host's own address on an unknown-MAC bridge: devices = %d, want 2; notes %v", len(r.Devices), r.Notes)
	}
}

// --- LLDP ---

func TestLLDPBothEnds(t *testing.T) {
	// B reports its port ID as the port's MAC (UniFi gateways do).
	s := snap("ctl", "unifi").
		dev(model.Device{Key: "A", Name: "sw-a", ChassisID: mac(1), MACs: []string{mac(1)}}).
		dev(model.Device{Key: "B", Name: "gw-b", ChassisID: mac(2), MACs: []string{mac(2)}, Kind: model.KindRouter}).
		port("A", "Port 26", "").port("B", "Port 11", mac(0x2b)).
		lldp("A", "Port 26", mac(2), mac(0x2b)).
		lldp("B", "Port 11", mac(1), "Port 26")
	wantLinks(t, run(t, s), "gw-b:Port 11-sw-a:Port 26 lldp 100")
}

// A switch that passes LLDP on makes the access points behind it hear each
// other. Two with one port each can't be cabled together: neither would have
// a network. One on another's Wi-Fi can, and so can one with a second port.
func TestLLDPBetweenOnePortAccessPoints(t *testing.T) {
	aps := func() *sb {
		return snap("uni", "unifi").
			dev(model.Device{Key: "a", Name: "ap-a", Kind: model.KindAP, ChassisID: mac(1)}).
			dev(model.Device{Key: "b", Name: "ap-b", Kind: model.KindAP, ChassisID: mac(2)}).
			port("a", "Port 1", mac(1)).port("b", "Port 1", mac(2)).
			lldp("a", "Port 1", mac(2), "Port 1")
	}
	both := func(b *sb) *sb { return b.lldp("b", "Port 1", mac(1), "Port 1") }

	for name, b := range map[string]*sb{"both ends": both(aps()), "one end": aps()} {
		r := run(t, b)
		wantLinks(t, r)
		if !strings.Contains(strings.Join(r.Notes, "\n"), "ap-a") {
			t.Errorf("%s: no note says why: %q", name, r.Notes)
		}
	}

	mesh := both(aps()).dev(model.Device{Key: "c", Name: "ap-c", Kind: model.KindAP, ChassisID: mac(3)})
	mesh.s.WiFi = []model.WiFiAP{{DeviceKey: "c", Clients: []model.WiFiClient{{DeviceKey: "a", MAC: mac(1)}}}}
	wantLinks(t, run(t, mesh), "ap-a:Port 1-ap-b:Port 1 lldp 100")

	wantLinks(t, run(t, both(aps()).port("a", "Port 2", mac(4))), "ap-a:Port 1-ap-b:Port 1 lldp 100")
}

func TestLLDPUnresolvablePortIDPairs(t *testing.T) {
	// A sees B's chassis MAC as port ID (no port carries that MAC); B's own
	// report names A's port. Unambiguous → both ends.
	s := snap("ctl", "unifi").
		dev(model.Device{Key: "A", Name: "sw-a", MACs: []string{mac(1)}}).
		dev(model.Device{Key: "B", Name: "sw-b", MACs: []string{mac(2)}}).
		port("A", "Port 13", "").port("B", "Port 1", "").port("B", "Port 2", "").
		lldp("A", "Port 13", mac(2), mac(2)).
		lldp("B", "Port 1", mac(1), "Port 13")
	wantLinks(t, run(t, s), "sw-a:Port 13-sw-b:Port 1 lldp 100")
}

func TestLLDPOneEndAndSelfNeighbor(t *testing.T) {
	sw := snap("sw", "mikrotik").
		dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}}).
		port("s", "sfp1", mac(0x11)).
		lldp("s", "sfp1", mac(0x21), "eno1"). // a server running lldpd
		lldp("s", "sfp1", mac(1), "sfp1")     // itself (reflected)
	hv := snap("hv", "proxmox").
		dev(model.Device{Key: "n", Name: "pve-01", Kind: model.KindServer}).
		port("n", "eno1", mac(0x21), kind(model.IfEthernet))
	r := run(t, sw, hv)
	wantLinks(t, r, "sw-core:sfp1-pve-01:eno1 lldp 80")
	if !strings.Contains(strings.Join(r.Notes, "\n"), "self-neighbour") {
		t.Errorf("self-neighbour not reported: %v", r.Notes)
	}
}

func TestLLDPResolvesByMgmtIPThenName(t *testing.T) {
	sw := snap("sw", "mikrotik").
		dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}}).
		port("s", "sfp1", "").port("s", "sfp2", "")
	sw.s.Neighbors = append(sw.s.Neighbors,
		model.Neighbor{DeviceKey: "s", LocalPort: "sfp1", ChassisID: mac(0x99), PortID: "eno1", MgmtIPs: []string{"10.0.0.10"}},
		model.Neighbor{DeviceKey: "s", LocalPort: "sfp2", ChassisID: mac(0x98), PortID: "eno2", SysName: "PVE-01"})
	hv := snap("hv", "proxmox").
		dev(model.Device{Key: "n", Name: "pve-01", Kind: model.KindServer, MgmtIP: "10.0.0.10"}).
		port("n", "eno1", "", kind(model.IfEthernet)).port("n", "eno2", "", kind(model.IfEthernet))
	wantLinks(t, run(t, sw, hv), "sw-core:sfp1-pve-01:eno1 lldp 80", "sw-core:sfp2-pve-01:eno2 lldp 80")
}

// --- bonds / LACP ---

func TestLACPBondLevel(t *testing.T) {
	sw := snap("sw", "swos").
		dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}}).
		port("s", "Port13", "", bond("LAG2"), partner(mac(0x21))).
		port("s", "Port14", "", bond("LAG2"), partner(mac(0x21))).
		port("s", "LAG2", "", kind(model.IfBond)).
		fdb("s", "LAG2", mac(0x21), mac(0x31)) // host + its VM: must not add an fdb link
	hv := snap("hv", "proxmox").
		dev(model.Device{Key: "n", Name: "pve-01", Kind: model.KindServer}).
		dev(model.Device{Key: "vm", Name: "vm", GuestKind: model.GuestVM, GuestID: "1", ParentKey: "n"}).
		port("n", "eno5", mac(0x21), kind(model.IfEthernet), bond("bond0")).
		port("n", "eno6", mac(0x22), kind(model.IfEthernet), bond("bond0")).
		port("n", "bond0", "", kind(model.IfBond)).
		port("vm", "net0", mac(0x31), kind(model.IfVirtual))
	r := run(t, sw, hv)
	wantLinks(t, r, "sw-core:Port13-pve-01:bond0 lacp 60", "sw-core:Port14-pve-01:bond0 lacp 60")
	for _, l := range r.Links {
		if l.A.Bond != "LAG2" {
			t.Errorf("member link not grouped under LAG2: %+v", l)
		}
	}
}

// A router's lease names a bond member by its MAC alone. Merged with the host's own report, the port must stay in its
// bond, or the second cable has nowhere to go.
func TestLACPBondLevelWithARouterSeeingTheMember(t *testing.T) {
	sw := snap("sw", "swos").
		dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}}).
		port("s", "Port13", "", bond("LAG2"), partner(mac(0x21))).
		port("s", "Port14", "", bond("LAG2"), partner(mac(0x21))).
		port("s", "LAG2", "", kind(model.IfBond))
	hv := snap("hv", "proxmox").
		dev(model.Device{Key: "n", Name: "pve-01", Kind: model.KindServer, MgmtIP: "10.0.0.10"}).
		port("n", "eno5", mac(0x21), kind(model.IfEthernet), bond("bond0")).
		port("n", "eno6", mac(0x22), kind(model.IfEthernet), bond("bond0")).
		port("n", "bond0", "", kind(model.IfBond))
	rt := snap("rt", "openwrt").
		dev(model.Device{Key: "c", Kind: model.KindClient, MgmtIP: "10.0.0.10", Observed: true}).
		port("c", "", mac(0x21), kind(model.IfEthernet))
	for _, snaps := range [][]*collector.Snapshot{{rt.s, sw.s, hv.s}, {sw.s, hv.s, rt.s}} {
		r := Correlate(snaps)
		wantLinks(t, r, "sw-core:Port13-pve-01:bond0 lacp 60", "sw-core:Port14-pve-01:bond0 lacp 60")
	}
}

func TestLLDPMembersGroupedUnderBond(t *testing.T) {
	sw := snap("sw", "mikrotik").
		dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}}).
		port("s", "sfp13", "", bond("bond-pve"), partner(mac(0x21))).
		port("s", "sfp14", "", bond("bond-pve"), partner(mac(0x21))).
		port("s", "bond-pve", "", kind(model.IfBond)).
		lldp("s", "sfp13", mac(0x21), "eno6").
		lldp("s", "sfp14", mac(0x21), "eno5")
	hv := snap("hv", "proxmox").
		dev(model.Device{Key: "n", Name: "pve-01", Kind: model.KindServer}).
		port("n", "eno5", mac(0x21), kind(model.IfEthernet), bond("bond0")).
		port("n", "eno6", mac(0x22), kind(model.IfEthernet), bond("bond0")).
		port("n", "bond0", "", kind(model.IfBond))
	r := run(t, sw, hv)
	wantLinks(t, r, "sw-core:sfp13-pve-01:eno6 lldp 80", "sw-core:sfp14-pve-01:eno5 lldp 80")
	for _, l := range r.Links {
		if l.A.Bond != "bond-pve" || l.B.Bond != "bond0" {
			t.Errorf("bond grouping: %+v", l)
		}
		if len(l.Evidence) < 2 {
			t.Errorf("LACP evidence should be merged into the LLDP link: %v", l.Evidence)
		}
	}
}

// --- MAC tables ---

func TestFDBEndHostAndOwnMACs(t *testing.T) {
	sw := snap("sw", "swos").
		dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}}).
		port("s", "Port15", mac(0x15)).port("s", "Port16", "").port("s", "Port17", "").
		fdb("s", "Port15", mac(0x41), mac(1)).      // the PC + the switch's own MAC
		fdb("s", "Port16", mac(0x42), mac(0x7777)). // a known host + an unknown MAC
		fdb("s", "Port17", mac(0x43), mac(0x44))    // two known clients: an unmanaged switch?
	ctl := snap("ctl", "unifi").
		dev(model.Device{Key: "pc", Kind: model.KindClient, Name: "pc", Observed: true}).port("pc", "", mac(0x41)).
		dev(model.Device{Key: "h", Kind: model.KindClient, Name: "h", Observed: true}).port("h", "", mac(0x42)).
		dev(model.Device{Key: "c3", Kind: model.KindClient, Name: "c3", Observed: true}).port("c3", "", mac(0x43)).
		dev(model.Device{Key: "c4", Kind: model.KindClient, Name: "c4", Observed: true}).port("c4", "", mac(0x44))
	wantLinks(t, run(t, sw, ctl), "sw-core:Port15-pc:? fdb 50")
}

func TestFDBSwitchToSwitch(t *testing.T) {
	// A:1 — B:9 — B:2 — C:5, a host H on C. Each switch learns the others.
	a := snap("a", "swos").dev(model.Device{Key: "A", Name: "sw-a", MACs: []string{mac(1)}}).
		port("A", "1", "").fdb("A", "1", mac(2), mac(3), mac(9))
	b := snap("b", "snmp").dev(model.Device{Key: "B", Name: "sw-b", MACs: []string{mac(2)}}).
		port("B", "9", "").port("B", "2", "").
		fdb("B", "9", mac(1)).fdb("B", "2", mac(3), mac(9))
	c := snap("c", "mikrotik").dev(model.Device{Key: "C", Name: "sw-c", MACs: []string{mac(3)}}).
		port("C", "5", "").port("C", "7", "").
		fdb("C", "5", mac(1), mac(2)).fdb("C", "7", mac(9))
	h := snap("h", "proxmox").dev(model.Device{Key: "H", Name: "host", Kind: model.KindServer}).
		port("H", "eno1", mac(9), kind(model.IfEthernet))
	// Not A–C: B is behind both A:1 and C:5.
	wantLinks(t, run(t, a, b, c, h),
		"sw-a:1-sw-b:9 fdb 50", "sw-b:2-sw-c:5 fdb 50", "sw-c:7-host:eno1 fdb 50")
}

func TestNoFDBOnLLDPPort(t *testing.T) {
	s := snap("ctl", "unifi").
		dev(model.Device{Key: "A", Name: "sw-a", MACs: []string{mac(1)}}).
		dev(model.Device{Key: "B", Name: "sw-b", MACs: []string{mac(2)}}).
		port("A", "Port 1", "").port("B", "Port 2", "").
		lldp("A", "Port 1", mac(2), "Port 2").
		fdb("A", "Port 1", mac(0x50)).
		dev(model.Device{Key: "c", Kind: model.KindClient, Name: "c", Observed: true}).port("c", "", mac(0x50))
	wantLinks(t, run(t, s), "sw-a:Port 1-sw-b:Port 2 lldp 80")
}

// --- recorded lab: RouterOS variant (synthetic RouterOS + real UniFi/Proxmox) ---

func TestRouterOSVariant(t *testing.T) {
	var snaps []*collector.Snapshot
	for _, f := range []struct{ kind, dir string }{
		{"unifi", "../../testdata/unifi/unifi-os"},
		{"proxmox", "../../testdata/proxmox/9.2"},
		{"mikrotik", "../../testdata/mikrotik/synthetic-7"},
	} {
		raw, err := collector.ReadRaw(f.dir)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := collector.ParserFor(f.kind)
		s, err := p(f.kind, raw)
		if err != nil {
			t.Fatal(err)
		}
		snaps = append(snaps, s)
	}
	r := Correlate(snaps)
	if d := Duplicates(r); len(d) > 0 {
		t.Errorf("duplicates: %v", d)
	}
	var sw string
	for _, d := range r.Devices {
		if d.OS == "RouterOS" {
			sw = d.ID
			if len(d.Sources) != 2 {
				t.Errorf("RouterOS switch should merge with its UniFi client entry: %v", d.Sources)
			}
		}
	}
	got := map[string]string{}
	for _, l := range r.Links {
		if l.A.DeviceID != sw && l.B.DeviceID != sw {
			continue
		}
		local, far := l.A, l.B
		if far.DeviceID == sw {
			local, far = far, local
		}
		got[local.Interface] = fmt.Sprintf("%s:%s %s %d bond=%s/%s", r.Device(far.DeviceID).Name, far.Interface,
			l.Source, l.Confidence, local.Bond, far.Bond)
	}
	want := map[string]string{
		"sfp-sfpplus11": "dev-38: lacp 60 bond=bond-nas/",
		"sfp-sfpplus12": "dev-38: lacp 60 bond=bond-nas/",
		"sfp-sfpplus13": "dev-02:eno6 lldp 80 bond=bond-srv1/bond0",
		"sfp-sfpplus14": "dev-02:eno5 lldp 80 bond=bond-srv1/bond0",
		"sfp-sfpplus15": "dev-41: fdb 50 bond=/",
		"sfp-sfpplus16": "dev-28:Port 25 lldp 80 bond=/",
	}
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s: got %q, want %q", p, got[p], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("links on the switch: %v", got)
	}
}

// --- M8: unmanaged-switch suggestions, manual devices and links ---

// Two devices on a radio are its Wi-Fi clients and no unmanaged switch, whether a source lists them as such or not. The same two on
// a socket are still a suggestion.
func TestNoSuggestionOnARadio(t *testing.T) {
	for _, listed := range []bool{false, true} {
		ap := snap("ap", "mikrotik").
			dev(model.Device{Key: "s", Name: "ap-01", Kind: model.KindRouter, MACs: []string{mac(1)}}).
			port("s", "wifi1", "", kind(model.IfWireless)).port("s", "ether2", "").
			fdb("s", "wifi1", mac(0x41), mac(0x42)).fdb("s", "ether2", mac(0x43), mac(0x44))
		for i, n := range []string{"phone", "laptop", "pc", "tv"} {
			ap.dev(model.Device{Key: n, Kind: model.KindClient, Name: n, Observed: true}).port(n, "", mac(0x41+i))
		}
		if listed {
			ap.s.WiFi = []model.WiFiAP{{DeviceKey: "s", Source: "ap", Clients: []model.WiFiClient{{DeviceKey: "phone", MAC: mac(0x41)}, {DeviceKey: "laptop", MAC: mac(0x42)}}}}
		}
		r := run(t, ap)
		if len(r.Suggestions) != 1 || r.Suggestions[0].Port != "ether2" {
			t.Errorf("listed %v: suggestions = %+v, want ether2 only", listed, r.Suggestions)
		}
	}
}

// Ports holding two or more devices (known or unknown) with no cable, no LLDP
// and no switch behind them are suggested as unmanaged switches.
func TestSuggestions(t *testing.T) {
	sw := snap("sw", "swos").
		dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}}).
		port("s", "Port15", "").port("s", "Port16", "").port("s", "Port17", "").port("s", "Port18", "").
		port("s", "Port19", "").port("s", "Port20", "").
		fdb("s", "Port15", mac(0x41)).                   // one host: a link, no suggestion
		fdb("s", "Port16", mac(0x42), mac(0x7777)).      // a known host + an unknown MAC
		fdb("s", "Port17", mac(0x43), mac(0x44)).        // two known clients
		fdb("s", "Port18", mac(0x7001), mac(0x7002)).    // two unknown MACs
		fdb("s", "Port19", mac(0x45), mac(0x7003)).      // an LLDP neighbour: not a suggestion
		fdb("s", "Port20", mac(2), mac(0x46), mac(0x47)) // another switch behind: an uplink
	other := snap("b", "snmp").dev(model.Device{Key: "B", Name: "sw-b", MACs: []string{mac(2)}}).
		port("B", "1", "").fdb("B", "1", mac(0x46))
	sw.lldp("s", "Port19", "02:00:00:00:99:99", "eth0")
	ctl := snap("ctl", "unifi")
	for i, n := range []string{"pc", "h", "c3", "c4", "c5", "c6", "c7"} {
		ctl.dev(model.Device{Key: n, Kind: model.KindClient, Name: n, Observed: true}).port(n, "", mac(0x41+i))
	}
	r := run(t, sw, other, ctl)
	var got []string
	for _, s := range r.Suggestions {
		got = append(got, fmt.Sprintf("%s %d+%d", s.Port, len(s.Devices), s.Unknown))
		if s.Evidence == "" || len(s.MACs) != len(s.Devices)+s.Unknown {
			t.Errorf("suggestion %+v", s)
		}
	}
	if strings.Join(got, ",") != "Port16 1+1,Port17 2+0,Port18 0+2" {
		t.Errorf("suggestions: %v", got)
	}
}

func manualSet(devs []model.Device, ifs []model.Interface, links ...model.Link) *Manual {
	return &Manual{Devices: devs, Interfaces: ifs, Links: links, CorrelateIDs: map[string]string{}}
}

// A dumb switch added by hand and cabled to a port: the manual link wins the
// port, the devices behind the port hang off the dumb switch (fdb 50), the
// suggestion for that port goes away, and the manual device never merges.
func TestManualUnmanagedSwitch(t *testing.T) {
	sw := snap("sw", "swos").
		dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}}).
		port("s", "Port17", "").port("s", "Port18", "").
		fdb("s", "Port17", mac(0x43), mac(0x44), mac(0x7001)).
		fdb("s", "Port18", mac(0x45))
	ctl := snap("ctl", "unifi").
		dev(model.Device{Key: "c3", Kind: model.KindClient, Name: "c3", Observed: true}).port("c3", "", mac(0x43)).
		dev(model.Device{Key: "c4", Kind: model.KindClient, Name: "c4", Observed: true}).port("c4", "", mac(0x44)).
		dev(model.Device{Key: "c5", Kind: model.KindClient, Name: "c5", Observed: true}).port("c5", "", mac(0x45))
	snaps := []*collector.Snapshot{sw.s, ctl.s}
	before := Correlate(snaps)
	if len(before.Suggestions) != 1 || before.Suggestions[0].Port != "Port17" {
		t.Fatalf("suggestions before: %+v", before.Suggestions)
	}
	swID := before.Device("sw/s").ID
	dumb := model.Device{ID: "dev_dumb", Kind: model.KindUnmanaged, Name: "desk switch", MgmtIP: "10.0.0.9", Status: model.StatusUnknown}
	ports := []model.Interface{{DeviceID: "dev_dumb", Name: "Port1", Kind: model.IfRJ45, PortIndex: 1}, {DeviceID: "dev_dumb", Name: "Port2", Kind: model.IfRJ45, PortIndex: 2}}
	man := manualSet([]model.Device{dumb}, ports,
		model.Link{A: model.Endpoint{DeviceID: "dev_sw", Interface: "Port17"}, B: model.Endpoint{DeviceID: "dev_dumb", Interface: "Port1"}, Source: model.LinkManual},
		// A second manual link to a port discovery also links (Port18 → c5): manual wins.
		model.Link{A: model.Endpoint{DeviceID: "dev_sw", Interface: "Port18"}, B: model.Endpoint{DeviceID: "dev_dumb", Interface: "Port2"}, Source: model.LinkManual})
	man.CorrelateIDs["dev_sw"] = swID
	r := CorrelateWith(snaps, man)
	if d := Duplicates(r); len(d) > 0 {
		t.Errorf("duplicates: %v", d)
	}
	if r.Device(ManualID("dev_dumb")) == nil || r.Interface(ManualID("dev_dumb"), "Port2") == nil {
		t.Fatalf("manual device or its ports missing: %+v", r.Devices)
	}
	wantLinks(t, r,
		"sw-core:Port17-desk switch:Port1 manual 100",
		"sw-core:Port18-desk switch:Port2 manual 100",
		"desk switch:?-c3:? fdb 50",
		"desk switch:?-c4:? fdb 50",
		"desk switch:?-c5:? fdb 50")
	if len(r.Suggestions) != 0 {
		t.Errorf("a port cabled by hand is no suggestion: %+v", r.Suggestions)
	}
	// Sharing an IP with a discovered device must not merge a manual one.
	ctl.addr("c3", "10.0.0.9")
	r = CorrelateWith([]*collector.Snapshot{sw.s, ctl.s}, man)
	if r.Device(ManualID("dev_dumb")) == nil || len(r.Device(ManualID("dev_dumb")).Sources) != 1 {
		t.Errorf("manual device merged: %+v", r.Device(ManualID("dev_dumb")))
	}
	// The far device not seen this cycle: the manual link is skipped, nothing else breaks.
	man.CorrelateIDs["dev_sw"] = "gone/x"
	r = CorrelateWith([]*collector.Snapshot{sw.s, ctl.s}, man)
	for _, l := range r.Links {
		if l.Source == model.LinkManual {
			t.Errorf("manual link to an absent device: %+v", l)
		}
	}
}

// Behind a port that also carries another switch's MAC (an uplink) nothing
// is put behind a hand-added unmanaged switch.
func TestManualUnmanagedOnUplink(t *testing.T) {
	sw := snap("sw", "swos").dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}}).
		port("s", "Port1", "").fdb("s", "Port1", mac(2), mac(0x43))
	b := snap("b", "snmp").dev(model.Device{Key: "B", Name: "sw-b", MACs: []string{mac(2)}})
	ctl := snap("ctl", "unifi").
		dev(model.Device{Key: "c3", Kind: model.KindClient, Name: "c3", Observed: true}).port("c3", "", mac(0x43))
	snaps := []*collector.Snapshot{sw.s, b.s, ctl.s}
	man := manualSet([]model.Device{{ID: "dev_dumb", Kind: model.KindUnmanaged, Name: "dumb"}}, nil,
		model.Link{A: model.Endpoint{DeviceID: "dev_sw", Interface: "Port1"}, B: model.Endpoint{DeviceID: "dev_dumb"}, Source: model.LinkManual})
	man.CorrelateIDs["dev_sw"] = "sw/s"
	wantLinks(t, CorrelateWith(snaps, man), "sw-core:Port1-dumb:? manual 100")
}

// Two unmanaged switches in a row, added by hand: sw-core Port17 → first
// (Port5), first Port4 → second, and some devices cabled by hand to the one
// they are on. The router's table holds them all on Port17; only the devices
// without a cable of their own go behind the first switch.
func TestManualUnmanagedChain(t *testing.T) {
	sw := snap("sw", "swos").
		dev(model.Device{Key: "s", Name: "sw-core", MACs: []string{mac(1)}}).
		port("s", "Port17", "").
		fdb("s", "Port17", mac(0x43), mac(0x44), mac(0x45))
	ctl := snap("ctl", "unifi").
		dev(model.Device{Key: "c3", Kind: model.KindClient, Name: "nas", Observed: true}).port("c3", "", mac(0x43)).
		dev(model.Device{Key: "c4", Kind: model.KindClient, Name: "tv", Observed: true}).port("c4", "", mac(0x44)).
		dev(model.Device{Key: "c5", Kind: model.KindClient, Name: "c5", Observed: true}).port("c5", "", mac(0x45))
	snaps := []*collector.Snapshot{sw.s, ctl.s}
	before := Correlate(snaps)
	first := model.Device{ID: "dev_first", Kind: model.KindUnmanaged, Name: "first"}
	second := model.Device{ID: "dev_second", Kind: model.KindUnmanaged, Name: "second"}
	ports := []model.Interface{
		{DeviceID: "dev_first", Name: "Port1", Kind: model.IfRJ45, PortIndex: 1},
		{DeviceID: "dev_first", Name: "Port4", Kind: model.IfRJ45, PortIndex: 4},
		{DeviceID: "dev_first", Name: "Port5", Kind: model.IfRJ45, PortIndex: 5},
	}
	man := manualSet([]model.Device{first, second}, ports,
		model.Link{A: model.Endpoint{DeviceID: "dev_sw", Interface: "Port17"}, B: model.Endpoint{DeviceID: "dev_first", Interface: "Port5"}, Source: model.LinkManual},
		model.Link{A: model.Endpoint{DeviceID: "dev_first", Interface: "Port4"}, B: model.Endpoint{DeviceID: "dev_second"}, Source: model.LinkManual},
		model.Link{A: model.Endpoint{DeviceID: "dev_first", Interface: "Port1"}, B: model.Endpoint{DeviceID: "dev_c3"}, Source: model.LinkManual},
		model.Link{A: model.Endpoint{DeviceID: "dev_second"}, B: model.Endpoint{DeviceID: "dev_c4"}, Source: model.LinkManual})
	man.CorrelateIDs["dev_sw"] = before.Device("sw/s").ID
	man.CorrelateIDs["dev_c3"] = before.Device("ctl/c3").ID
	man.CorrelateIDs["dev_c4"] = before.Device("ctl/c4").ID
	wantLinks(t, CorrelateWith(snaps, man),
		"sw-core:Port17-first:Port5 manual 100",
		"first:Port1-nas:? manual 100",
		"first:Port4-second:? manual 100",
		"first:?-c5:? fdb 50",
		"second:?-tv:? manual 100")
}
