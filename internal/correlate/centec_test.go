package correlate

import (
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

const centecDir = "centec-v530-24t8x-6.0.1"

// A recorded Centec V530-24T8X. It says nothing about its neighbours, so what they hear of it draws
// the cables: to the port they name, once each.
func TestCentecHeardByNeighbours(t *testing.T) {
	sw := recordedSNMP(t, "centec", centecDir)
	chassis := sw.s.Devices[0].ChassisID
	near := func() *sb {
		return snap("other", "snmp").dev(model.Device{Key: "s", Name: "sw-b", Kind: model.KindSwitch, ChassisID: mac(0x901), MACs: []string{mac(0x901)}}).
			port("s", "x1", "").port("s", "p24", "").lldp("s", "x1", chassis, "eth-0-25").lldp("s", "p24", chassis, "eth-0-13")
	}
	r := run(t, sw, near())
	wantLinks(t, r, "dev-01:eth-0-13-sw-b:p24 lldp 80", "dev-01:eth-0-25-sw-b:x1 lldp 80")
	if len(r.Unresolved) != 0 {
		t.Errorf("unresolved: %+v", r.Unresolved)
	}
	// Alone there is nothing to draw: the names people gave its ports are no evidence, nor is its ARP table.
	if r := run(t, recordedSNMP(t, "centec", centecDir)); len(r.Links) != 0 || len(r.Suggestions) != 0 || len(r.Devices) != 1 {
		t.Errorf("links %v, suggestions %v, %d devices", linkStr(r), r.Suggestions, len(r.Devices))
	}
}

// Without LLDP the MAC table of the switch next to it says where it is, and what is behind it (decision 0188).
func TestCentecByTheTablesAroundIt(t *testing.T) {
	sw := recordedSNMP(t, "centec", centecDir)
	near := snap("sw", "swos").dev(model.Device{Key: "s", Name: "sw-core", Kind: model.KindSwitch, MACs: []string{mac(0x901)}}).port("s", "Port5", "")
	r := run(t, sw, near.fdb("s", "Port5", sw.s.Devices[0].ChassisID, mac(0x941)),
		snap("ctl", "unifi").dev(model.Device{Key: "nas", Kind: model.KindClient, Name: "nas", Observed: true}).port("nas", "", mac(0x941)))
	wantLinks(t, r, "dev-01:?-sw-core:Port5 fdb 50", "dev-01:?-nas:? fdb 50")
}

// Another source that only saw it (a controller's client list) doesn't make it less than a switch, whichever is read first.
func TestCentecStaysASwitch(t *testing.T) {
	for _, name := range []string{"a", "z"} {
		sw := recordedSNMP(t, "m", centecDir)
		seen := snap(name, "unifi").dev(model.Device{Key: "c", Kind: model.KindClient, Name: "some-box", Observed: true, MACs: slices.Clone(sw.s.Devices[0].MACs)})
		r := run(t, sw, seen)
		if len(r.Devices) != 1 || r.Devices[0].Kind != model.KindSwitch || r.Devices[0].Model != "V530-24T8X" {
			t.Errorf("source %q: %+v", name, r.Devices)
		}
	}
}
