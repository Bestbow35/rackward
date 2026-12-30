package snmp

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Centec switches (CentecOS, decision 0193). Seen on a V530-24T8X: no sysServices, no BRIDGE- or
// Q-BRIDGE-MIB, an ENTITY-MIB without classes, and every port the same ifType, copper or cage.

// centec is what a Centec switch says it is.
type centec struct {
	model   string // "V530-24T8X"; only the family ("V530") when the agent says no more
	version string
}

// centecSwitches are the families known to be switches. Others use Centec's enterprise number too
// (FS sells its switches under its own name), so the number alone says nothing about the device.
var centecSwitches = []string{"E330", "E530", "V520", "V530", "V531", "V580", "V680", "V681"}

// centecDescr reads "CentecOS software, V530 24T8X, Version 6.0.1.r1; Copyright …".
var centecDescr = regexp.MustCompile(`^CentecOS software, ([A-Z]\d{3})(?:[ -]([0-9A-Z-]+))?, Version ([^\s;,]+)`)

// centecSwitch is nil for anything that isn't a Centec switch known here.
func centecSwitch(w Walk) *centec {
	oid := w[sysObjectID].Str
	if !strings.HasPrefix(oid, centecEnterprise+".") {
		return nil
	}
	var family, ports, version string
	if m := centecDescr.FindStringSubmatch(w.Text(sysDescr)); m != nil {
		family, ports, version = m[1], m[2], m[3]
	}
	if family == "" && oid == centecV530 {
		family = "V530"
	}
	if !slices.Contains(centecSwitches, family) {
		return nil
	}
	// ENTITY-MIB has the model without its family: "24T8X".
	if s := strings.TrimSpace(w.Text(entPhysicalModelName + "." + entityRow(w))); s != "" {
		ports = strings.TrimLeft(strings.TrimPrefix(s, family), " -")
	}
	return &centec{model: strings.TrimRight(family+"-"+ports, "-"), version: version}
}

func (c *centec) device(d *model.Device) {
	d.Vendor, d.Model, d.OS = "Centec", c.model, "CentecOS"
	d.OSVersion = cmp.Or(d.OSVersion, c.version)
}

// centecPorts are the kinds of a model's ports in the order of their numbers. Only models somebody
// recorded: the ports of any other stay plain Ethernet.
var centecPorts = map[string][]struct {
	kind model.InterfaceKind
	n    int
}{
	"V530-24T8X": {{model.IfRJ45, 24}, {model.IfSFPPlus, 8}},
}

// port is the kind of the port called name ("eth-0-25"), "" when it isn't known.
func (c *centec) port(name string) model.InterfaceKind {
	s, ok := strings.CutPrefix(name, "eth-0-")
	n, err := strconv.Atoi(s)
	if !ok || err != nil || n < 1 {
		return ""
	}
	for _, p := range centecPorts[c.model] {
		if n <= p.n {
			return p.kind
		}
		n -= p.n
	}
	return ""
}

// addresses are the switch's own, without the link-local networks between its own parts. Its IP-MIB
// numbers interfaces its own way (vlan200 is 40 there and 4296 in IF-MIB, and 5 isn't port 5), so
// which one an address is on isn't known.
func (*centec) addresses(w Walk) []model.Address {
	return slices.DeleteFunc(addresses(w, nil), func(a model.Address) bool { return strings.HasPrefix(a.IP, "169.254.") })
}

// onPorts drops the neighbours heard on a VLAN: LLDP's table of local ports has the VLANs in it too,
// and no cable ends in one.
func (*centec) onPorts(nbrs []model.Neighbor, rows []*ifRow) []model.Neighbor {
	return slices.DeleteFunc(nbrs, func(n model.Neighbor) bool {
		return slices.ContainsFunc(rows, func(r *ifRow) bool { return r.Name == n.LocalPort && r.Kind == model.IfVLAN })
	})
}

// noMACTable: the agent has nothing about bridging at all, so the MAC tables of the switches around
// it have to say where it is (decision 0188). Not when a part of the read failed.
func (*centec) noMACTable(w Walk, raw collector.Raw) bool {
	if _, failed := raw["_missing.txt"]; failed {
		return false
	}
	for _, col := range []string{dot1dBasePortIfIndex, dot1dTpFdbPort, dot1qTpFdbPort} {
		if len(w.Column(col)) > 0 {
			return false
		}
	}
	return true
}
