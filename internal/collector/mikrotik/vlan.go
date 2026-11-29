package mikrotik

import (
	"slices"
	"strconv"
	"strings"
)

type portVLAN struct {
	native int
	tagged []int
	all    bool
}

// portVLANs reads bridge VLAN filtering (M16, decision 0031): a port's
// untagged VLAN is its PVID (none when it admits only tagged frames); tagged
// are the bridge VLAN rows that list it in current-tagged (or tagged). A port
// on a bridge without vlan-filtering passes every tag. Synthetic fixtures
// only: not verified on a real RouterOS bridge.
func portVLANs(brs []Bridge, ports []BridgePort, vlans []BridgeVLAN) map[string]portVLAN {
	filtering := map[string]bool{}
	for _, b := range brs {
		filtering[b.Name] = b.VLANFiltering == "true" || b.VLANFiltering == "yes"
	}
	out := map[string]portVLAN{}
	for _, p := range ports {
		if p.Disabled == "true" || p.Interface == "" {
			continue
		}
		v := portVLAN{native: 1}
		if n, err := strconv.Atoi(p.PVID); err == nil && n > 0 && n < 4095 {
			v.native = n
		}
		if !filtering[p.Bridge] {
			v.all = true
		} else if p.FrameTypes == "admit-only-vlan-tagged" {
			v.native = 0
		}
		out[p.Interface] = v
	}
	for _, r := range vlans {
		if r.Disabled == "true" || !filtering[r.Bridge] {
			continue
		}
		list := r.CurrentTagged
		if list == "" {
			list = r.Tagged
		}
		ids := vlanIDs(r.VLANIDs)
		for _, name := range strings.Split(list, ",") {
			name = strings.TrimSpace(name)
			v, ok := out[name]
			if !ok { // the bridge itself (its CPU port), or a port not on it
				continue
			}
			for _, id := range ids {
				if id != v.native && !slices.Contains(v.tagged, id) {
					v.tagged = append(v.tagged, id)
				}
			}
			slices.Sort(v.tagged)
			out[name] = v
		}
	}
	return out
}

// vlanIDs parses "10,20,30-32" (ranges capped at 4094 IDs).
func vlanIDs(s string) []int {
	var out []int
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		lo, hi, isRange := strings.Cut(part, "-")
		a, err := strconv.Atoi(lo)
		if err != nil || a < 1 || a > 4094 {
			continue
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil || b < a || b > 4094 {
				continue
			}
		}
		for i := a; i <= b; i++ {
			out = append(out, i)
		}
	}
	return out
}
