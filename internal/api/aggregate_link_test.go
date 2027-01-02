package api

import (
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestAggregateLinkSpeed(t *testing.T) {
	st := &diff.State{Interfaces: []model.Interface{
		{DeviceID: "a", Name: "LAG 1", Source: "unifi", Kind: model.IfBond},
		{DeviceID: "a", Name: "Port 1", PortIndex: 1, Kind: model.IfRJ45, BondParent: "LAG 1", OperUp: true, SpeedMbps: 1000},
		{DeviceID: "a", Name: "Port 2", PortIndex: 2, Kind: model.IfRJ45, BondParent: "LAG 1", OperUp: true, SpeedMbps: 1000},
		{DeviceID: "b", Name: "ovs_bond0", Source: "synology", Kind: model.IfBond, OperUp: true, SpeedMbps: 2000},
		{DeviceID: "b", Name: "eth0", Label: "LAN 1", PortIndex: 1, Source: "synology", Kind: model.IfEthernet, BondParent: "ovs_bond0", OperUp: true, SpeedMbps: 1000},
		{DeviceID: "b", Name: "eth1", Label: "LAN 2", PortIndex: 2, Source: "synology", Kind: model.IfEthernet, BondParent: "ovs_bond0", OperUp: true, SpeedMbps: 1000},
	}}
	// Collection order does not imply a cable pairing.
	st.Interfaces[1], st.Interfaces[2] = st.Interfaces[2], st.Interfaces[1]
	ix := newIndex(st)
	l := diff.Link{ID: "example", Status: diff.LinkUp, Link: model.Link{
		Source: model.LinkFDB, Confidence: model.ConfFDB,
		A: model.Endpoint{DeviceID: "a", Interface: "Port 1", Bond: "LAG 1"},
		B: model.Endpoint{DeviceID: "b"},
	}}
	single := ix.link(&l)
	if single.SpeedMbps != 1000 || single.A.IsBond || single.AggregateOnly || len(single.A.BondMembers) > 0 {
		t.Fatal(single)
	}
	l.A = model.Endpoint{DeviceID: "a", Interface: "LAG 1"}
	l.B.Interface = "ovs_bond0"
	group := ix.link(&l)
	if group.SpeedMbps != 2000 || !group.A.IsBond || !group.B.IsBond || !group.AggregateOnly {
		t.Fatal(group)
	}
	if !slices.Equal(group.A.BondMembers, []string{"Port 1", "Port 2"}) ||
		!slices.Equal(group.B.BondMembers, []string{"LAN 1", "LAN 2"}) ||
		len(group.A.Ports)+len(group.B.Ports) != 0 {
		t.Fatalf("bond members are independent of LLDP candidates: %+v", group)
	}
	l.A, l.B = l.B, l.A
	if reverse := ix.link(&l); !reverse.AggregateOnly || !slices.Equal(reverse.A.BondMembers, group.B.BondMembers) {
		t.Fatal("direction should not matter")
	}
	st.Interfaces[3].Source = "proxmox"
	if ix.link(&l).AggregateOnly {
		t.Fatal("unrelated link changed")
	}
	st.Interfaces[3].Source = "synology"
	st.Interfaces[2].OperUp = false
	if degraded := ix.link(&l); degraded.SpeedMbps != 1000 {
		t.Fatal(degraded)
	}
}
