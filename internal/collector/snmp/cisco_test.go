package snmp

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gosnmp/gosnmp"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func device(t *testing.T, s *collector.Snapshot, key string) model.Device {
	t.Helper()
	for _, d := range s.Devices {
		if d.Key == key {
			return d
		}
	}
	t.Fatalf("no device %q in %+v", key, s.Devices)
	return model.Device{}
}

// A Catalyst (decision 0174): alone in a stack entry, with its neighbours in CDP, its VLANs in the VTP and membership MIBs
// and a MAC table per VLAN.
func TestParseCiscoCatalyst(t *testing.T) {
	s := load(t, "synthetic-cisco-catalyst")
	d := device(t, s, "self")
	if d.Kind != model.KindSwitch || d.Vendor != "Cisco" || d.Model != "C9200L-8P-4X" || d.Serial != "SN-SYN-9200" || d.OS != "IOS XE" ||
		d.OSVersion != "17.9.4" || d.MgmtIP != "10.0.0.2" || len(s.Warnings) != 0 {
		t.Errorf("switch: %+v warnings %v", d, s.Warnings)
	}
	var ports []string
	for _, i := range s.Interfaces {
		if i.DeviceKey == "self" && i.Kind.IsPhysical() {
			ports = append(ports, fmt.Sprintf("%d %s", i.PortIndex, i.Name))
		}
	}
	// The module that isn't there and the port to the switch's own apps are left out; the management port is last.
	want := []string{"1 Gi1/0/1", "2 Gi1/0/2", "3 Gi1/0/3", "4 Gi1/0/4", "5 Gi1/0/5", "6 Gi1/0/6", "7 Gi1/0/7", "8 Gi1/0/8",
		"9 Te1/1/1", "10 Te1/1/2", "11 Te1/1/3", "12 Te1/1/4", "13 Gi0/0"}
	if !slices.Equal(ports, want) {
		t.Errorf("ports %q", ports)
	}

	for _, x := range []struct {
		port   string
		native int
		tagged []int
	}{
		{"Gi1/0/1", 1, []int{20, 30, 1100}}, // a trunk for every VLAN carries those that exist
		{"Te1/1/1", 30, []int{20, 1100}},    // a trunk for some, one of them beyond 1023
		{"Gi1/0/2", 1, nil},
		{"Gi1/0/3", 20, []int{30}}, // the phone's own VLAN
		{"Gi1/0/4", 20, nil},       // 4096 = no voice VLAN
	} {
		if i := iface(t, s, x.port); i.NativeVLAN != x.native || !slices.Equal(i.TaggedVLANs, x.tagged) {
			t.Errorf("%s: native %d tagged %v, want %d %v", x.port, i.NativeVLAN, i.TaggedVLANs, x.native, x.tagged)
		}
	}
	if iface(t, s, "Po1").Kind != model.IfBond || iface(t, s, "Gi1/0/5").BondParent != "Po1" || iface(t, s, "Gi1/0/6").BondParent != "Po1" ||
		iface(t, s, "Gi1/0/4").BondParent != "" {
		t.Error("port channel members")
	}
	if p2, p3 := iface(t, s, "Gi1/0/2"), iface(t, s, "Gi1/0/3"); p2.PoEWatts != 12.95 || p3.PoEWatts != 0 {
		t.Errorf("PoE %v %v", p2.PoEWatts, p3.PoEWatts)
	}

	var fdb []string
	for _, e := range s.FDB {
		fdb = append(fdb, fmt.Sprintf("%s %s %d", e.Port, e.MAC, e.VLAN))
	}
	sort.Strings(fdb)
	if want := []string{"Gi1/0/1 02:00:00:00:0b:01 1", "Gi1/0/1 02:00:00:00:0b:01 20", "Gi1/0/2 02:00:00:00:0a:31 1",
		"Gi1/0/3 02:00:00:00:0a:01 20", "Gi1/0/4 02:00:00:00:0a:50 20"}; !slices.Equal(fdb, want) {
		t.Errorf("MAC table %q", fdb)
	}

	// Every neighbour is heard; the Cisco gear among them is also a device, the hypervisor is left to its own source.
	if len(s.Neighbors) != 4 || len(s.Devices) != 4 {
		t.Fatalf("neighbours %+v\ndevices %+v", s.Neighbors, s.Devices)
	}
	ap := device(t, s, "cdp:ap-hall")
	if ap.Kind != model.KindAP || ap.Model != "C9120AXI-E" || ap.MgmtIP != "10.0.0.31" || !ap.Observed || ap.Vendor != "Cisco" {
		t.Errorf("access point %+v", ap)
	}
	phone := device(t, s, "cdp:SEP020000000A01")
	if phone.Kind != model.KindClient || phone.Model != "IP Phone 8841" || !slices.Equal(phone.MACs, []string{"02:00:00:00:0a:01"}) {
		t.Errorf("phone %+v", phone)
	}
	if sw := device(t, s, "cdp:sw-attic-01.lab.example"); sw.Kind != model.KindSwitch || sw.OS != "IOS" || sw.OSVersion != "15.2(7)E7" {
		t.Errorf("second switch %+v", sw)
	}
	for _, i := range s.Interfaces {
		if i.DeviceKey == "cdp:ap-hall" && (i.Name != "Gi0" || !slices.Contains(i.Aliases, "GigabitEthernet0")) {
			t.Errorf("the access point's port %+v", i)
		}
	}
}

// A wireless controller's access points, radios and clients.
func TestParseCiscoController(t *testing.T) {
	s := load(t, "synthetic-cisco-controller")
	if d := device(t, s, "self"); d.Kind != model.KindOther || d.Model != "C9800-CL-K9" || !d.MayBeGuest {
		t.Errorf("controller %+v", d)
	}
	hall := device(t, s, "ap:02:00:00:00:0c:00")
	if hall.Kind != model.KindAP || hall.Name != "ap-hall" || hall.Model != "C9120AXI-E" || hall.MgmtIP != "10.0.0.31" || hall.Status != model.StatusUp ||
		!slices.Equal(hall.MACs, []string{"02:00:00:00:0a:31", "02:00:00:00:0c:00"}) || hall.Observed {
		t.Errorf("ap-hall %+v", hall)
	}
	if attic := device(t, s, "ap:02:00:00:00:0c:10"); attic.Status != model.StatusDown || attic.MgmtIP != "" {
		t.Errorf("ap-attic %+v", attic)
	}
	if len(s.WiFi) != 2 {
		t.Fatalf("wifi %+v", s.WiFi)
	}
	r := s.WiFi[0].Radios
	if len(r) != 2 || r[0].Band != model.Band24 || r[0].Channel != 6 || *r[0].UtilPct != 33 || r[1].Band != model.Band5 || r[1].Clients != 1 {
		t.Errorf("radios %+v", r)
	}
	if r := s.WiFi[1].Radios; len(r) != 1 || r[0].Band != model.Band6 {
		t.Errorf("6 GHz: %+v", r)
	}
	var got []string
	for _, c := range s.WiFi[0].Clients {
		got = append(got, fmt.Sprintf("%s %s %d", c.MAC, c.Band, c.SignalDBm))
	}
	if want := []string{"02:00:00:00:0d:01 5 -55", "02:00:00:00:0d:02 2.4 -71", "02:00:00:00:0d:04  0"}; !slices.Equal(got, want) {
		t.Errorf("clients %q", got)
	}
	if c := device(t, s, "client:02:00:00:00:0d:01"); c.MgmtIP != "10.0.20.61" || !c.Observed || c.Kind != model.KindClient {
		t.Errorf("client %+v", c)
	}
}

// An access point that has no controller answers for itself.
func TestParseCiscoAironet(t *testing.T) {
	s := load(t, "synthetic-cisco-aironet")
	if d := device(t, s, "self"); d.Kind != model.KindAP || d.Model != "AIR-SAP2702I-E-K9" || d.OSVersion != "15.3(3)JF15" {
		t.Errorf("access point %+v", d)
	}
	if len(s.WiFi) != 1 || len(s.WiFi[0].Radios) != 2 || len(s.WiFi[0].Clients) != 2 {
		t.Fatalf("wifi %+v", s.WiFi)
	}
	if c := s.WiFi[0].Clients[0]; c.Band != model.Band24 || c.Channel != 11 || c.SignalDBm != -60 || device(t, s, c.DeviceKey).Name != "printer" {
		t.Errorf("client %+v", c)
	}
	if len(s.FDB) != 1 || s.FDB[0].Port != "Gi0" {
		t.Errorf("only what is on the cable belongs in the MAC table: %+v", s.FDB)
	}
}

func TestCiscoOS(t *testing.T) {
	for descr, want := range map[string]string{
		"Cisco IOS Software, C2960X Software (C2960X-UNIVERSALK9-M), Version 15.2(7)E7, RELEASE SOFTWARE (fc2)":               "IOS 15.2(7)E7",
		"Cisco IOS Software [Cupertino], Catalyst L3 Switch Software (CAT9K_IOSXE), Version 17.9.4a, RELEASE SOFTWARE (fc3)":  "IOS XE 17.9.4a",
		"Cisco IOS Software, IOS-XE Software, Catalyst L3 Switch Software (CAT3K_CAA-UNIVERSALK9-M), Version 03.07.05E RELEA": "IOS XE 03.07.05E",
		"Cisco NX-OS(tm) nxos.7.0.3.I7.8.bin, Software (nxos), Version 7.0(3)I7(8), RELEASE SOFTWARE Copyright":               "NX-OS 7.0(3)I7(8)",
		"Cisco Internetwork Operating System Software IOS (tm) C2950 Software, Version 12.1(22)EA14, RELEASE":                 "IOS 12.1(22)EA14",
		"CBS350-24P-4G 24-Port Gigabit PoE Managed Switch with 4 Gigabit Uplinks":                                             " ",
	} {
		if n, v := ciscoOS(descr); n+" "+v != want {
			t.Errorf("%q → %q %q, want %q", descr, n, v, want)
		}
	}
}

// A small business switch lists the ports of every switch that could be stacked with it, all "not present".
func TestCiscoGhostPorts(t *testing.T) {
	w := Walk{sysDescr: text1("CBS350-8P-2G 8-Port Gigabit PoE Managed Switch"), sysObjectID: {Type: 'o', Str: ".1.3.6.1.4.1.9.6.1.1004.8.5"}}
	for unit := 1; unit <= 4; unit++ {
		for p := 1; p <= 10; p++ {
			n := (unit-1)*100 + p
			w[fmt.Sprintf("%s.%d", ifName, n)] = text1(fmt.Sprintf("gi%d/0/%d", unit, p))
			w[fmt.Sprintf("%s.%d", ifType, n)] = Value{Type: 'i', Int: 6}
			oper := int64(2)
			if unit > 1 {
				oper = 6
			}
			w[fmt.Sprintf("%s.%d", ifOperStatus, n)] = Value{Type: 'i', Int: oper}
		}
	}
	s, err := Parse("t", collector.Raw{WalkFile: w.Encode()})
	if err != nil || len(s.Interfaces) != 10 || s.Devices[0].Model != "CBS350-8P-2G" {
		t.Fatalf("%v: %d ports, %+v", err, len(s.Interfaces), s.Devices)
	}
}

// stratix is what an industrial switch says of itself and its ports: ifIndex → name, and ifOperStatus.
func stratix(code string, ports map[int]string, oper map[int]int64) Walk {
	w := Walk{sysDescr: text1("Cisco IOS Software [Dublin], IE3x00 Switch Software (IE3x00-UNIVERSALK9-M), Version 17.12.4, RELEASE SOFTWARE (fc1)"),
		sysObjectID:             {Type: 'o', Str: ".1.3.6.1.4.1.9.1.2977"},
		entPhysicalClass + ".1": {Type: 'i', Int: 3}, entPhysicalModelName + ".1": text1(code), entPhysicalMfgName + ".1": text1("Cisco Systems, Inc.")}
	for n, name := range ports {
		w[fmt.Sprintf("%s.%d", ifName, n)] = text1(name)
		w[fmt.Sprintf("%s.%d", ifType, n)] = Value{Type: 'i', Int: 6}
		w[fmt.Sprintf("%s.%d", ifOperStatus, n)] = Value{Type: 'i', Int: cmp.Or(oper[n], 2)}
	}
	return w
}

// A Stratix is Rockwell Automation's, and keeps its empty cages: they are "not present" beside ports that are. A module
// with nothing present isn't fitted, and the port to the switch's own apps is no socket (decision 0195).
func TestStratix(t *testing.T) {
	w := stratix("1783-MMS10AR", map[int]string{1: "Gi1/1", 2: "Gi1/2", 3: "Gi1/3", 4: "Gi1/4", 5: "Ap1/1", 6: "Gi2/1", 7: "Gi2/2", 8: "Gi3/1", 9: "Gi3/2"},
		map[int]int64{1: 6, 2: 6, 3: 1, 5: 1, 6: 1, 7: 6, 8: 6, 9: 6})
	s, err := Parse("t", collector.Raw{WalkFile: w.Encode()})
	if err != nil {
		t.Fatal(err)
	}
	if d := s.Devices[0]; d.Vendor != "Rockwell Automation" || d.Model != "1783-MMS10AR" || d.OS != "IOS XE" {
		t.Errorf("switch: %+v", d)
	}
	var ports []string
	for _, i := range s.Interfaces {
		if i.Kind.IsPhysical() {
			ports = append(ports, fmt.Sprintf("%d %s", i.PortIndex, i.Name))
		}
	}
	if want := []string{"1 Gi1/1", "2 Gi1/2", "3 Gi1/3", "4 Gi1/4", "5 Gi2/1", "6 Gi2/2"}; !slices.Equal(ports, want) {
		t.Errorf("ports %q", ports)
	}
}

func text1(s string) Value { return Value{Type: 's', Bytes: []byte(s)} }

// --- reading, against an agent on this machine ---

// agent answers GETNEXT and GETBULK over UDP from one walk per community, like a switch: a community it doesn't know gets
// no answer.
type agent struct {
	walks map[string]Walk
	// live, if set, answers instead of walks: what the device has at the time of this request. Called with mu held.
	live  func(at string) Walk
	mu    sync.Mutex
	asked map[string]int
}

func (a *agent) start(t *testing.T) string {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	a.asked = map[string]int{}
	sorted := map[string][]string{}
	for k, w := range a.walks {
		for oid := range w {
			sorted[k] = append(sorted[k], oid)
		}
		sort.Slice(sorted[k], func(i, j int) bool { return oidLess(sorted[k][i], sorted[k][j]) })
	}
	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, from, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			dec := gosnmp.GoSNMP{Version: gosnmp.Version2c}
			req, err := dec.SnmpDecodePacket(slices.Clone(buf[:n]))
			if err != nil || len(req.Variables) == 0 {
				continue
			}
			a.mu.Lock()
			a.asked[req.Community]++
			a.mu.Unlock()
			at := req.Variables[0].Name
			w, ok := a.walks[req.Community]
			oids := sorted[req.Community]
			if a.live != nil {
				a.mu.Lock()
				w, ok = a.live(at), true
				a.mu.Unlock()
				oids = slices.SortedFunc(maps.Keys(w), func(x, y string) int {
					if oidLess(x, y) {
						return -1
					}
					return 1
				})
			}
			if !ok {
				continue
			}
			i := sort.Search(len(oids), func(i int) bool { return oidLess(at, oids[i]) })
			many := 1
			if req.PDUType == gosnmp.GetBulkRequest {
				many = int(req.MaxRepetitions)
			}
			if req.PDUType == gosnmp.GetRequest {
				i = len(oids)
			}
			var vars []gosnmp.SnmpPDU
			for ; i < len(oids) && len(vars) < many; i++ {
				vars = append(vars, pdu(oids[i], w[oids[i]]))
			}
			if len(vars) == 0 {
				vars = append(vars, gosnmp.SnmpPDU{Name: at, Type: gosnmp.EndOfMibView})
			}
			res := gosnmp.SnmpPacket{Version: gosnmp.Version2c, Community: req.Community, PDUType: gosnmp.GetResponse, RequestID: req.RequestID, Variables: vars}
			if b, err := res.MarshalMsg(); err == nil {
				_, _ = c.WriteTo(b, from)
			}
		}
	}()
	return c.LocalAddr().String()
}

func pdu(oid string, v Value) gosnmp.SnmpPDU {
	p := gosnmp.SnmpPDU{Name: oid}
	switch v.Type {
	case 's', 'x':
		p.Type, p.Value = gosnmp.OctetString, v.Bytes
	case 'i':
		p.Type, p.Value = gosnmp.Integer, int(v.Int)
	case 'u':
		p.Type, p.Value = gosnmp.Gauge32, uint32(v.Uint) //nolint:gosec // fixtures hold no counters beyond 32 bits
	case 'o':
		p.Type, p.Value = gosnmp.ObjectIdentifier, v.Str
	case 'a':
		p.Type, p.Value = gosnmp.IPAddress, v.Str
	}
	return p
}

func fixtureWalk(t *testing.T, dir, file string) Walk {
	t.Helper()
	raw, err := collector.ReadRaw("../../../testdata/snmp/" + dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := ParseWalk(raw[file])
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func readerFor(t *testing.T, addr string) *Collector {
	t.Helper()
	c, err := New(config.SNMP{Name: "sw", Enabled: true, Target: addr, Version: "v2c", Community: "public"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func collectFrom(t *testing.T, addr string) *collector.Snapshot {
	t.Helper()
	return read(t, readerFor(t, addr))
}

func read(t *testing.T, c *Collector) *collector.Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	s, err := c.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Each VLAN in use is asked for under its own community, and what comes back is what the fixture's files hold.
func TestFetchCiscoVLANs(t *testing.T) {
	const dir = "synthetic-cisco-catalyst"
	a := &agent{walks: map[string]Walk{"public": fixtureWalk(t, dir, WalkFile), "public@20": fixtureWalk(t, dir, "vlan-20.txt"),
		"public@30": {}, "public@1100": {}}}
	got, want := collectFrom(t, a.start(t)), load(t, dir)
	if len(got.Warnings) != 0 {
		t.Errorf("warnings %v", got.Warnings)
	}
	if fmt.Sprint(got.FDB) != fmt.Sprint(want.FDB) || len(got.Neighbors) != len(want.Neighbors) || len(got.Interfaces) != len(want.Interfaces) {
		t.Errorf("read %+v\nwant %+v", got.FDB, want.FDB)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, c := range []string{"public@1", "public@99", "public@1002", "public@1005"} {
		if a.asked[c] > 0 {
			t.Errorf("asked %s: VLAN 1 is the plain table, 99 isn't in use and the others are reserved", c)
		}
	}
}

// A switch that answers for no VLAN is still read, says why its devices have no cable, and isn't waited for VLAN by VLAN.
func TestFetchCiscoVLANsRefused(t *testing.T) {
	t.Parallel() // it waits for answers that don't come
	w := fixtureWalk(t, "synthetic-cisco-catalyst", WalkFile)
	for v := 200; v < 230; v++ {
		w[fmt.Sprintf("%s.1.%d", vtpVlanState, v)] = Value{Type: 'i', Int: 1}
	}
	a := &agent{walks: map[string]Walk{"public": w}}
	c := readerFor(t, a.start(t))
	s := read(t, c)
	start := time.Now()
	again := read(t, c)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("the second read asked again and took %s", took)
	}
	if !slices.Equal(again.Warnings, s.Warnings) {
		t.Errorf("warnings changed from %q to %q", s.Warnings, again.Warnings)
	}
	if len(s.FDB) != 2 || len(s.Neighbors) != 4 {
		t.Errorf("the rest: %d MACs, %d neighbours", len(s.FDB), len(s.Neighbors))
	}
	if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "outside VLAN 1") {
		t.Errorf("warnings %q", s.Warnings)
	}
}

// One VLAN without an answer costs the others nothing.
func TestFetchCiscoOneVLANQuiet(t *testing.T) {
	t.Parallel()
	const dir = "synthetic-cisco-catalyst"
	a := &agent{walks: map[string]Walk{"public": fixtureWalk(t, dir, WalkFile), "public@20": fixtureWalk(t, dir, "vlan-20.txt"), "public@1100": {}}}
	s := collectFrom(t, a.start(t))
	if len(s.FDB) != len(load(t, dir).FDB) || len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "VLAN 30: no answer") {
		t.Errorf("%d MACs, warnings %q", len(s.FDB), s.Warnings)
	}
}

// A controller's Wi-Fi tables are read once it named an access point.
func TestFetchCiscoController(t *testing.T) {
	a := &agent{walks: map[string]Walk{"public": fixtureWalk(t, "synthetic-cisco-controller", WalkFile)}}
	if s := collectFrom(t, a.start(t)); len(s.WiFi) != 2 || len(s.Warnings) != 0 {
		t.Errorf("wifi %+v warnings %v", s.WiFi, s.Warnings)
	}
}

// Scrubbing leaves nothing of a recording's own addresses in it, in values and in table indices.
func TestScrubCisco(t *testing.T) {
	for _, dir := range []string{"synthetic-cisco-catalyst", "synthetic-cisco-controller", "synthetic-cisco-aironet"} {
		out := string(Scrub(fixtureWalk(t, dir, WalkFile), tagMapper{}).Encode())
		for _, own := range []string{"02000000", ".2.0.0.", " a 10.", "0a0000", "0a0014", "ap-hall", "ap-shed", "sw-attic", "SEP0", "SN-SYN", "printer"} {
			for line := range strings.SplitSeq(out, "\n") {
				if strings.Contains(line, own) {
					t.Errorf("%s: %q is still in %q", dir, own, line)
				}
			}
		}
	}
}

// tagMapper replaces everything with something the fixtures don't hold.
type tagMapper struct{}

func (tagMapper) MAC(string) string        { return "ff:ff:ff:00:00:01" }
func (tagMapper) IP(string) string         { return "192.0.2.9" }
func (tagMapper) Name(string) string       { return "x" }
func (tagMapper) Label(string) string      { return "l" }
func (tagMapper) Serial(string) string     { return "s" }
func (tagMapper) FreeText(s string) string { return "t" }
