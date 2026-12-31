package diff

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

const nic0, nic1 = "02:00:00:00:02:00", "02:00:00:00:02:01"

// lag is a switch and a host with two cables between them, a bond at both ends
// (issue 93). fdb: MAC → switch port.
func lag(fdb map[string]string, edit ...func(port *model.Interface)) map[string]*collector.Snapshot {
	sw := collector.NewSnapshot("sw", "unifi")
	sw.Devices = []model.Device{{Key: "s", Name: "sw-core-01", Kind: model.KindSwitch, MACs: []string{"02:00:00:00:01:00"}, Status: model.StatusUp}}
	sw.Interfaces = []model.Interface{
		{DeviceKey: "s", Name: "Port 11", Kind: model.IfRJ45, OperUp: true, BondParent: "LAG 11"},
		{DeviceKey: "s", Name: "Port 12", Kind: model.IfRJ45, OperUp: true, BondParent: "LAG 11"},
		{DeviceKey: "s", Name: "LAG 11", Kind: model.IfBond, OperUp: true},
	}
	for _, e := range edit {
		e(&sw.Interfaces[1])
	}
	for mac, port := range fdb {
		sw.FDB = append(sw.FDB, model.FDBEntry{DeviceKey: "s", Port: port, MAC: mac})
	}
	pve := collector.NewSnapshot("pve", "proxmox")
	pve.Devices = []model.Device{{Key: "h", Name: "pve-01", Kind: model.KindServer, MACs: []string{nic0, nic1}, Status: model.StatusUp}}
	pve.Interfaces = []model.Interface{
		{DeviceKey: "h", Name: "nic0", Kind: model.IfEthernet, MAC: nic0, OperUp: true, BondParent: "bond0"},
		{DeviceKey: "h", Name: "nic1", Kind: model.IfEthernet, MAC: nic1, OperUp: true, BondParent: "bond0"},
		{DeviceKey: "h", Name: "bond0", Kind: model.IfBond, OperUp: true},
	}
	return map[string]*collector.Snapshot{"sw": sw, "pve": pve}
}

var (
	bothPorts = map[string]string{nic0: "Port 12", nic1: "Port 11"}
	onlyOne   = map[string]string{nic0: "Port 11", nic1: "Port 11"}
)

func upLinks(w *world) (n int) {
	for _, l := range w.state.Links {
		if l.Status == LinkUp {
			n++
		}
	}
	return n
}

func TestQuietPortInABond(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(lag(bothPorts)), model.EventBaseline)
	for range 4 {
		want(t, w.cycle(lag(onlyOne)))
	}
	want(t, w.cycle(lag(map[string]string{nic0: "Port 11", nic1: "Port 12"})))
	want(t, w.cycle(lag(map[string]string{nic0: "Port 12", nic1: "Port 12"})))
	if n := upLinks(w); n != 2 || len(w.state.Links) != 2 {
		t.Errorf("%d cables up of %d, want 2 of 2", n, len(w.state.Links))
	}
}

func TestAddressMovesInABond(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(lag(map[string]string{nic0: "Port 12"})), model.EventBaseline)
	for _, port := range []string{"Port 11", "Port 11", "Port 11", "Port 12", "Port 12", "Port 12"} {
		want(t, w.cycle(lag(map[string]string{nic0: port})))
		if len(w.state.Links) != 1 || upLinks(w) != 1 {
			t.Fatalf("links %+v, want one, up", w.state.Links)
		}
	}
}

// What is really out is still reported: a dead port, one that left the bond, or
// a bond with no address at all.
func TestCableOfABondGoesDown(t *testing.T) {
	down := func(p *model.Interface) { p.OperUp = false }
	alone := func(p *model.Interface) { p.BondParent = "" }
	t.Run("port down", func(t *testing.T) {
		w := newWorld(t)
		want(t, w.cycle(lag(bothPorts)), model.EventBaseline)
		want(t, w.cycle(lag(onlyOne, down)), model.EventPortDown)
		want(t, w.cycle(lag(onlyOne, down)), model.EventLinkDown)
		want(t, w.cycle(lag(onlyOne)), model.EventPortUp, model.EventLinkUp)
	})
	t.Run("left the bond", func(t *testing.T) {
		w := newWorld(t)
		want(t, w.cycle(lag(bothPorts)), model.EventBaseline)
		want(t, w.cycle(lag(onlyOne, alone)))
		want(t, w.cycle(lag(onlyOne, alone)), model.EventLinkDown)
	})
	t.Run("nothing seen", func(t *testing.T) {
		w := newWorld(t)
		want(t, w.cycle(lag(bothPorts)), model.EventBaseline)
		want(t, w.cycle(lag(nil)))
		want(t, w.cycle(lag(nil)), model.EventLinkDown, model.EventLinkDown)
	})
}
