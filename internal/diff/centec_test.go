package diff

import (
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A Centec switch that was on the map as "other", with no model or serial and plain Ethernet ports,
// becomes a switch on the next scan: the same device (its place on the map, notes, rack and history go
// by its ID), with the name the user gave it and its cables, without a word about anything gone or new.
func TestCentecBecomesASwitch(t *testing.T) {
	read := func(old bool) map[string]*collector.Snapshot {
		raw, err := collector.ReadRaw("../../testdata/snmp/centec-v530-24t8x-6.0.1")
		if err != nil {
			t.Fatal(err)
		}
		p, _ := collector.ParserFor("snmp")
		s, err := p("centec", raw)
		if err != nil {
			t.Fatal(err)
		}
		if old { // what v1.32.0 made of it
			s.NoMACTable = false
			d := &s.Devices[0]
			d.Kind, d.Vendor, d.Model, d.Serial, d.OSVersion = model.KindOther, "", "", "", ""
			d.OS = "CentecOS software, V530 24T8X, Version 6.0.1.r1; Copyright (C) 2005-2023 Centec Communications Co., Ltd."
			for i := range s.Interfaces {
				if s.Interfaces[i].Kind.IsPhysical() {
					s.Interfaces[i].Kind = model.IfEthernet
				}
			}
		}
		near := collector.NewSnapshot("near", "snmp")
		near.Devices = []model.Device{{Key: "s", Name: "sw-b", Kind: model.KindSwitch, ChassisID: "02:00:00:00:99:01", MACs: []string{"02:00:00:00:99:01"}, Status: model.StatusUp}}
		near.Interfaces = []model.Interface{{DeviceKey: "s", Name: "x1", Kind: model.IfSFPPlus, OperUp: true}}
		near.Neighbors = []model.Neighbor{{DeviceKey: "s", LocalPort: "x1", Protocol: "lldp", ChassisID: s.Devices[0].ChassisID, PortID: "eth-0-25"}}
		return map[string]*collector.Snapshot{"centec": s, "near": near}
	}
	w := newWorld(t)
	want(t, w.cycle(read(true)), model.EventBaseline)
	d := w.device("dev-01")
	d.ReportedName, d.Name, d.ManualFields = d.Name, "core-dc", []string{"name"}
	id, first := d.ID, d.FirstSeen
	if len(w.state.Links) != 1 {
		t.Fatalf("links: %+v", w.state.Links)
	}
	link := w.state.Links[0]
	manual := link
	manual.ID, manual.Source, manual.A.Interface, manual.B.Interface, manual.Evidence = "lnk_manual01", model.LinkManual, "eth-0-13", "p9", nil
	w.state.Links = append(w.state.Links, manual)

	for range 3 { // past GoneAfter: nothing old ages out later either
		want(t, w.cycle(read(false)))
	}
	d = w.device("core-dc")
	if d.ID != id || !d.FirstSeen.Equal(first) || d.Kind != model.KindSwitch || d.Vendor != "Centec" || d.Model != "V530-24T8X" ||
		d.Serial == "" || d.OSVersion != "6.0.1.r1" || !d.Present {
		t.Errorf("device: %+v, want ID %s", d, id)
	}
	if n := len(w.state.Devices); n != 2 {
		t.Errorf("%d devices, want 2", n)
	}
	for _, l := range []Link{link, manual} {
		if !slices.ContainsFunc(w.state.Links, func(x Link) bool {
			return x.ID == l.ID && (x.A == l.A && x.B == l.B || x.A == l.B && x.B == l.A) // the ends are listed by kind
		}) {
			t.Errorf("lost %+v in %+v", l, w.state.Links)
		}
	}
	ports := map[model.InterfaceKind]int{}
	for _, i := range w.state.Interfaces {
		if i.DeviceID == id {
			ports[i.Kind]++
		}
	}
	if ports[model.IfRJ45] != 24 || ports[model.IfSFPPlus] != 8 || ports[model.IfVLAN] != 1 || len(ports) != 3 {
		t.Errorf("ports: %v", ports)
	}
}
