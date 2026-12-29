package snmp

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// A FortiSwitch lists its trunks (LACP aggregates, among them the ones FortiLink
// makes by itself to the FortiGate and to other switches) and their ports only in
// a text of its own: its ifStackTable has no trunks, and its LAG-MIB has no row per
// port. Decision 0185.

// fortiTrunk is one trunk and the ports in it.
type fortiTrunk struct {
	name  string
	ports []string
}

// fortiTrunks reads that text, "<trunk>: <port>  <port> ::<trunk>: <port> ::".
// Every trunk ends in "::", so what comes after the last one is a text cut short,
// whose last port could be half a name: it is left out.
func fortiTrunks(s string) []fortiTrunk {
	parts := strings.Split(s, "::")
	var out []fortiTrunk
	for _, p := range parts[:len(parts)-1] {
		i := strings.LastIndexByte(p, ':')
		if i < 0 {
			continue
		}
		t := fortiTrunk{name: strings.TrimSpace(p[:i]), ports: strings.Fields(p[i+1:])}
		if t.name != "" && len(t.ports) > 0 {
			out = append(out, t)
		}
	}
	return out
}

// fortiBonds makes the trunks bonds (IF-MIB gives them ifType 54, not 161) and
// puts their ports in them.
func fortiBonds(w Walk, rows []*ifRow) {
	named := func(s string) *ifRow {
		if i := slices.IndexFunc(rows, func(r *ifRow) bool { return r.Name == s }); i >= 0 {
			return rows[i]
		}
		return nil
	}
	for _, t := range fortiTrunks(w.Text(fswTrunks)) {
		b := named(t.name)
		if b == nil {
			continue
		}
		for _, p := range t.ports {
			if m := named(p); m != nil && m != b && m.Kind.IsPhysical() {
				m.BondParent, b.Kind = b.Name, model.IfBond
			}
		}
	}
}

// fortiTraffic is what the ports in the trunks received and sent.
func fortiTraffic(w Walk, rows []*ifRow) []model.Traffic {
	var out []model.Traffic
	for _, r := range rows {
		in, okIn := w[ifHCInOctets+"."+strconv.Itoa(r.index)]
		sent, okOut := w[ifHCOutOctets+"."+strconv.Itoa(r.index)]
		if r.BondParent != "" && r.OperUp && okIn && okOut {
			out = append(out, model.Traffic{DeviceKey: "self", Port: r.Name, In: in.Uint, Out: sent.Uint})
		}
	}
	return out
}

// scrubFortiTrunks replaces the names in the text, and keeps its form.
func scrubFortiTrunks(s string, label func(string) string) string {
	parts := strings.Split(s, "::")
	for n, p := range parts {
		i := strings.LastIndexByte(p, ':')
		if i < 0 {
			parts[n] = replaceFields(p, label)
			continue
		}
		name := p[:i]
		if t := strings.TrimSpace(name); t != "" {
			name = strings.Replace(name, t, label(t), 1)
		}
		parts[n] = name + ":" + replaceFields(p[i+1:], label)
	}
	return strings.Join(parts, "::")
}

// replaceFields runs f over every word of s and keeps the spaces between them.
func replaceFields(s string, f func(string) string) string {
	words := strings.Split(s, " ")
	for i, w := range words {
		if w != "" {
			words[i] = f(w)
		}
	}
	return strings.Join(words, " ")
}
