package correlate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestFDBFarPort(t *testing.T) {
	for _, tc := range []struct {
		name      string
		learned   []string
		secondMAC string
		parent    string
		want      string
	}{
		{"two ports", []string{mac(1), mac(2)}, mac(2), "", "?"},
		{"reversed", []string{mac(2), mac(1)}, mac(2), "", "?"},
		{"shared MAC", []string{mac(1)}, mac(1), "", "?"},
		{"same bond", []string{mac(1), mac(2)}, mac(2), "bond0", "bond0"},
		{"shared bond MAC", []string{mac(1)}, mac(1), "bond0", "bond0"},
		{"host and guest", []string{mac(2), mac(3)}, mac(2), "", "eth1"},
		{"guest only", []string{mac(3)}, mac(2), "", "?"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sw := snap("sw", "snmp").dev(model.Device{Key: "s", Name: "sw-core"}).
				port("s", "Port1", "").fdb("s", "Port1", tc.learned...)
			nas := snap("nas", "synology").
				dev(model.Device{Key: "n", Name: "nas", Kind: model.KindNAS}).
				port("n", "eth0", mac(1), kind(model.IfEthernet), bond(tc.parent)).
				port("n", "eth1", tc.secondMAC, kind(model.IfEthernet), bond(tc.parent)).
				dev(model.Device{Key: "vm", Name: "vm", GuestKind: model.GuestVM, GuestID: "1", ParentKey: "n"}).
				port("vm", "net0", mac(3), kind(model.IfVirtual))
			if tc.parent != "" {
				nas.port("n", tc.parent, "", kind(model.IfBond))
			}
			wantLinks(t, run(t, sw, nas), "sw-core:Port1-nas:"+tc.want+" fdb 50")
		})
	}
}

// A Linux host's bridge has the MAC of its card: the cable is in the card.
func TestFDBFarPortBridge(t *testing.T) {
	sw := snap("sw", "snmp").dev(model.Device{Key: "s", Name: "sw-core"}).port("s", "Port1", "").fdb("s", "Port1", mac(1))
	host := snap("host", "snmp").dev(model.Device{Key: "h", Name: "host", Kind: model.KindServer}).
		port("h", "br0", mac(1), kind(model.IfBridge)).port("h", "eth0", mac(1), kind(model.IfEthernet))
	wantLinks(t, run(t, sw, host), "sw-core:Port1-host:eth0 fdb 50")
}

// A switch's VLAN interface has the switch's own MAC: no cable is in it, and no port is known.
func TestFDBFarPortSwitchVLAN(t *testing.T) {
	sw := snap("sw", "snmp").dev(model.Device{Key: "s", Name: "sw-core"}).port("s", "Port1", "").fdb("s", "Port1", mac(1))
	far := snap("far", "snmp").dev(model.Device{Key: "f", Name: "sw-far", Kind: model.KindSwitch, MACs: []string{mac(1)}}).
		port("f", "vlan200", mac(1), kind(model.IfVLAN)).port("f", "p1", mac(2), kind(model.IfRJ45))
	wantLinks(t, run(t, sw, far), "sw-core:Port1-sw-far:? fdb 50")
}
