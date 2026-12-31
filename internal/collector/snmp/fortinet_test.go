package snmp

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestFortiTrunks(t *testing.T) {
	for text, want := range map[string][]fortiTrunk{
		"TRUNK-A: port25  port26 ::TRUNK-B: port27 ::": {{"TRUNK-A", []string{"port25", "port26"}}, {"TRUNK-B", []string{"port27"}}},
		"to: core: port1 ::":                           {{"to: core", []string{"port1"}}},
		"EMPTY: ::TRUNK-B: port27 ::":                  {{"TRUNK-B", []string{"port27"}}},
		"TRUNK-A: port25  port26 ::TRUNK-B: port2":     {{"TRUNK-A", []string{"port25", "port26"}}}, // cut short: port2 or port27?
		"TRUNK-A: port25":                              nil,
		"no trunks":                                    nil,
		"":                                             nil,
	} {
		if got := fortiTrunks(text); !reflect.DeepEqual(got, want) {
			t.Errorf("fortiTrunks(%q) = %v, want %v", text, got, want)
		}
	}
}

// The recorded FortiSwitches: their trunks are bonds with their ports in them, and
// a neighbour heard on a trunk is reported on the trunk, which is all they say.
func TestFortiSwitchRecorded(t *testing.T) {
	for dir, want := range map[string]struct {
		bonds, nbrs []string
	}{
		"fortiswitch-124g-8.0.0": {
			bonds: []string{"label-01 10000: port30", "label-02 20000: port25 port26", "label-03 10000: port27"},
			nbrs: []string{
				"label-01 → 02:00:00:00:00:1f x4 []",
				"label-02 → 02:00:00:00:00:07 port25 [10.0.1.11]",
				"label-02 → 02:00:00:00:00:07 port26 [10.0.1.11]",
				"label-03 → 02:00:00:00:00:18 port25 [10.0.1.12]",
			},
		},
		// Its table of the neighbours' addresses counts them differently, so no
		// address is known to be a neighbour's.
		"fortiswitch-124g-fpoe-8.0.0": {
			bonds: []string{"label-03 10000: port27", "label-08 20000: port25 port26", "label-19 10000: port29"},
			nbrs: []string{
				"label-03 → 02:00:00:00:00:18 port26 []",
				"label-08 → 02:00:00:00:00:0c port25 []",
				"label-08 → 02:00:00:00:00:0c port26 []",
				"label-19 → 02:00:00:00:00:39 port25 []",
				"port28 → 02:00:00:00:00:23 Gi2/1 []",
			},
		},
	} {
		s := load(t, dir)
		members := map[string][]string{}
		for _, i := range s.Interfaces {
			if i.BondParent != "" {
				members[i.BondParent] = append(members[i.BondParent], i.Name)
			}
		}
		var bonds, nbrs []string
		for _, i := range s.Interfaces {
			if i.Kind == model.IfBond {
				slices.Sort(members[i.Name])
				bonds = append(bonds, fmt.Sprintf("%s %d: %s", i.Name, i.SpeedMbps, strings.Join(members[i.Name], " ")))
			}
		}
		for _, n := range s.Neighbors {
			nbrs = append(nbrs, fmt.Sprintf("%s → %s %s %v", n.LocalPort, n.ChassisID, n.PortID, n.MgmtIPs))
		}
		slices.Sort(bonds)
		slices.Sort(nbrs)
		if !slices.Equal(bonds, want.bonds) {
			t.Errorf("%s bonds:\n got %q\nwant %q", dir, bonds, want.bonds)
		}
		if !slices.Equal(nbrs, want.nbrs) {
			t.Errorf("%s neighbours:\n got %q\nwant %q", dir, nbrs, want.nbrs)
		}
		ports := 0
		for _, i := range s.Interfaces {
			if i.Kind.IsPhysical() {
				ports++
				if strings.HasPrefix(i.Name, "internal") {
					t.Errorf("%s: %s is a port, want the switch's own address", dir, i.Name)
				}
			}
		}
		var counted []string
		for _, x := range s.Traffic {
			if x.In == 0 || x.Out == 0 {
				t.Errorf("%s: %+v", dir, x)
			}
			counted = append(counted, x.Port)
		}
		var trunked []string
		for _, m := range members {
			trunked = append(trunked, m...)
		}
		slices.Sort(trunked)
		slices.Sort(counted)
		if !slices.Equal(counted, trunked) {
			t.Errorf("%s: traffic of %q, want the ports in trunks: %q", dir, counted, trunked)
		}
		if ports != 30 {
			t.Errorf("%s: %d ports, want 30", dir, ports)
		}
		if d := s.Devices[0]; d.Vendor != "Fortinet" || model.MustMAC(d.ChassisID) == "" {
			t.Errorf("%s: vendor %q, chassis %q", dir, d.Vendor, d.ChassisID)
		}
	}
}

// The trunk list is read from a FortiSwitch, and only from one: a FortiGate, whose
// numbers are under another branch, isn't asked.
func TestFetchFortiTrunks(t *testing.T) {
	sw, gate := fixtureWalk(t, "fortiswitch-124g-8.0.0", WalkFile), fixtureWalk(t, "fortigate-120g-8.0.3", WalkFile)
	gate[fswTrunks] = sw[fswTrunks]
	for name, c := range map[string]struct {
		walk Walk
		want bool
	}{"FortiSwitch": {sw, true}, "FortiGate": {gate, false}} {
		a := &agent{walks: map[string]Walk{"public": c.walk}}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		raw, err := readerFor(t, a.start(t)).Fetch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(raw[WalkFile]), fswTrunks+" "); got != c.want {
			t.Errorf("%s: trunk list read: %v, want %v", name, got, c.want)
		}
		if missing, ok := raw["_missing.txt"]; ok {
			t.Errorf("%s: not read: %s", name, missing)
		}
	}
}

// The factory address is left out where a device only still has it, and kept where it is used.
func TestFortiFactoryAddress(t *testing.T) {
	const factory = "192.168.1.99"
	type on map[string]int // address → ifIndex
	// In the recordings 32 is a FortiSwitch's "internal" (up), and 1 a FortiGate's "mgmt".
	for name, c := range map[string]struct {
		dir, target string
		addrs       on
		mask        string
		change      Walk
		want        []string
	}{
		"second address of internal": {addrs: on{"10.0.1.10": 32, factory: 32}, want: []string{"10.0.1.10"}},
		"port without a cable": {dir: "fortigate-120g-8.0.3", addrs: on{"10.0.1.10": 2, factory: 1},
			change: Walk{ifOperStatus + ".1": {Type: 'i', Int: 2}}, want: []string{"10.0.1.10"}},
		"port with a cable": {dir: "fortigate-120g-8.0.3", addrs: on{"10.0.1.10": 2, factory: 1},
			change: Walk{ifOperStatus + ".1": {Type: 'i', Int: 1}, ifAdminStatus + ".1": {Type: 'i', Int: 1}},
			want:   []string{"10.0.1.10", factory}},
		"read at it":              {target: factory, addrs: on{"10.0.1.10": 32, factory: 32}, want: []string{"10.0.1.10", factory}},
		"the only address":        {addrs: on{factory: 32}, want: []string{factory}},
		"in that network":         {addrs: on{"192.168.1.20": 32, factory: 32}, want: []string{"192.168.1.20", factory}},
		"another mask":            {mask: "255.255.0.0", addrs: on{"10.0.1.10": 32, factory: 32}, want: []string{"10.0.1.10", factory}},
		"interface not in IF-MIB": {addrs: on{"10.0.1.10": 32, factory: 999}, want: []string{"10.0.1.10", factory}},
		"another vendor": {addrs: on{"10.0.1.10": 32, factory: 32}, change: Walk{sysObjectID: {Type: 'o', Str: ".1.3.6.1.4.1.99999.1"}},
			want: []string{"10.0.1.10", factory}},
	} {
		w := fixtureWalk(t, cmp.Or(c.dir, "fortiswitch-124g-8.0.0"), WalkFile)
		for ip, n := range c.addrs {
			w[ipAdEntIfIndex+"."+ip] = Value{Type: 'i', Int: int64(n)}
			w[ipAdEntNetMask+"."+ip] = Value{Type: 'a', Str: cmp.Or(c.mask, "255.255.255.0")}
		}
		maps.Copy(w, c.change)
		s, err := Parse("t", collector.Raw{WalkFile: w.Encode(), TargetFile: []byte(cmp.Or(c.target, "10.0.1.10"))})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, a := range s.Addresses {
			got = append(got, a.IP)
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: addresses %q, want %q", name, got, c.want)
		}
	}
}

// An address in an index, with its length before it and without.
func TestRemManAddr(t *testing.T) {
	for idx, want := range map[string]string{
		"9.33.1.1.4.10.0.0.7":                           "10.0.0.7",
		"9.33.1.1.10.0.0.7":                             "10.0.0.7",
		"9.30.3.2.16.253.0.0.0.0.0.0.0.0.0.0.0.0.0.0.1": "fd00::1",
		"9.33.1.1.5.10.0.0.7":                           "invalid IP",
		"9.33.1.1.4.10.0.0.300":                         "invalid IP",
		"9.33.1.6.2.0.0.0.0.7":                          "invalid IP", // a MAC (subtype 6)
		"9.33.1":                                        "invalid IP",
	} {
		if ip, _ := remManAddr(arcs(idx)); ip.String() != want {
			t.Errorf("remManAddr(%s) = %s, want %s", idx, ip, want)
		}
	}
}

// fakeMapper6 maps IPv6 addresses too.
type fakeMapper6 struct{ fakeMapper }

func (m fakeMapper6) IP(r string) string {
	if strings.Contains(r, ":") {
		return "fd00::9"
	}
	return m.fakeMapper.IP(r)
}

// What a FortiSwitch identifies itself and others with, in the forms it uses, does
// not get through the scrubber.
func TestScrubFortiSwitch(t *testing.T) {
	s := func(v string) Value { return Value{Type: 's', Bytes: []byte(v)} }
	n := func(v int64) Value { return Value{Type: 'i', Int: v} }
	got := Scrub(Walk{
		fswTrunks:               s("S124GN0000000001-0: port25  port26 ::uplink: port30 ::S124"),
		lldpLocChassisIDSubtype: n(4),
		lldpLocChassisID:        s("02:00:00:33:44:55"),
		lldpRemManAddrIfSubtype + ".9.33.1.1.192.168.7.8":                              n(2),
		lldpRemManAddrIfSubtype + ".9.33.2.1.4.192.168.7.8":                            n(2),
		lldpRemManAddrIfSubtype + ".9.33.3.2.16.32.1.13.184.0.66.0.1.0.0.0.0.0.0.0.16": n(2),
	}, fakeMapper6{})
	want := Walk{
		fswTrunks:               s("label-x: label-x  label-x ::label-x: label-x ::label-x"),
		lldpLocChassisIDSubtype: n(4),
		lldpLocChassisID:        s("02:00:00:aa:44:55"),
		lldpRemManAddrIfSubtype + ".9.33.1.1.10.9.7.8":                             n(2),
		lldpRemManAddrIfSubtype + ".9.33.2.1.4.10.9.7.8":                           n(2),
		lldpRemManAddrIfSubtype + ".9.33.3.2.16.253.0.0.0.0.0.0.0.0.0.0.0.0.0.0.9": n(2),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("scrubbed:\n got %s\nwant %s", got.Encode(), want.Encode())
	}
}

// A FortiSwitch numbers the rows of its MAC table and of its bridge ports (seen on
// FortiSwitchOS, 2026-12-29), where the MIB has the MAC and the bridge port as the index.
// A port in a trunk has no row, so the numbers run apart; a trunk's bridge port is 32768 and up.
// The native VLANs go by the row.
func TestFortiSwitchMACTable(t *testing.T) {
	w := fixtureWalk(t, "fortiswitch-124g-8.0.0", WalkFile)
	for i, r := range []struct{ row, bridge, port, pvid int64 }{{22, 23, 23, 10}, {23, 24, 24, 20}, {29, 32768, 33, 30}} {
		w[fmt.Sprintf("%s.%d", dot1dBasePort, r.row)] = Value{Type: 'i', Int: r.bridge}
		w[fmt.Sprintf("%s.%d", dot1dBasePortIfIndex, r.row)] = Value{Type: 'i', Int: r.port}
		w[fmt.Sprintf("%s.%d", dot1qPvid, r.row)] = Value{Type: 'u', Uint: uint64(r.pvid)}
		n := i + 1
		w[fmt.Sprintf("%s.%d", dot1dTpFdbAddress, n)] = Value{Type: 'x', Bytes: []byte{2, 0, 0, 0, 0xaa, byte(n)}}
		w[fmt.Sprintf("%s.%d", dot1dTpFdbPort, n)] = Value{Type: 'i', Int: r.bridge}
		w[fmt.Sprintf("%s.%d", dot1dTpFdbStatus, n)] = Value{Type: 'i', Int: 3}
	}
	w[dot1dTpFdbAddress+".4"] = Value{Type: 'x', Bytes: []byte{2, 0, 0, 0, 0xaa, 4}} // the switch's own
	w[dot1dTpFdbPort+".4"], w[dot1dTpFdbStatus+".4"] = Value{Type: 'i', Int: 23}, Value{Type: 'i', Int: 4}
	s, err := Parse("sw", collector.Raw{WalkFile: w.Encode()})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range s.FDB {
		got = append(got, e.Port+" "+e.MAC)
	}
	slices.Sort(got)
	if want := []string{"label-02 02:00:00:00:aa:03", "port23 02:00:00:00:aa:01", "port24 02:00:00:00:aa:02"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	for name, want := range map[string]int{"port23": 10, "port24": 20, "label-02": 30} {
		if p := iface(t, s, name); p.NativeVLAN != want {
			t.Errorf("%s: native VLAN %d, want %d", name, p.NativeVLAN, want)
		}
	}
	if s.Devices[0].Kind != model.KindSwitch {
		t.Errorf("kind %s", s.Devices[0].Kind)
	}
}

// fortiMACs is a FortiSwitch with these MAC table rows (last byte of the MAC, bridge port), numbered from 1.
func fortiMACs(base Walk, rows ...[2]int) Walk {
	w := maps.Clone(base)
	for i, r := range rows {
		w[fmt.Sprintf("%s.%d", dot1dTpFdbAddress, i+1)] = Value{Type: 'x', Bytes: []byte{2, 0, 0, 0, 0xaa, byte(r[0])}}
		w[fmt.Sprintf("%s.%d", dot1dTpFdbPort, i+1)] = Value{Type: 'i', Int: int64(r[1])}
		w[fmt.Sprintf("%s.%d", dot1dTpFdbStatus, i+1)] = Value{Type: 'i', Int: 3}
	}
	return w
}

// An entry that comes or goes while the MAC table is read shifts its rows: no MAC may end
// up on its neighbour's port (seen on FortiSwitchOS, 2026-12-30: a device on Wi-Fi drawn on the port of another).
func TestFortiSwitchMACTableChangesWhileRead(t *testing.T) {
	base := fixtureWalk(t, "fortiswitch-124g-8.0.0", WalkFile)
	for i, r := range [][2]int64{{23, 23}, {24, 24}, {32768, 33}} {
		base[fmt.Sprintf("%s.%d", dot1dBasePort, i+1)] = Value{Type: 'i', Int: r[0]}
		base[fmt.Sprintf("%s.%d", dot1dBasePortIfIndex, i+1)] = Value{Type: 'i', Int: r[1]}
	}
	// 1 is what expires, 2 is on port23, 3 is somewhere behind the trunk.
	full := fortiMACs(base, [2]int{1, 24}, [2]int{2, 23}, [2]int{3, 32768})
	less := fortiMACs(base, [2]int{2, 23}, [2]int{3, 32768})
	under := func(at, col string) bool { return at == col || strings.HasPrefix(at, col+".") }

	addressReads := 0
	a := &agent{live: func(string) Walk { return full }}
	c := readerFor(t, a.start(t))
	scan := func(what string, live func(at string) Walk, wantWarning string, want ...string) {
		t.Helper()
		a.mu.Lock()
		addressReads = 0
		a.live = func(at string) Walk {
			if at == dot1dTpFdbAddress {
				addressReads++
			}
			return live(at)
		}
		a.mu.Unlock()
		s := read(t, c)
		var got []string
		for _, e := range s.FDB {
			got = append(got, e.Port+" "+e.MAC)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", what, got, want)
		}
		if w := strings.Join(s.Warnings, "\n"); (wantWarning == "") != (w == "") || !strings.Contains(w, wantWarning) {
			t.Errorf("%s: warnings %q, want %q", what, w, wantWarning)
		}
	}

	never := func(at string) Walk { // another table each time the addresses are read
		if under(at, dot1dTpFdbAddress) && addressReads%2 == 1 {
			return less
		}
		return full
	}
	still := []string{"label-02 02:00:00:00:aa:03", "port23 02:00:00:00:aa:02", "port24 02:00:00:00:aa:01"}
	scan("never still, nothing to go by", never, "left out of this scan")
	scan("changed once", func(at string) Walk { // 1 expires between the ports and the addresses
		if addressReads == 0 {
			return full
		}
		return less
	}, "", "label-02 02:00:00:00:aa:03", "port23 02:00:00:00:aa:02")
	scan("still", func(string) Walk { return full }, "", still...)
	a.mu.Lock()
	if addressReads != 2 {
		t.Errorf("a table that holds still had its addresses read %d times, want 2", addressReads)
	}
	a.mu.Unlock()
	scan("never still, after a good one", never, "earlier scan", still...)
}
