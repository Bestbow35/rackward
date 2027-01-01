package correlate

import (
	"fmt"
	"slices"

	"github.com/Bestbow35/rackward/internal/model"
)

// A wired client entry on a LAG is a forwarding observation. Even with
// both groups identified it cannot tell which jack a cable plugs into.
func (s *state) nasBondLinks(covered, done map[end]bool, stronger []cand) []cand {
	// LLDP and LACP can be reported from either side. An advertisement
	// naming a NAS jack is evidence even if the NAS never reported it.
	reserved := map[end]bool{}
	for _, c := range stronger {
		reserved[c.a], reserved[c.b] = true, true
	}
	busy := func(k end) bool {
		return s.coveredPort(covered, k) || s.coveredPort(s.nbrPorts, k) ||
			s.coveredPort(reserved, k) || s.port(k.dev, k.port).LACPPartner != ""
	}
	var out []cand
	seen := map[end]bool{}
	for _, k := range s.fdbKeys {
		group := end{k.dev, s.bondOf(k)}
		if group.port == "" || seen[group] || !s.isBond(group) || s.port(group.dev, group.port).Source != "unifi" {
			continue
		}
		seen[group] = true
		if busy(group) || s.fdbViews[group] != nil {
			continue
		}
		remote, members := s.nasBondPeer(group, done)
		if remote.port == "" || busy(remote) || reserved[end{remote.dev, ""}] {
			continue
		}
		for _, m := range members {
			done[m] = true
		}
		out = append(out, cand{
			a: group, b: remote, src: model.LinkFDB, conf: model.ConfFDB,
			evidence: []string{fmt.Sprintf("%s %s learned the MAC of %s %s. Both groups report %d active members. Port pairing unknown.",
				s.name(group.dev), group.port, s.name(remote.dev), remote.port, len(members))},
		})
	}
	return out
}

func (s *state) nasBondPeer(group end, done map[end]bool) (end, []end) {
	var members []end
	var speeds, peerSpeeds []int
	var peer end
	for _, p := range s.ifaces[group.dev] {
		if p.BondParent != group.port {
			continue
		}
		k := end{group.dev, p.Name}
		if done[k] || p.Source != "unifi" || p.LACPPartner != "" || !p.Kind.IsPhysical() || !p.OperUp || p.SpeedMbps <= 0 {
			return end{}, nil
		}
		members = append(members, k)
		speeds = append(speeds, p.SpeedMbps)
		v := s.fdbViews[k]
		if v == nil {
			continue
		}
		if v.unknown != 0 {
			return end{}, nil
		}
		for id, macs := range v.known {
			d := s.devs[id]
			if d.Kind != model.KindNAS || d.Observed || s.isInfra(id) || len(macs) != 1 {
				return end{}, nil
			}
			nic := s.port(id, s.farPort(id, macs))
			if nic == nil || nic.Source != "synology" || nic.Kind != model.IfBond || !nic.OperUp ||
				nic.MAC != macs[0] || s.wifiMACs[nic.MAC] || peer.port != "" {
				return end{}, nil
			}
			peer = end{id, nic.Name}
		}
	}
	if peer.port == "" || len(members) < 2 {
		return end{}, nil
	}
	nic := s.port(peer.dev, peer.port)
	for id, d := range s.devs {
		if id != peer.dev && slices.Contains(d.MACs, nic.MAC) {
			return end{}, nil
		}
	}
	// A second sighting outside this group could mean a switch in between.
	for k, v := range s.fdbViews {
		if !slices.Contains(members, k) && slices.Contains(v.known[peer.dev], nic.MAC) {
			return end{}, nil
		}
	}
	total := 0
	for _, p := range s.ifaces[peer.dev] {
		if p.BondParent != peer.port {
			continue
		}
		if p.Source != "synology" || !p.Kind.IsPhysical() || !p.OperUp || p.MAC != "" || p.LACPPartner != "" {
			return end{}, nil // preserve confirmed jacks and stronger evidence
		}
		peerSpeeds = append(peerSpeeds, p.SpeedMbps)
		total += p.SpeedMbps
	}
	slices.Sort(speeds)
	slices.Sort(peerSpeeds)
	if !slices.Equal(speeds, peerSpeeds) || nic.SpeedMbps != total {
		return end{}, nil
	}
	return peer, members
}
