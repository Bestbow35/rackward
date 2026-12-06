package snmp

import (
	"fmt"
	"maps"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

// carriers: which port each logical interface stands for, from ifStackTable
// or, without it, the "<port>.<n>" name.
func TestCarriers(t *testing.T) {
	type ifc struct {
		name string
		kind model.InterfaceKind
	}
	rows := map[int]*ifRow{}
	for idx, i := range map[int]ifc{
		1: {"ge-0/0/0", model.IfEthernet}, 2: {"ge-0/0/0.0", model.IfVirtual},
		3: {"ge-0/0/1", model.IfEthernet}, 4: {"unit-on-ge1", model.IfVirtual},
		5: {"ae0", model.IfBond}, 6: {"ae0.0", model.IfBond},
		7: {"ge-0/0/2", model.IfEthernet}, // ae1's only member
		8: {"ae1", model.IfBond},
		9: {"vlan.10", model.IfVLAN}, 10: {"br0", model.IfBridge}, // on a bridge of two ports
		11: {"eth0.10", model.IfVLAN}, 12: {"eth0", model.IfEthernet}, // no stack entry: by name
		13: {"1.1", model.IfEthernet}, 14: {"1", model.IfEthernet}, // a physical port is never mapped
		15: {"inactive.0", model.IfVirtual},
		16: {"deep", model.IfVirtual}, 17: {"mid", model.IfVLAN},
	} {
		rows[idx] = &ifRow{index: idx, Interface: model.Interface{Name: i.name, Kind: i.kind}}
	}
	w := Walk{}
	stack := func(hi, lo, status int) {
		w[fmt.Sprintf("%s.%d.%d", ifStackStatus, hi, lo)] = Value{Type: 'i', Int: int64(status)}
	}
	stack(2, 1, 1)
	stack(4, 3, 1)  // the name doesn't say; the stack does
	stack(6, 5, 1)  // a unit of an aggregate → the aggregate
	stack(8, 7, 1)  // an aggregate is not its member, even with one
	stack(9, 10, 1) // VLAN on a bridge: the bridge has two ports under it
	stack(10, 1, 1)
	stack(10, 3, 1)
	stack(15, 7, 2) // notInService: not a layer
	stack(16, 17, 1)
	stack(17, 3, 1) // two layers down

	got := carriers(w, rows)
	want := map[int]int{2: 1, 4: 3, 6: 5, 11: 12, 16: 3, 17: 3}
	if !maps.Equal(got, want) {
		t.Errorf("carriers:\n got %v\nwant %v", got, want)
	}
}

// Without a vendor gate, any agent that reports LLDP on a logical interface
// gets it on the port, and the port takes the advertised local port ID.
func TestLLDPOnLogicalInterfaceAnyVendor(t *testing.T) {
	w := Walk{}
	str := func(oid, s string) { w[oid] = Value{Type: 'x', Bytes: []byte(s)} }
	num := func(oid string, v int) { w[oid] = Value{Type: 'i', Int: int64(v)} }
	str(sysDescr, "some switch")
	w[sysObjectID] = Value{Type: 'o', Str: ".1.3.6.1.4.1.99999.1"}
	for idx, i := range map[int]struct {
		name string
		typ  int
	}{10: {"port1", 6}, 20: {"lldp-unit", 53}} {
		str(fmt.Sprintf("%s.%d", ifName, idx), i.name)
		num(fmt.Sprintf("%s.%d", ifType, idx), i.typ)
	}
	num(ifStackStatus+".20.10", 1)
	num(lldpLocPortIDSubtype+".20", 7)
	str(lldpLocPortID+".20", "20")
	num(lldpRemChassisIDSubtype+".0.20.1", 4)
	w[lldpRemChassisID+".0.20.1"] = Value{Type: 'x', Bytes: []byte{2, 0, 0, 0, 0, 9}}
	num(lldpRemPortIDSubtype+".0.20.1", 5)
	str(lldpRemPortID+".0.20.1", "eth0")

	s, err := Parse("x", map[string][]byte{WalkFile: w.Encode()})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Neighbors) != 1 || s.Neighbors[0].LocalPort != "port1" {
		t.Fatalf("neighbours: %+v, want one on port1", s.Neighbors)
	}
	for _, i := range s.Interfaces {
		if i.Name == "port1" && (len(i.Aliases) != 1 || i.Aliases[0] != "20") {
			t.Errorf("port1 aliases %q, want the advertised port ID 20", i.Aliases)
		}
	}
}
