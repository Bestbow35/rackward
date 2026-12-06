package snmp

import (
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// carriers maps the ifIndex of a logical interface (a Junos unit
// "ge-0/0/1.0", a VLAN sub-interface "eth0.10") to the port that carries it:
// the physical port or aggregate under it. Agents that run LLDP, bridging or
// LACP on such interfaces report them in BRIDGE-MIB, LLDP-MIB and LAG-MIB
// rows, but the cable and the MAC table belong to the port.
//
// The layering comes from IF-MIB ifStackTable, followed down while each layer
// has exactly one interface under it. Without a stack entry, the name
// convention "<port>.<number>" is used. Physical ports are never mapped, and an
// aggregate is only ever mapped to another aggregate (its unit "ae0.0" to
// "ae0"), never to one of its members.
func carriers(w Walk, rows map[int]*ifRow) map[int]int {
	lower := map[int][]int{} // higher ifIndex → the ifIndexes under it
	for k, v := range w.Column(ifStackStatus) {
		a := arcs(k)
		if len(a) != 2 || a[0] <= 0 || a[1] <= 0 {
			continue
		}
		if n, ok := v.Number(); ok && n != 1 { // active(1) only
			continue
		}
		lower[a[0]] = append(lower[a[0]], a[1])
	}
	byName := map[string]*ifRow{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	carrier := func(r *ifRow) bool { return r.Kind.IsPhysical() || r.Kind == model.IfBond }

	out := map[int]int{}
	for _, r := range sortedRows(rows) {
		if r.Kind.IsPhysical() {
			continue
		}
		var under *ifRow
		if _, stacked := lower[r.index]; stacked {
			n := r.index
			for range 4 { // a unit on a VLAN on a port is as deep as it gets
				l := lower[n]
				if len(l) != 1 || rows[l[0]] == nil {
					break
				}
				n = l[0]
				if carrier(rows[n]) {
					under = rows[n]
					break
				}
			}
		} else if i := strings.LastIndexByte(r.Name, '.'); i > 0 && digits(r.Name[i+1:]) {
			if p := byName[r.Name[:i]]; p != nil && carrier(p) {
				under = p
			}
		}
		if under == nil || (r.Kind == model.IfBond && under.Kind != model.IfBond) {
			continue
		}
		out[r.index] = under.index
	}
	return out
}

func digits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}
