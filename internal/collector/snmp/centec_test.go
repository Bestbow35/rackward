package snmp

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

const centecDir = "centec-v530-24t8x-6.0.1"

// centecWalk parses the recorded V530-24T8X after edit changed its walk.
func centecWalk(t *testing.T, edit func(w Walk, raw collector.Raw)) *collector.Snapshot {
	t.Helper()
	raw, err := collector.ReadRaw("../../../testdata/snmp/" + centecDir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := ParseWalk(raw[WalkFile])
	if err != nil {
		t.Fatal(err)
	}
	edit(w, raw)
	raw[WalkFile] = w.Encode()
	s, err := Parse("t", raw)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func str(s string) Value { return Value{Type: 's', Bytes: []byte(s)} }

// A V530-24T8X on CentecOS 6.0.1, scrubbed recording. It has no sysServices, no BRIDGE- or
// Q-BRIDGE-MIB, no LLDP neighbours, and an ENTITY-MIB without classes.
func TestParseCentec(t *testing.T) {
	s := load(t, centecDir)
	if len(s.Devices) != 1 {
		t.Fatalf("devices: %+v", s.Devices)
	}
	d := s.Devices[0]
	if d.Kind != model.KindSwitch || d.Vendor != "Centec" || d.Model != "V530-24T8X" || d.OS != "CentecOS" || d.OSVersion != "6.0.1.r1" ||
		d.Serial != "SN-FAKE-0001" || d.MayBeGuest {
		t.Errorf("device: %+v", d)
	}
	if model.MustMAC(d.ChassisID) == "" || !slices.Equal(d.MACs, []string{d.ChassisID}) {
		t.Errorf("chassis %q (spelled out in the walk), MACs %v", d.ChassisID, d.MACs)
	}

	up := []string{"eth-0-13", "eth-0-25", "eth-0-26", "eth-0-29", "eth-0-30", "eth-0-31", "eth-0-32"}
	n := 0
	for _, i := range s.Interfaces {
		if !i.Kind.IsPhysical() {
			if i.Name != "vlan200" || i.Kind != model.IfVLAN || i.PortIndex != 0 {
				t.Errorf("not a port: %+v", i)
			}
			continue
		}
		n++ // the ports come in the order of their numbers: 1, 2, 3 … not 1, 10, 11 …
		kind, speed := model.IfRJ45, 1000
		if n > 24 {
			kind, speed = model.IfSFPPlus, 10000
		}
		isUp := slices.Contains(up, i.Name)
		if !isUp {
			speed = 0 // what it can do is its kind; the speed is the link's
		}
		if i.Name != fmt.Sprintf("eth-0-%d", n) || i.PortIndex != n || i.Kind != kind || i.OperUp != isUp || i.SpeedMbps != speed || i.MAC == "" {
			t.Errorf("port %d: %+v", n, i)
		}
		// ifAlias, what the user typed, is the label: every port in use has one, and down ones keep theirs.
		if isUp != strings.HasPrefix(i.Label, "label-") && !slices.Contains([]string{"eth-0-2", "eth-0-3", "eth-0-27", "eth-0-28"}, i.Name) {
			t.Errorf("port %d label: %q", n, i.Label)
		}
	}
	if n != 32 || len(s.Interfaces) != 33 {
		t.Errorf("%d ports of %d interfaces, want 32 of 33", n, len(s.Interfaces))
	}

	if len(s.Neighbors) != 0 || len(s.FDB) != 0 || len(s.Warnings) != 0 {
		t.Errorf("neighbours %v, MAC table %v, warnings %v", s.Neighbors, s.FDB, s.Warnings)
	}
	if !s.NoMACTable {
		t.Error("no MAC table: the switches around it have to say where it is")
	}
	// IP-MIB numbers the interfaces its own way: its 5 and 7 aren't eth-0-5 and eth-0-7.
	if len(s.Addresses) == 0 {
		t.Error("no addresses")
	}
	for _, a := range s.Addresses {
		if a.Interface != "" {
			t.Errorf("address on an interface IP-MIB doesn't mean: %+v", a)
		}
	}
}

func TestCentecRecognised(t *testing.T) {
	const enterprise = ".1.3.6.1.4.1.27975"
	for _, tc := range []struct {
		name, oid, descr, entity string
		kind                     model.DeviceKind
		vendor, model, version   string
		copper, cages            int
	}{
		{"by its description alone", enterprise + ".99.1", "CentecOS software, V530 24T8X, Version 6.0.1.r1; Copyright", "",
			model.KindSwitch, "Centec", "V530-24T8X", "6.0.1.r1", 24, 8},
		{"by its number alone", centecV530, "something else", "24T8X", model.KindSwitch, "Centec", "V530-24T8X", "", 24, 8},
		{"the whole model in ENTITY-MIB", centecV530, "CentecOS software, V530, Version 6.0.1.r1", "V530-24T8X",
			model.KindSwitch, "Centec", "V530-24T8X", "6.0.1.r1", 24, 8},
		{"only the family", centecV530, "CentecOS software, V530, Version 6.0.1.r1", "", model.KindSwitch, "Centec", "V530", "6.0.1.r1", 0, 0},
		{"another model: a switch, but nobody recorded its ports", enterprise + ".99.2", "CentecOS software, E530 48T4X, Version 7.1; Copyright", "48T4X",
			model.KindSwitch, "Centec", "E530-48T4X", "7.1", 0, 0},
		{"a family nobody knows", enterprise + ".99.3", "CentecOS software, X999 1, Version 1.0", "", model.KindOther, "Centec", "", "", 0, 0},
		{"another maker with Centec's number", enterprise + ".1.1", "Some appliance", "", model.KindOther, "Centec", "", "", 0, 0},
		{"another maker's number", ".1.3.6.1.4.1.279750.99.5301", "CentecOS software, V530 24T8X, Version 6.0.1.r1", "",
			model.KindOther, "", "", "", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := centecWalk(t, func(w Walk, _ collector.Raw) {
				w[sysObjectID] = Value{Type: 'o', Str: tc.oid}
				w[sysDescr] = str(tc.descr)
				delete(w, entPhysicalSoftwareRev+".1")
				w[entPhysicalModelName+".1"] = str(tc.entity)
			})
			d := s.Devices[0]
			if d.Kind != tc.kind || d.Vendor != tc.vendor || d.Model != tc.model || d.OSVersion != tc.version {
				t.Errorf("got %s %q %q %q", d.Kind, d.Vendor, d.Model, d.OSVersion)
			}
			got := map[model.InterfaceKind]int{}
			for _, i := range s.Interfaces {
				got[i.Kind]++
			}
			if got[model.IfRJ45] != tc.copper || got[model.IfSFPPlus] != tc.cages || got[model.IfEthernet] != 32-tc.copper-tc.cages {
				t.Errorf("ports: %v", got)
			}
			if s.NoMACTable != (tc.kind == model.KindSwitch) {
				t.Errorf("NoMACTable %v on a %s", s.NoMACTable, d.Kind)
			}
		})
	}
}

// LLDP as other firmware may give it: MACs spelled out, and a neighbour heard on the VLAN, where no cable ends.
func TestCentecNeighbours(t *testing.T) {
	s := centecWalk(t, func(w Walk, _ collector.Raw) {
		for _, port := range []string{"25", "4296"} {
			k := ".0." + port + ".1"
			w[lldpRemChassisIDSubtype+k], w[lldpRemChassisID+k] = Value{Type: 'i', Int: 4}, str("02:00:00:00:AA:01")
			w[lldpRemPortIDSubtype+k], w[lldpRemPortID+k] = Value{Type: 'i', Int: 5}, str("port7")
		}
	})
	if len(s.Neighbors) != 1 || s.Neighbors[0].LocalPort != "eth-0-25" || s.Neighbors[0].ChassisID != "02:00:00:00:aa:01" || s.Neighbors[0].PortID != "port7" {
		t.Errorf("neighbours: %+v", s.Neighbors)
	}
}

func TestCentecAddresses(t *testing.T) {
	s := centecWalk(t, func(w Walk, _ collector.Raw) {
		for k := range w.Column(ipAdEntIfIndex) {
			delete(w, ipAdEntIfIndex+"."+k)
		}
		w[ipAdEntIfIndex+".10.0.1.10"] = Value{Type: 'i', Int: 40}
		w[ipAdEntIfIndex+".169.254.1.1"] = Value{Type: 'i', Int: 5} // between the switch's own parts
	})
	if len(s.Addresses) != 1 || s.Addresses[0].IP != "10.0.1.10" {
		t.Errorf("addresses: %+v", s.Addresses)
	}
}

// Only a switch that never shows a MAC table is placed by the tables around it, not one that couldn't be read or has nothing in it now.
func TestCentecMACTable(t *testing.T) {
	if centecWalk(t, func(_ Walk, raw collector.Raw) { raw["_missing.txt"] = []byte(dot1dTpFdbPort + ": timeout\n") }).NoMACTable {
		t.Error("the read failed: that says nothing about the switch")
	}
	if centecWalk(t, func(w Walk, _ collector.Raw) { w[dot1dBasePortIfIndex+".1"] = Value{Type: 'i', Int: 1} }).NoMACTable {
		t.Error("it has a BRIDGE-MIB")
	}
	s := centecWalk(t, func(w Walk, _ collector.Raw) { // firmware that has one
		w[dot1dBasePortIfIndex+".25"] = Value{Type: 'i', Int: 25}
		w[dot1dTpFdbPort+".2.0.0.0.170.1"] = Value{Type: 'i', Int: 25}
	})
	if s.NoMACTable || len(s.FDB) != 1 || s.FDB[0].Port != "eth-0-25" {
		t.Errorf("MAC table: %+v", s.FDB)
	}
}

// ENTITY-MIB without classes counts only when there is one entry it can be.
func TestEntityWithoutClasses(t *testing.T) {
	type row struct{ col, idx, val string }
	for _, tc := range []struct {
		name string
		rows []row
		ints map[string]int64
		want string
	}{
		{"one entry", []row{{entPhysicalModelName, "1", "M1"}, {entPhysicalSerialNum, "1", "S1"}, {entPhysicalMfgName, "1", "Acme"}}, nil, "M1"},
		{"empty entries don't count", []row{{entPhysicalModelName, "1", "M1"}, {entPhysicalModelName, "2", " "}}, nil, "M1"},
		{"two entries", []row{{entPhysicalModelName, "1", "M1"}, {entPhysicalSerialNum, "2", "S2"}}, nil, ""},
		{"a part of something", []row{{entPhysicalModelName, "2", "M2"}}, map[string]int64{entPhysicalContainedIn + ".2": 1}, ""},
		{"it is on its own", []row{{entPhysicalModelName, "2", "M2"}}, map[string]int64{entPhysicalContainedIn + ".2": 0}, "M2"},
		{"with classes the chassis counts", []row{{entPhysicalModelName, "1", "M1"}, {entPhysicalModelName, "2", "M2"}},
			map[string]int64{entPhysicalClass + ".1": 9, entPhysicalClass + ".2": 3, entPhysicalContainedIn + ".2": 0}, "M2"},
		{"with classes and no chassis nothing does", []row{{entPhysicalModelName, "1", "M1"}}, map[string]int64{entPhysicalClass + ".1": 9}, ""},
	} {
		w := Walk{sysDescr: str("x"), sysObjectID: {Type: 'o', Str: ".1.3.6.1.4.1.99999.1"}}
		for _, r := range tc.rows {
			w[r.col+"."+r.idx] = str(r.val)
		}
		for k, n := range tc.ints {
			w[k] = Value{Type: 'i', Int: n}
		}
		var d model.Device
		entity(w, &d)
		if d.Model != tc.want {
			t.Errorf("%s: model %q, want %q", tc.name, d.Model, tc.want)
		}
	}
}
