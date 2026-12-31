package snmp

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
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

// fortiFactory is the address Fortinet devices leave the factory with, to set them up.
var fortiFactory = netip.MustParsePrefix("192.168.1.99/24")

// fortiAddresses leaves out the factory address of a Fortinet device that isn't used at
// it. It stays set after the device got an address of its own: on a management port
// without a cable, or on a FortiSwitch as a second address of "internal". The others
// have it too, so it would be an IP conflict between all of them. It is kept when the device
// is read at it, when it is the only address of an interface that is up, beside another one
// in the same network, and when its interface isn't known.
func fortiAddresses(addrs []model.Address, rows []*ifRow, mgmtIP string) []model.Address {
	i := slices.IndexFunc(addrs, func(a model.Address) bool {
		return a.IP == fortiFactory.Addr().String() && a.PrefixLen == fortiFactory.Bits()
	})
	if i < 0 || addrs[i].Interface == "" || addrs[i].IP == mgmtIP {
		return addrs
	}
	port := addrs[i].Interface
	if slices.ContainsFunc(rows, func(r *ifRow) bool { return r.Name == port && r.OperUp }) {
		second := false
		for n, a := range addrs {
			if n == i || a.Interface != port {
				continue
			}
			if ip, err := netip.ParseAddr(a.IP); err == nil && fortiFactory.Contains(ip) {
				return addrs
			}
			second = true
		}
		if !second {
			return addrs
		}
	}
	return slices.Delete(addrs, i, i+1)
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

// macReads is how often the MAC table is read again before giving up on it.
const macReads = 4

// steadyMACs makes sure that the MAC table in w is one table. A FortiSwitch numbers
// its rows, so when an entry comes or goes between reading the ports and reading the
// addresses, the rows shift and an address gets its neighbour's port. The addresses
// were read last: the rest is read again, then the addresses, until those are the same
// before and after. A table that keeps changing is replaced by the last one that held
// still, or left out. Never in part: a port with some of its devices missing looks like
// a cable to the one that is left.
func (c *Collector) steadyMACs(ctx context.Context, w Walk, walkInto func(Walk, string) error) (problem string, err error) {
	before := w.Column(dot1dTpFdbAddress)
	numbered := false
	for k := range before {
		numbered = numbered || len(arcs(k)) != 6
	}
	if !numbered { // no table, or the MAC is the index as in the MIB: the columns can't run apart
		return "", nil
	}
	columns := []string{dot1dTpFdbPort, dot1dTpFdbStatus, dot1dTpFdbAddress}
	use := func(table Walk) {
		maps.DeleteFunc(w, func(oid string, _ Value) bool {
			return slices.ContainsFunc(columns, func(col string) bool { return strings.HasPrefix(oid, col+".") })
		})
		maps.Copy(w, table)
	}
	why := fmt.Sprintf("it changed during each of %d reads", macReads)
reads:
	for range macReads {
		table := Walk{}
		for _, col := range columns {
			if err := walkInto(table, col); err != nil {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				why = err.Error()
				break reads
			}
		}
		after := table.Column(dot1dTpFdbAddress)
		if maps.EqualFunc(before, after, func(a, b Value) bool { return slices.Equal(a.Bytes, b.Bytes) }) {
			use(table)
			c.macs.Store(&table)
			return "", nil
		}
		before = after
	}
	if last := c.macs.Load(); last != nil {
		use(*last)
		return "MAC table: " + why + "; the one of an earlier scan is used", nil
	}
	use(nil)
	return "MAC table: " + why + "; left out of this scan", nil
}
