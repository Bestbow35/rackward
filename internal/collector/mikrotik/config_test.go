package mikrotik

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/configs"
)

func TestConfig(t *testing.T) {
	configs.SetMaskKey(nil)
	snap, err := Parse("ros", "10.0.1.103", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Configs) != 1 {
		t.Fatalf("configs %+v", snap.Configs)
	}
	c := snap.Configs[0]
	if c.Name != ConfigName || c.DeviceKey != "self" || c.Format != "routeros" || c.Masked != 1 {
		t.Errorf("config %+v", c)
	}
	for _, want := range []string{
		"/system identity\nset name=dev-01\n",
		"/ip route\nadd disabled=false distance=1 dst-address=0.0.0.0/0 gateway=10.0.0.1 routing-table=main static=true\n",
		`add action=drop chain=input comment="drop the rest from WAN" disabled=false in-interface-list=WAN log=false log-prefix=""`,
		"/snmp community\nadd addresses=10.0.0.0/24",
		`name="[masked]"`,
	} {
		if !strings.Contains(c.Content, want) {
			t.Errorf("config lacks %q", want)
		}
	}
	for _, bad := range []string{"lab-community", "bytes=", "packets=", "10.0.0.0/24 gateway=bridge", ".id=", "running="} {
		if strings.Contains(c.Content, bad) {
			t.Errorf("config keeps %q", bad)
		}
	}
}

// State that moves between two scans is no new version of the configuration; a setting that changes is. What is a setting is what
// `/export verbose` shows on RouterOS 7.25.3.
func TestConfigIgnoresState(t *testing.T) {
	render := func(traffic, stp, lease, flow, edge string) string {
		t.Helper()
		text, err := renderConfig(collector.Raw{
			"interface/ethernet.json": []byte(`[{"name": "ether1", "default-name": "ether1", "l2mtu": "1596", "loop-protect": "default",
				"loop-protect-status": "` + stp + `", "rx-flow-control": "` + flow + `", "tx-flow-control": "off", "rx-byte": "` + traffic + `",
				"tx-byte": "` + traffic + `", "driver-rx-byte": "` + traffic + `", "driver-rx-packet": "` + traffic + `",
				"driver-tx-byte": "` + traffic + `", "driver-tx-packet": "` + traffic + `"}]`),
			"interface/bridge/port.json": []byte(`[{"interface": "ether2", "bridge": "bridge", "edge": "` + edge + `", "learn": "auto", "point-to-point": "auto",
				"mvrp-registrar-state": "normal", "pvid": "1", "priority": "0x80", "role": "` + stp + `", "learning": "` + stp + `", "forwarding": "` + stp + `",
				"edge-port": "` + stp + `", "point-to-point-port": "` + stp + `", "port-id": "` + stp + `", "root-path-cost": "` + stp + `",
				"actual-path-cost": "` + stp + `", "designated-bridge-id": "` + stp + `", "designated-cost": "` + stp + `", "designated-port-id": "` + stp + `",
				"external-fdb-status": "` + stp + `", "sending-rstp": "` + stp + `", "edge-port-discovery": "` + stp + `", "hw-offload-group": "` + stp + `",
				"discard-transitions": "` + stp + `", "forward-transitions": "` + stp + `", "topology-changes": "` + stp + `", "last-topology-change": "` + stp + `",
				"internal-root-path-cost": "` + stp + `", "declared-vlan-ids": "` + stp + `", "registered-vlan-ids": "` + stp + `", "parent": "` + stp + `",
				"host-moves": "` + stp + `"}]`),
			"interface/bridge/vlan.json": []byte(`[{"bridge": "bridge", "vlan-ids": "10", "tagged": "ether2", "current-tagged": "` + stp + `", "current-untagged": "` + stp + `"}]`),
			"interface/vlan.json":        []byte(`[{"name": "vlan10", "interface": "bridge", "vlan-id": "10", "loop-protect-status": "` + stp + `"}]`),
			"ip/address.json":            []byte(`[{"address": "10.0.0.1/24", "interface": "bridge", "actual-interface": "` + stp + `"}]`),
			"ip/dhcp-client.json": []byte(`[{"interface": "ether1", "add-default-route": "yes", "address": "` + lease + `", "gateway": "` + lease + `",
				"dhcp-server": "` + lease + `", "primary-dns": "` + lease + `", "secondary-dns": "` + lease + `", "primary-ntp": "` + lease + `",
				"secondary-ntp": "` + lease + `", "netmask": "` + lease + `", "caps-managers": "` + lease + `",
				"cmr-address": "` + lease + `", "reconfigure-key": "` + lease + `", "reconfigure-last-counter": "` + traffic + `"}]`),
			"ip/pool.json": []byte(`[{"name": "lan", "ranges": "10.0.0.10-10.0.0.99", "total": "` + traffic + `", "used": "` + traffic + `", "available": "` + traffic + `"}]`),
		})
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	was := render("1", "a", "203.0.113.10", "off", "auto")
	if now := render("2", "b", "203.0.113.20", "off", "auto"); now != was {
		t.Errorf("state is in the configuration:\n%s\n---\n%s", was, now)
	}
	if strings.Contains(was, "reconfigure-key") { // masked, so the comparison above can't tell
		t.Error("the DHCP client's reconfigure-key is in the configuration")
	}
	if render("1", "a", "203.0.113.10", "on", "auto") == was {
		t.Error("a change of rx-flow-control isn't seen")
	}
	if render("1", "a", "203.0.113.10", "off", "yes") == was {
		t.Error("a change of a bridge port's edge isn't seen")
	}
	for _, want := range []string{"loop-protect=default", "tx-flow-control=off", "learn=auto", "point-to-point=auto", "mvrp-registrar-state=normal", "priority=0x80",
		"tagged=ether2", "address=10.0.0.1/24", "add-default-route=yes", "ranges=10.0.0.10-10.0.0.99"} {
		if !strings.Contains(was, want) {
			t.Errorf("config lacks the setting %q:\n%s", want, was)
		}
	}
}
