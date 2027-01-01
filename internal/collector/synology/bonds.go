package synology

import (
	"fmt"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func linkSpeed(speed num) int {
	if speed.ok && speed.v > 0 && speed.v <= 1000000 && float64(int(speed.v)) == speed.v {
		return int(speed.v)
	}
	return 0
}

// The state is explicit, independent of the address on the bond. A speed
// describes this link only. Never divide the bond speed among its members.
func (l BondLink) apply(p *model.Interface) bool {
	switch strings.ToLower(strings.TrimSpace(l.Status)) {
	case "connected", "up":
		p.OperUp = true
		p.SpeedMbps = linkSpeed(l.Speed)
	case "disconnected", "down":
		p.OperUp = false
		p.SpeedMbps = 0
	default:
		return false
	}
	return true
}

// On some systems both Network and System list just bond0. Only the bond
// list identifies its members. It supplies no per-port MAC or remote port.
func parseBonds(snap *collector.Snapshot, raw collector.Raw, primary *Network, system *SystemNetwork) int {
	bonds, err := decode[Bonds](raw, FileBonds)
	if err != nil {
		snap.Warnf("SYNO.Core.Network.Bond: unreadable bond list")
	}
	if bonds == nil {
		return 0
	}
	// A repeated bond or a port claimed twice cannot identify one membership.
	count := make(map[string]int)
	for _, b := range *bonds {
		count[b.Name]++
		for _, m := range b.Members {
			count[m.Name]++
		}
	}
	// Network already classified the logical interfaces. Require the bond
	// list to agree on the parent name and type before adding any ports.
	types := make(map[string]string)
	for _, i := range primary.Interfaces {
		if isBond(i.ID) {
			types[i.ID] = "bond" // Network can omit the type on bondN
		} else if !isLAN(i.Type) {
			types[i.ID] = i.Type
		}
	}
	ports := make(map[string]int)
	for i, p := range snap.Interfaces {
		if _, exists := ports[p.Name]; exists {
			ports[p.Name] = -1
		} else {
			ports[p.Name] = i
		}
	}
	members := 0
	for _, b := range *bonds {
		parent, ok := ports[b.Name]
		if !ok || parent < 0 || count[b.Name] != 1 || snap.Interfaces[parent].Kind != model.IfBond {
			continue
		}
		if b.Type == "" || b.Type != types[b.Name] {
			continue
		}
		valid := b.apply(&snap.Interfaces[parent])
		before := members
		for _, m := range b.Members {
			index := lanIndex(m.Name)
			if index == 0 || index > 256 || !isLAN(m.Type) || count[m.Name] != 1 {
				continue
			}
			i, exists := ports[m.Name]
			if exists {
				if i < 0 || snap.Interfaces[i].Kind != model.IfEthernet {
					continue
				}
				snap.Interfaces[i].BondParent = b.Name
				m.apply(&snap.Interfaces[i])
			} else {
				p := model.Interface{DeviceKey: devKey, Name: m.Name, Kind: model.IfEthernet, Source: Kind,
					PortIndex: index, Label: fmt.Sprintf("LAN %d", index), BondParent: b.Name}
				if !m.apply(&p) {
					continue // no other reading to fall back on for an unknown state
				}
				snap.Interfaces = append(snap.Interfaces, p)
			}
			members++
		}
		// Do not use an incomplete list or a failover pair as evidence of aggregation.
		if valid && b.Mode == "802.3ad" && len(b.Members) >= 2 && members-before == len(b.Members) {
			snap.Interfaces[parent].MAC = bondMAC(primary, system, b.Name)
		}
	}
	return members
}

// Only the aggregate owns this identity. Require the two DSM views to
// agree and reject any competing use, even on a VLAN or bridge.
func bondMAC(primary *Network, system *SystemNetwork, name string) string {
	if system == nil {
		return ""
	}
	var mac string
	seen := false
	for _, i := range primary.Interfaces {
		if i.ID == name {
			if seen || !bondType(name, i.Type) {
				return ""
			}
			seen = true
			mac = model.MustMAC(i.MAC)
		}
	}
	if !model.UsableMAC(mac) {
		return ""
	}
	for _, i := range primary.Interfaces {
		if i.ID != name && model.MustMAC(i.MAC) == mac {
			return ""
		}
	}
	found := false
	for _, i := range system.Interfaces {
		if i.ID == name {
			if found || model.MustMAC(i.MAC) != mac || !bondType(name, i.Type) {
				return ""
			}
			found = true
		} else if model.MustMAC(i.MAC) == mac {
			return ""
		}
	}
	if !found {
		return ""
	}
	return mac
}

// Network has already classified the interface as a bond. An untyped
// bondN is common, but a virtual bridge always needs the explicit type.
func bondType(name, kind string) bool {
	if isBond(name) {
		return kind == "" || kind == "bond"
	}
	return kind == "ovsbond"
}
