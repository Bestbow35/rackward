package snmp_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/snmp"
	"github.com/Bestbow35/rackward/internal/correlate"
)

// Junos puts LLDP on logical units: lldpLocPortId is the ifIndex of
// "ge-0/0/11.0" (not of "ge-0/0/11"), and that bare number is what the
// neighbour learns as the remote port ID.
type junosPort struct {
	physIndex, unitIndex int
	name                 string
	peer, peerPort       int // peer switch number and its unit ifIndex
}

func junosSwitch(t *testing.T, n int, ports ...junosPort) *collector.Snapshot {
	t.Helper()
	w := snmp.Walk{}
	str := func(oid, s string) { w[oid] = snmp.Value{Type: 'x', Bytes: []byte(s)} }
	num := func(oid string, v int) { w[oid] = snmp.Value{Type: 'i', Int: int64(v)} }
	mac := func(oid string, sw int) { w[oid] = snmp.Value{Type: 'x', Bytes: []byte{2, 0, 0, 0, 0, byte(sw)}} }
	str(".1.3.6.1.2.1.1.1.0", "Juniper Networks, Inc. ex2200-c-12p-2g, kernel JUNOS 12.3R12")
	w[".1.3.6.1.2.1.1.2.0"] = snmp.Value{Type: 'o', Str: ".1.3.6.1.4.1.2636.1.1.1.2.44"}
	str(".1.3.6.1.2.1.1.5.0", fmt.Sprintf("sw%d", n))
	num(".1.0.8802.1.1.2.1.3.1.0", 4)
	mac(".1.0.8802.1.1.2.1.3.2.0", n)
	for i, p := range ports {
		for idx, f := range map[int]struct {
			name string
			typ  int
		}{p.physIndex: {p.name, 6}, p.unitIndex: {p.name + ".0", 53}} {
			str(fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.1.%d", idx), f.name)
			num(fmt.Sprintf(".1.3.6.1.2.1.2.2.1.3.%d", idx), f.typ)
			num(fmt.Sprintf(".1.3.6.1.2.1.2.2.1.8.%d", idx), 1)
		}
		num(fmt.Sprintf(".1.0.8802.1.1.2.1.3.7.1.2.%d", p.unitIndex), 7)
		str(fmt.Sprintf(".1.0.8802.1.1.2.1.3.7.1.3.%d", p.unitIndex), fmt.Sprint(p.unitIndex))
		rem := func(col int) string { return fmt.Sprintf(".1.0.8802.1.1.2.1.4.1.1.%d.1.%d.%d", col, p.unitIndex, i+1) }
		num(rem(4), 4)
		mac(rem(5), p.peer)
		num(rem(6), 7)
		str(rem(7), fmt.Sprint(p.peerPort))
		str(rem(9), fmt.Sprintf("sw%d", p.peer))
	}
	s, err := snmp.Parse(fmt.Sprintf("sw%d", n), collector.Raw{snmp.WalkFile: w.Encode(), snmp.TargetFile: []byte(fmt.Sprintf("10.0.0.%d\n", n))})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestJunosLLDPOnLogicalUnits(t *testing.T) {
	a := junosSwitch(t, 1,
		junosPort{528, 529, "ge-0/1/0", 2, 527},
		junosPort{530, 531, "ge-0/1/1", 2, 529})
	b := junosSwitch(t, 2,
		junosPort{526, 527, "ge-0/1/0", 1, 529},
		junosPort{528, 529, "ge-0/1/1", 1, 531})

	var local []string
	for _, n := range a.Neighbors {
		local = append(local, n.LocalPort)
	}
	slices.Sort(local)
	if !slices.Equal(local, []string{"ge-0/1/0", "ge-0/1/1"}) {
		t.Errorf("local ports: %v, want the physical ports", local)
	}

	r := correlate.Correlate([]*collector.Snapshot{a, b})
	var links []string
	for _, l := range r.Links {
		x := r.Device(l.A.DeviceID).Name + ":" + l.A.Interface
		y := r.Device(l.B.DeviceID).Name + ":" + l.B.Interface
		if y < x {
			x, y = y, x
		}
		links = append(links, fmt.Sprintf("%s-%s %d", x, y, l.Confidence))
	}
	slices.Sort(links)
	want := []string{"sw1:ge-0/1/0-sw2:ge-0/1/0 100", "sw1:ge-0/1/1-sw2:ge-0/1/1 100"}
	if !slices.Equal(links, want) {
		t.Errorf("links:\n got %q\nwant %q", links, want)
	}
}

// Bridge ports and LAG members are logical units too: MAC table entries,
// VLANs and LAG membership belong to the port (or aggregate) under them.
func TestJunosBridgeAndLAGOnLogicalUnits(t *testing.T) {
	w := snmp.Walk{}
	num := func(oid string, v int) { w[oid] = snmp.Value{Type: 'i', Int: int64(v)} }
	str := func(oid, s string) { w[oid] = snmp.Value{Type: 'x', Bytes: []byte(s)} }
	str(".1.3.6.1.2.1.1.1.0", "Juniper Networks, Inc. ex2200-c-12p-2g")
	w[".1.3.6.1.2.1.1.2.0"] = snmp.Value{Type: 'o', Str: ".1.3.6.1.4.1.2636.1.1.1.2.44"}
	for idx, i := range map[int]struct {
		name string
		typ  int
	}{504: {"ge-0/0/0", 6}, 505: {"ge-0/0/0.0", 53}, 528: {"ge-0/1/0", 6}, 529: {"ge-0/1/0.0", 53}, 533: {"ae0", 161}, 534: {"ae0.0", 161}} {
		str(fmt.Sprintf(".1.3.6.1.2.1.31.1.1.1.1.%d", idx), i.name)
		num(fmt.Sprintf(".1.3.6.1.2.1.2.2.1.3.%d", idx), i.typ)
	}
	num(".1.3.6.1.2.1.17.1.4.1.2.1", 534)
	num(".1.3.6.1.2.1.17.1.4.1.2.513", 505)
	num(".1.3.6.1.2.1.17.7.1.4.5.1.1.513", 7)
	num(".1.2.840.10006.300.43.1.2.1.1.13.529", 533)
	num(".1.3.6.1.2.1.17.4.3.1.2.2.0.0.0.0.10", 513)
	num(".1.3.6.1.2.1.17.4.3.1.2.2.0.0.0.0.11", 1)
	s, err := snmp.Parse("sw", collector.Raw{snmp.WalkFile: w.Encode()})
	if err != nil {
		t.Fatal(err)
	}
	var fdb []string
	for _, e := range s.FDB {
		fdb = append(fdb, e.Port)
	}
	slices.Sort(fdb)
	if !slices.Equal(fdb, []string{"ae0", "ge-0/0/0"}) {
		t.Errorf("MAC table ports: %v", fdb)
	}
	for _, i := range s.Interfaces {
		switch i.Name {
		case "ge-0/0/0":
			if i.NativeVLAN != 7 {
				t.Errorf("ge-0/0/0 native VLAN %d, want 7", i.NativeVLAN)
			}
		case "ge-0/1/0":
			if i.BondParent != "ae0" {
				t.Errorf("ge-0/1/0 bond parent %q, want ae0", i.BondParent)
			}
		case "ge-0/1/0.0":
			if i.BondParent != "" {
				t.Errorf("the unit is not a LAG member itself: %q", i.BondParent)
			}
		}
	}
}
