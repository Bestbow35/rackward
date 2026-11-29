package swos

import (
	"errors"
	"slices"
)

// SwitchOS VLAN modes (fwd.b "vlan", per port): 0 disabled (VLAN-unaware:
// every frame passes as it came), 1 optional (VLANs in the table are enforced,
// any other tag passes), 2 enabled (tags not in the table are dropped), 3
// strict (as enabled, and the ingress port must be a member).
const (
	vlanDisabled = 0
	vlanOptional = 1
)

// Receive filters (fwd.b "vlni", per port): 0 any, 1 only tagged (no
// untagged VLAN), 2 only untagged (nothing tagged).
const (
	recvTagged    = 1
	recvUntagged  = 2
	maxSwitchVLAN = 4094
)

// applyVLANs sets each port's VLANs from fwd.b (mode, receive filter, default
// VLAN ID) and vlan.b (VLAN ID + member bitmask per entry; nil when not read).
//
// The untagged VLAN is the default VLAN ID (dvid); tagged are the table VLANs
// the port is a member of; a port in mode disabled or optional also passes
// every other tag (VLANAll). Verified on SwOS 2.18 with an empty VLAN table
// only: the vlan.b entry format (vid, mbr) is MikroTik's documented one.
func applyVLANs(fwd, table *Value, ports []*port) error {
	mode, ok := fwd.Get("vlan")
	if !ok || mode.Kind != KindArray {
		return errors.New(`no "vlan" array`)
	}
	at := func(key string, i int) int {
		v, ok := fwd.Get(key)
		if !ok || v.Kind != KindArray || i >= len(v.Items) || v.Items[i].Kind != KindInt {
			return -1
		}
		return small(v.Items[i].Int)
	}
	member := map[int][]int{} // port index → VLAN IDs
	if table != nil && table.Kind == KindArray {
		for i := range table.Items {
			e := &table.Items[i]
			vid := intField(e, "vid")
			mbr, ok := e.Get("mbr")
			if vid < 1 || vid > maxSwitchVLAN || !ok || mbr.Kind != KindInt {
				continue
			}
			for p := range ports {
				if mbr.Int&(1<<uint(p)) != 0 {
					member[p] = append(member[p], vid)
				}
			}
		}
	}
	for i, p := range ports {
		m := at("vlan", i)
		if m < 0 {
			continue
		}
		pvid, recv := at("dvid", i), at("vlni", i)
		if pvid < 1 || pvid > maxSwitchVLAN {
			pvid = 1
		}
		var tagged []int
		for _, v := range member[i] {
			if v != pvid && !slices.Contains(tagged, v) {
				tagged = append(tagged, v)
			}
		}
		slices.Sort(tagged)
		p.NativeVLAN, p.TaggedVLANs, p.VLANAll = pvid, tagged, m == vlanDisabled || m == vlanOptional
		switch recv {
		case recvTagged:
			p.NativeVLAN = 0
		case recvUntagged:
			p.TaggedVLANs, p.VLANAll = nil, false
		}
	}
	return nil
}
