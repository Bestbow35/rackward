package snmp

import (
	"fmt"
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

// A UniFi gateway read over SNMP: its agent calls all 13 interfaces Ethernet, 7 are sockets.
func TestLinuxPorts(t *testing.T) {
	names := []string{"dummy0", "switch0", "eth6", "eth0", "eth1", "eth2", "eth3", "eth4", "eth5", "eth4.10", "switch0.1", "br0", "eth6.10"}
	kinds := func(oid string) (ports []string, kind map[string]model.InterfaceKind) {
		w := Walk{sysObjectID: {Type: 'o', Str: oid}}
		for i, n := range names {
			w[fmt.Sprintf("%s.%d", ifName, i+1)] = Value{Type: 'x', Bytes: []byte(n)}
			w[fmt.Sprintf("%s.%d", ifType, i+1)] = Value{Type: 'i', Int: 6}
		}
		kind = map[string]model.InterfaceKind{}
		for _, r := range interfaces(w, quirksFor(w)) {
			if kind[r.Name] = r.Kind; r.Kind.IsPhysical() {
				ports = append(ports, r.Name)
			}
		}
		slices.Sort(ports)
		return ports, kind
	}
	ports, kind := kinds(".1.3.6.1.4.1.8072.3.2.10")
	if want := []string{"eth0", "eth1", "eth2", "eth3", "eth4", "eth5", "eth6"}; !slices.Equal(ports, want) {
		t.Errorf("ports %v, want %v", ports, want)
	}
	if kind["eth6.10"] != model.IfVLAN || kind["switch0.1"] != model.IfVLAN || kind["br0"] != model.IfBridge || kind["dummy0"] != model.IfVirtual {
		t.Errorf("kinds %v", kind)
	}
	if ports, _ := kinds(".1.3.6.1.4.1.99999.1"); len(ports) != len(names) {
		t.Errorf("another vendor's names were judged too: %v", ports)
	}
	none := func(string) bool { return false }
	for _, n := range []string{"enp3s0", "eno1", "igb0", "lan1", "1.1", "brlan", "bond", "eth0.10"} {
		if k := linuxKind(n, none); k != model.IfEthernet {
			t.Errorf("%s is %s", n, k)
		}
	}
}
