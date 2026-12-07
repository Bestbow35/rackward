package demo

import (
	"fmt"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// The demo's configs (M20): the aggregation switch's RouterOS
// configuration, in which a port comment changes once (PortRenamed:
// config_changed) and every guest's config.

// aggConfig is sw-agg-01's configuration.
func aggConfig(renamed bool) string {
	nas := "spare"
	if renamed {
		nas = "nas-01 bond"
	}
	var b strings.Builder
	b.WriteString("/system identity\nset name=sw-agg-01\n")
	b.WriteString("/interface bonding\n")
	b.WriteString("add mode=802.3ad name=bond-pve slaves=sfp-sfpplus13,sfp-sfpplus14 transmit-hash-policy=layer-3-and-4\n")
	b.WriteString("add mode=802.3ad name=bond-nas slaves=sfp-sfpplus11,sfp-sfpplus12 transmit-hash-policy=layer-3-and-4\n")
	b.WriteString("/interface ethernet\n")
	for p := 1; p <= 16; p++ {
		comment := ""
		switch p {
		case 16:
			comment = ` comment="uplink core"`
		case 15:
			comment = ` comment="ws-01"`
		case 11:
			comment = fmt.Sprintf(` comment="%s"`, nas)
		}
		fmt.Fprintf(&b, "set [ find default-name=sfp-sfpplus%d ]%s l2mtu=1592 mtu=1500\n", p, comment)
	}
	b.WriteString("/interface bridge\nadd name=bridge vlan-filtering=yes\n")
	b.WriteString("/interface bridge port\nadd bridge=bridge interface=sfp-sfpplus16\nadd bridge=bridge interface=sfp-sfpplus15\nadd bridge=bridge interface=bond-pve\n" +
		"add bridge=bridge interface=bond-nas pvid=20\n")
	b.WriteString("/interface bridge vlan\nadd bridge=bridge tagged=sfp-sfpplus16,bond-pve vlan-ids=10,20\n")
	b.WriteString("/ip address\nadd address=10.10.0.3/24 interface=bridge network=10.10.0.0\n")
	b.WriteString("/ip route\nadd dst-address=0.0.0.0/0 gateway=10.10.0.1 routing-table=main\n")
	b.WriteString("/snmp\nset contact=lab enabled=yes location=rack-01\n")
	b.WriteString("/snmp community\nadd addresses=10.10.0.0/24 name=\"[masked 7c1e]\"\n")
	return b.String()
}

func addAggConfig(s *collector.Snapshot, st state) {
	text := aggConfig(st.portRenamed)
	s.Configs = append(s.Configs, model.ConfigFile{DeviceKey: "agg", Source: s.Collector, Name: "RouterOS configuration",
		Format: "routeros", Ext: ".rsc", Content: text, Masked: 1})
}

func guestConfig(s *collector.Snapshot, key string, vmid int, name string, lxc bool) {
	cores, memory := 2, 2048
	kv := []string{fmt.Sprintf("cores: %d", cores)}
	cfg := "VM config"
	if lxc {
		cfg = "Container config"
		kv = append(kv, "hostname: "+name, fmt.Sprintf("memory: %d", memory),
			"net0: name=eth0,bridge=vmbr0,hwaddr="+guestMAC(vmid)+",ip=dhcp,type=veth", "onboot: 1",
			"ostype: debian", fmt.Sprintf("rootfs: local-zfs:subvol-%d-disk-0,size=8G", vmid), "unprivileged: 1")
	} else {
		kv = append(kv, fmt.Sprintf("memory: %d", memory), "name: "+name,
			"net0: virtio="+guestMAC(vmid)+",bridge=vmbr0,firewall=1", "onboot: 1", "ostype: l26",
			fmt.Sprintf("scsi0: local-zfs:vm-%d-disk-0,size=32G", vmid), "scsihw: virtio-scsi-single")
	}
	s.Configs = append(s.Configs, model.ConfigFile{DeviceKey: key, Source: s.Collector, Name: cfg, Format: "kv", Ext: ".conf",
		Content: sortedLines(kv)})
}

func sortedLines(lines []string) string {
	out := append([]string(nil), lines...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return strings.Join(out, "\n") + "\n"
}
