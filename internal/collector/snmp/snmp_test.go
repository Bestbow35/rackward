package snmp

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func load(t *testing.T, dir string) *collector.Snapshot {
	t.Helper()
	raw, err := collector.ReadRaw("../../../testdata/snmp/" + dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse("t", raw)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func iface(t *testing.T, s *collector.Snapshot, name string) model.Interface {
	t.Helper()
	for _, i := range s.Interfaces {
		if i.Name == name {
			return i
		}
	}
	t.Fatalf("no interface %q", name)
	return model.Interface{}
}

// SwitchOS 2.18 (CRS317-1G-16S+), scrubbed recording: IF-MIB + BRIDGE-MIB +
// MikroTik's serial/version/optical OIDs. No LLDP, no LAG MIB.
func TestParseSwOS(t *testing.T) {
	s := load(t, "swos-2.18")
	if len(s.Devices) != 1 {
		t.Fatalf("devices: %d", len(s.Devices))
	}
	d := s.Devices[0]
	if d.Kind != model.KindSwitch || d.Vendor != "MikroTik" || d.Model != "CRS317-1G-16S+" ||
		d.OS != "SwOS" || d.OSVersion != "2.18" || !strings.HasPrefix(d.Serial, "SN-FAKE-") {
		t.Errorf("device: %+v", d)
	}
	if d.MgmtIP != "10.0.1.103" || len(d.MACs) != 1 {
		t.Errorf("mgmt %q macs %v", d.MgmtIP, d.MACs)
	}
	// Ports named by position like the swos collector; the IF-MIB names are labels.
	var phys int
	for _, i := range s.Interfaces {
		if i.Kind.IsPhysical() {
			phys++
			if want := "Port" + strconv.Itoa(i.PortIndex); i.Name != want {
				t.Errorf("port %d named %q, want %q", i.PortIndex, i.Name, want)
			}
		}
	}
	if phys != 17 {
		t.Errorf("physical ports: %d, want 17", phys)
	}
	p13 := iface(t, s, "Port13")
	if p13.Kind != model.IfSFP || !p13.OperUp || p13.SpeedMbps != 10000 || p13.Label == "" || slices.Contains(p13.Aliases, p13.Label) {
		t.Errorf("Port13: %+v", p13)
	}
	if mg := iface(t, s, "Port17"); mg.Kind != model.IfEthernet || mg.Label != "MGMT" || mg.OperUp {
		t.Errorf("Port17: %+v", mg)
	}
	// LAG members' MACs sit on bridge ports with no ifIndex: kept, on their own interface.
	by := map[string]int{}
	for _, e := range s.FDB {
		by[e.Port]++
		if e.VLAN != 0 {
			t.Errorf("BRIDGE-MIB entries have no VLAN: %+v", e)
		}
	}
	if by["BridgePort130"] != 1 || by["BridgePort131"] != 16 || by["Port15"] != 1 || by["Port16"] < 40 {
		t.Errorf("fdb by port: %v", by)
	}
	if bp := iface(t, s, "BridgePort131"); bp.Kind.IsPhysical() || bp.PortIndex != 0 {
		t.Errorf("BridgePort131: %+v", bp)
	}
	if len(s.Neighbors) != 0 || len(s.Warnings) != 0 {
		t.Errorf("neighbors %v warnings %v", s.Neighbors, s.Warnings)
	}
}

// Synthetic walk covering LLDP-MIB, Q-BRIDGE-MIB, ENTITY-MIB, IEEE8023-LAG-MIB
// and ipAddrTable (see the file's header).
func TestParseSynthetic(t *testing.T) {
	s := load(t, "synthetic-lldp")
	d := s.Devices[0]
	want := model.Device{Key: "self", Kind: model.KindSwitch, Name: "sw-edge-01", Vendor: "Netgear", Model: "GS724T",
		Serial: "SN-SYN-0001", OSVersion: "6.0.1", MgmtIP: "10.0.0.3", ChassisID: "02:00:00:00:00:01",
		MACs: []string{"02:00:00:00:00:01"}, Status: model.StatusUp, Source: Kind}
	if d.Key != want.Key || d.Kind != want.Kind || d.Name != want.Name || d.Vendor != want.Vendor || d.Model != want.Model ||
		d.Serial != want.Serial || d.OSVersion != want.OSVersion || d.MgmtIP != want.MgmtIP || d.ChassisID != want.ChassisID ||
		!slices.Equal(d.MACs, want.MACs) || d.Status != want.Status || d.Source != want.Source {
		t.Errorf("device:\n got %+v\nwant %+v", d, want)
	}
	names := []string{}
	for _, i := range s.Interfaces {
		names = append(names, i.Name)
	}
	if !slices.Equal(names, []string{"lag 1", "vlan 1", "g1", "g2", "g3", "g4"}) {
		t.Errorf("interfaces: %v (loopback must be skipped)", names)
	}
	g1 := iface(t, s, "g1")
	if g1.PortIndex != 1 || g1.SpeedMbps != 1000 || g1.Label != "server uplink" || !slices.Contains(g1.Aliases, "Gigabit port 1") ||
		g1.MAC != "02:00:00:00:00:02" || g1.NativeVLAN != 1 {
		t.Errorf("g1: %+v", g1)
	}
	g2 := iface(t, s, "g2")
	if g2.SpeedMbps != 100 || !slices.Equal(g2.TaggedVLANs, []int{20}) || g2.NativeVLAN != 1 {
		t.Errorf("g2: %+v", g2)
	}
	for _, n := range []string{"g3", "g4"} {
		m := iface(t, s, n)
		if m.BondParent != "lag 1" || m.LACPPartner != "02:00:00:00:10:01" {
			t.Errorf("%s: %+v", n, m)
		}
	}
	if g4 := iface(t, s, "g4"); g4.OperUp || g4.SpeedMbps != 0 || g4.LACPPartnerPort != 2 {
		t.Errorf("g4 (down): %+v", g4)
	}
	if lag := iface(t, s, "lag 1"); lag.Kind != model.IfBond || !slices.Equal(lag.TaggedVLANs, []int{20}) || lag.PortIndex != 0 {
		t.Errorf("lag: %+v", lag)
	}
	if v := iface(t, s, "vlan 1"); v.Kind != model.IfVLAN {
		t.Errorf("vlan: %+v", v)
	}
	wantFDB := []model.FDBEntry{
		{DeviceKey: "self", Port: "g1", MAC: "02:00:00:00:20:01", VLAN: 1, Source: Kind},
		{DeviceKey: "self", Port: "g2", MAC: "02:00:00:00:30:01", VLAN: 1, Source: Kind},
		{DeviceKey: "self", Port: "g2", MAC: "02:00:00:00:30:02", VLAN: 20, Source: Kind},
		{DeviceKey: "self", Port: "lag 1", MAC: "02:00:00:00:10:01", VLAN: 1, Source: Kind},
	}
	if !slices.Equal(s.FDB, wantFDB) {
		t.Errorf("fdb (own MAC, status self, must be dropped):\n got %+v\nwant %+v", s.FDB, wantFDB)
	}
	if len(s.Neighbors) != 1 {
		t.Fatalf("neighbors: %+v", s.Neighbors)
	}
	n := s.Neighbors[0]
	if n.LocalPort != "g1" || n.ChassisID != "02:00:00:00:20:01" || n.PortID != "eth0" || n.PortDesc != "uplink" ||
		n.SysName != "srv-01" || !slices.Equal(n.MgmtIPs, []string{"10.0.0.30"}) || n.Protocol != "lldp" {
		t.Errorf("neighbor: %+v", n)
	}
	if len(s.Addresses) != 1 || s.Addresses[0].IP != "10.0.0.3" || s.Addresses[0].PrefixLen != 24 || s.Addresses[0].Interface != "vlan 1" {
		t.Errorf("addresses: %+v", s.Addresses)
	}
}

func TestWalkRoundTrip(t *testing.T) {
	w := Walk{
		".1.3.6.1.2.1.1.5.0":      {Type: 's', Bytes: []byte(`sw "a"`)},
		".1.3.6.1.2.1.2.2.1.6.1":  {Type: 'x', Bytes: []byte{2, 0, 0, 0, 0, 1}},
		".1.3.6.1.2.1.2.2.1.3.10": {Type: 'i', Int: -3},
		".1.3.6.1.2.1.2.2.1.3.9":  {Type: 'u', Uint: 7},
		".1.3.6.1.2.1.1.2.0":      {Type: 'o', Str: ".1.3.6.1.4.1.9"},
		".1.3.6.1.2.1.4.20.1.3.1": {Type: 'a', Str: "255.0.0.0"},
	}
	b := w.Encode()
	if !strings.Contains(string(b), ".9 u 7\n.1.3.6.1.2.1.2.2.1.3.10 i -3") {
		t.Errorf("not in numeric OID order:\n%s", b)
	}
	back, err := ParseWalk(b)
	if err != nil {
		t.Fatal(err)
	}
	if string(back.Encode()) != string(b) {
		t.Errorf("round trip changed the walk:\n%s\n---\n%s", b, back.Encode())
	}
	if _, err := ParseWalk([]byte(".1.2 z 1\n")); err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Errorf("bad type must name the line: %v", err)
	}
}

type fakeMapper struct{}

func (fakeMapper) MAC(r string) string { return "02:00:00:aa:" + r[12:] }
func (fakeMapper) IP(r string) string {
	p := strings.Split(r, ".")
	return "10.9." + p[2] + "." + p[3]
}
func (fakeMapper) Name(string) string       { return "dev-x" }
func (fakeMapper) Label(string) string      { return "label-x" }
func (fakeMapper) Serial(string) string     { return "SN-X" }
func (fakeMapper) FreeText(s string) string { return strings.ReplaceAll(s, "srv-01", "dev-x") }

// The scrubber rewrites identifiers in values and in table indices, and
// drops OIDs the parser doesn't read.
func TestScrub(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/snmp/synthetic-lldp")
	if err != nil {
		t.Fatal(err)
	}
	w, err := ParseWalk(raw[WalkFile])
	if err != nil {
		t.Fatal(err)
	}
	w[".1.3.6.1.2.1.2.2.1.10.1"] = Value{Type: 'u', Uint: 123} // ifInOctets: not read
	out := string(Scrub(w, fakeMapper{}).Encode())
	for _, bad := range []string{"sw-edge-01", "SN-SYN-0001", "server uplink", "020000000002", "10.0.0.3 ", "10.0.0.30", ".2.0.0.0.32.1 ", ".2.2.1.10.1 "} {
		if strings.Contains(out, bad) {
			t.Errorf("scrubbed walk still contains %q", bad)
		}
	}
	for _, want := range []string{`.1.3.6.1.2.1.1.5.0 s "dev-x"`, "17.7.1.2.2.1.2.1.2.0.0.170.32.1 i 1",
		"4.20.1.2.10.9.0.3 i 200", "4.2.1.3.0.1.1.1.4.10.9.0.30 i 2", `47.1.1.1.1.13.1 s "GS724T"`} {
		if !strings.Contains(out, want) {
			t.Errorf("scrubbed walk lacks %q", want)
		}
	}
}

func TestConfig(t *testing.T) {
	for _, c := range []config.SNMP{
		{Name: "a", Target: "10.0.0.2", Version: "v1", Community: "public"},
		{Name: "b", Target: "10.0.0.2:1161", Version: "v2c", Community: "public"},
		{Name: "c", Target: "[fd00::2]:161", Version: "v3", Username: "u", AuthProtocol: "SHA256", AuthPassword: "12345678",
			PrivProtocol: "AES", PrivPassword: "12345678"},
	} {
		x, err := New(c, nil)
		if err != nil {
			t.Errorf("%s: %v", c.Name, err)
			continue
		}
		if x.host == "" || x.port == 0 {
			t.Errorf("%s: %q %d", c.Name, x.host, x.port)
		}
	}
	if _, err := New(config.SNMP{Name: "d", Target: "x", Version: "v3", AuthProtocol: "SHA1024"}, nil); err == nil {
		t.Error("unknown auth protocol must fail")
	}
}

// The local chassis ID and its subtype are scalars: a MAC chassis ID there must
// be mapped as a MAC, not taken for a name.
func TestScrubLocalChassisMAC(t *testing.T) {
	w := Walk{
		lldpLocChassisIDSubtype: {Type: 'i', Int: 4},
		lldpLocChassisID:        {Type: 'x', Bytes: []byte{0x02, 0, 0, 0, 0xfe, 0x01}},
	}
	got := Scrub(w, fakeMapper{})[lldpLocChassisID]
	if got.Type != 'x' || len(got.Bytes) != 6 || string(got.Bytes) == string(w[lldpLocChassisID].Bytes) {
		t.Errorf("local chassis ID not mapped as a MAC: %c %x", got.Type, got.Bytes)
	}
}

// Two Juniper EX2200-C on Junos 12.3, scrubbed recordings: IF-MIB with
// ifStackTable, BRIDGE-MIB, LLDP and a two-link LAG (ae0). Logical units
// (ge-0/0/11.0) stay virtual; LLDP and the LAG land on the physical ports.
func TestParseJunosEX2200C(t *testing.T) {
	for _, c := range []struct {
		dir, name, ip, chassis string
		neighbors              []string
	}{
		{"ex2200c-12.3-01", "dev-03", "10.0.1.10", "02:00:00:00:00:4a", []string{"ge-0/0/0", "ge-0/0/11", "ge-0/1/0", "ge-0/1/1", "me0"}},
		{"ex2200c-12.3-02", "dev-02", "10.0.1.11", "02:00:00:00:00:02", []string{"ge-0/0/11", "ge-0/1/0", "ge-0/1/1", "me0"}},
	} {
		t.Run(c.dir, func(t *testing.T) {
			s := load(t, c.dir)
			if len(s.Devices) != 1 {
				t.Fatalf("devices: %d", len(s.Devices))
			}
			d := s.Devices[0]
			if d.Kind != model.KindSwitch || d.Vendor != "Juniper" || d.Name != c.name || d.MgmtIP != c.ip || d.ChassisID != c.chassis {
				t.Errorf("device: %+v", d)
			}
			if len(s.Interfaces) != 45 {
				t.Errorf("interfaces: %d, want 45", len(s.Interfaces))
			}
			if ae := iface(t, s, "ae0"); ae.Kind != model.IfBond || ae.SpeedMbps != 2000 {
				t.Errorf("ae0: %+v", ae)
			}
			for _, m := range []string{"ge-0/1/0", "ge-0/1/1"} {
				if i := iface(t, s, m); !i.Kind.IsPhysical() || i.BondParent != "ae0" {
					t.Errorf("%s: %+v, want a physical member of ae0", m, i)
				}
			}
			if u := iface(t, s, "ge-0/0/11.0"); u.Kind != model.IfVirtual {
				t.Errorf("logical unit ge-0/0/11.0 is %s, want virtual", u.Kind)
			}
			var got []string
			for _, n := range s.Neighbors {
				got = append(got, n.LocalPort)
			}
			slices.Sort(got)
			if !slices.Equal(got, c.neighbors) {
				t.Errorf("LLDP neighbours on %q, want %q", got, c.neighbors)
			}
			if len(s.FDB) == 0 {
				t.Error("no MAC table")
			}
		})
	}
}

// A router's ARP table (decision 0181): the hosts on its own networks, not the
// provider's side, container plumbing, its own addresses or typed-in entries.
func TestARP(t *testing.T) {
	w := Walk{
		sysDescr:         {Type: 's', Bytes: []byte("a router")},
		ipRouteDefaultIf: {Type: 'i', Int: 1},
	}
	for i, n := range map[int]string{1: "eth0", 2: "switch0.20", 3: "docker0"} {
		w[fmt.Sprintf("%s.%d", ifName, i)] = Value{Type: 's', Bytes: []byte(n)}
		w[fmt.Sprintf("%s.%d", ifType, i)] = Value{Type: 'i', Int: 6}
		w[fmt.Sprintf("%s.%d", ifPhysAddress, i)] = Value{Type: 'x', Bytes: []byte{2, 0, 0, 0, 1, byte(i)}}
	}
	for _, e := range []struct {
		idx  string
		mac  []byte
		kind int64 // ipNetToMediaType; 0 = not served
	}{
		{"1.203.0.113.1", []byte{2, 0, 0, 0, 0, 1}, 3},   // the provider's router
		{"2.10.0.20.20", []byte{2, 0, 0, 0, 0, 2}, 3},    // a host
		{"2.10.0.20.21", []byte{2, 0, 0, 0, 0, 3}, 0},    // a host, type not served
		{"2.10.0.20.22", []byte{2, 0, 0, 0, 0, 4}, 2},    // invalid
		{"2.10.0.20.23", []byte{2, 0, 0, 0, 0, 5}, 4},    // typed in: doesn't say it is there
		{"2.10.0.20.24", nil, 3},                         // no answer yet
		{"2.10.0.20.1", []byte{2, 0, 0, 0, 1, 2}, 3},     // the router itself
		{"3.172.17.0.2", []byte{2, 0x42, 0, 0, 0, 1}, 3}, // a container
		{"2.10.0.20", []byte{2, 0, 0, 0, 0, 6}, 3},       // not an address
	} {
		w[ipNetToMediaPhysAddress+"."+e.idx] = Value{Type: 'x', Bytes: e.mac}
		if e.kind > 0 {
			w[ipNetToMediaType+"."+e.idx] = Value{Type: 'i', Int: e.kind}
		}
	}
	clients := func() []string {
		s, err := Parse("r", collector.Raw{WalkFile: w.Encode()})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, d := range s.Devices {
			if d.Observed {
				got = append(got, d.MgmtIP)
			}
		}
		return got
	}
	if got := clients(); !slices.Equal(got, []string{"10.0.20.20", "10.0.20.21"}) {
		t.Errorf("clients = %q", got)
	}
	out := string(Scrub(w, fakeMapper{}).Encode())
	for _, bad := range []string{"10.0.20.20 ", "203.0.113.1 ", "020000000002"} {
		if strings.Contains(out, bad) {
			t.Errorf("scrubbed walk still contains %q", bad)
		}
	}
	// The interface of the way out is left out, whichever it is.
	w[ipRouteDefaultIf] = Value{Type: 'i', Int: 2}
	if got := clients(); !slices.Equal(got, []string{"203.0.113.1"}) {
		t.Errorf("default route on the LAN: clients = %q", got)
	}
}

// While the internet is down there is no default route: the provider's side
// stays out all the same (0181).
func TestFetchKeepsWAN(t *testing.T) {
	up := fixtureWalk(t, "edgeos-3.0.1", WalkFile)
	down := Walk{}
	for k, v := range up {
		if k != ipRouteDefaultIf {
			down[k] = v
		}
	}
	addr := (&agent{walks: map[string]Walk{"public": up}}).start(t)
	c := readerFor(t, addr)
	before := len(read(t, c).Devices)
	_, port, err := splitTarget((&agent{walks: map[string]Walk{"public": down}}).start(t))
	if err != nil {
		t.Fatal(err)
	}
	c.port = port
	if after := len(read(t, c).Devices); before != 7 || after != before {
		t.Errorf("%d devices, %d with the internet down, want 7 both times", before, after)
	}
}

// A device already read from another table (a controller's Wi-Fi client) isn't
// added again from the ARP table.
func TestARPKnownClient(t *testing.T) {
	w := fixtureWalk(t, "synthetic-cisco-controller", WalkFile)
	w[ipNetToMediaPhysAddress+".1.10.0.20.61"] = Value{Type: 'x', Bytes: []byte{2, 0, 0, 0, 0x0d, 1}}
	s, err := Parse("wlc", collector.Raw{WalkFile: w.Encode()})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, d := range s.Devices {
		if d.Key == "client:02:00:00:00:0d:01" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the client is there %d times", n)
	}
}
