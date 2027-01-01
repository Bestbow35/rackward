package snmp

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// ifRow is one IF-MIB row.
type ifRow struct {
	index int
	model.Interface
}

// Parse turns a walk into a snapshot. Pure: no I/O.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	b, ok := raw[WalkFile]
	if !ok {
		return nil, errors.New("snmp: " + WalkFile + " missing")
	}
	w, err := ParseWalk(b)
	if err != nil {
		return nil, fmt.Errorf("snmp: %w", err)
	}
	descr := w.Text(sysDescr)
	if _, ok := w.Get(sysDescr); !ok {
		return nil, errors.New("snmp: no sysDescr (the agent's system group is missing)")
	}
	snap := collector.NewSnapshot(name, Kind)
	q := quirksFor(w)

	dev := model.Device{
		Key:    "self",
		Name:   strings.TrimSpace(w.Text(sysName)),
		Vendor: vendorOf(w[sysObjectID].Str),
		Status: model.StatusUp,
		Source: Kind,
	}
	if dev.Name == "" {
		dev.Name = strings.TrimSpace(w.Text(lldpLocSysName))
	}
	dev.MayBeGuest = dev.Vendor == netSNMP // an agent of the operating system, which can be a VM's
	// The address Rackward reaches the agent on is its management address.
	if ip, err := netip.ParseAddr(strings.TrimSpace(string(raw[TargetFile]))); err == nil {
		dev.MgmtIP = ip.Unmap().String()
	}
	entity(w, &dev)
	q.device(w, &dev, descr)
	if m := macBytes(w[dot1dBaseBridgeAddress].Bytes); model.UsableMAC(m) {
		dev.MACs = append(dev.MACs, m)
	}
	if c := chassisID(w[lldpLocChassisIDSubtype], w[lldpLocChassisID]); c != "" {
		dev.ChassisID = c
		if m := model.MustMAC(c); model.UsableMAC(m) && !slices.Contains(dev.MACs, m) {
			dev.MACs = append(dev.MACs, m)
		}
	}

	rows := interfaces(w, q)
	if q.cisco {
		rows = ciscoRows(w, rows)
	}
	fortiBonds(w, rows)
	byIndex := map[int]*ifRow{}
	for _, r := range rows {
		byIndex[r.index] = r
	}
	// ifIndex → the interface a BRIDGE-, LAG- or LLDP-MIB row means by it:
	// itself, or the port under a logical interface (stack.go).
	under := carriers(w, byIndex)
	at := func(n int) int {
		if p, ok := under[n]; ok {
			return p
		}
		return n
	}
	bridge := bridgePorts(w)
	for bp, n := range bridge {
		bridge[bp] = at(n)
	}
	lag(w, byIndex, at)
	vlans(w, bridge, byIndex)
	if q.cisco {
		ciscoLinks(w, byIndex)
	}

	fdb, extra := macTable(w, macPorts(w, bridge), byIndex)
	if perVLAN(w) {
		for i := range fdb {
			fdb[i].VLAN = 1
		}
		more, err := vlanTables(raw, bridge, byIndex, at)
		if err != nil {
			return nil, fmt.Errorf("snmp: %w", err)
		}
		fdb = append(fdb, more...)
	}
	if hasRadio(w) { // who is on the Wi-Fi is no cable
		fdb = slices.DeleteFunc(fdb, func(e model.FDBEntry) bool {
			return slices.ContainsFunc(rows, func(r *ifRow) bool { return r.Name == e.Port && r.Kind == model.IfWireless })
		})
	}
	if q.esxi { // a hypervisor; its vSwitches serve no BRIDGE-MIB anyway
		dev.Kind = model.KindServer
	} else if q.cisco && len(w.Column(bsnAPName)) == 0 && ciscoAP.MatchString(dev.Model+" "+descr) {
		dev.Kind = model.KindAP
	} else if len(w.Column(bsnAPName)) > 0 && len(fdb) == 0 { // a wireless controller (a switch can be one too)
		dev.Kind = model.KindOther
	} else if q.centec != nil || len(bridge) > 1 || len(fdb) > 0 || q.cisco && 2*len(w.Column(vmVlan)) > physicalPorts(rows) {
		dev.Kind = model.KindSwitch
	} else if n, ok := w[sysServices].Number(); ok && n&4 != 0 {
		dev.Kind = model.KindRouter
	} else {
		dev.Kind = model.KindOther
	}
	pw := &powerParse{dev: &dev}
	pw.parse(w)
	snap.Devices = append(snap.Devices, dev)
	snap.Power = append(snap.Power, pw.power...)
	if len(pw.health) > 0 {
		snap.Health = append(snap.Health, pw.health...)
		snap.HealthRead = append(snap.HealthRead, dev.Key) // read every cycle: a power cut can't wait for schedule.health
	}
	if q.esxi {
		esxiGuests(snap, w, dev.Key)
		if esxiStorage(snap, w, dev.Key) && !slices.Contains(snap.HealthRead, dev.Key) {
			snap.HealthRead = append(snap.HealthRead, dev.Key)
		}
	}

	if q.cisco {
		if !controller(snap, w) && dev.Kind == model.KindAP && hasRadio(w) {
			ownRadios(snap, w, rows, dev.Key)
		}
	}

	nbrs, warn := neighbors(w, byIndex, at)
	if q.centec != nil {
		nbrs = q.centec.onPorts(nbrs, rows)
		snap.NoMACTable = q.centec.noMACTable(w, raw)
	}
	if q.cisco {
		cdp(snap, w, byIndex, at, dev.Key, nbrs)
	}
	for _, r := range rows {
		r.DeviceKey, r.Source = dev.Key, Kind
		snap.Interfaces = append(snap.Interfaces, r.Interface)
	}
	if q.forti {
		snap.Traffic = fortiTraffic(w, rows)
	}
	for _, i := range extra {
		i.DeviceKey, i.Source = dev.Key, Kind
		snap.Interfaces = append(snap.Interfaces, i)
	}
	for _, e := range fdb {
		e.DeviceKey, e.Source = dev.Key, Kind
		snap.FDB = append(snap.FDB, e)
	}
	for _, n := range nbrs {
		n.DeviceKey, n.Source = dev.Key, Kind
		snap.Neighbors = append(snap.Neighbors, n)
	}
	for _, m := range warn {
		snap.Warnf("%s", m)
	}
	addrs := addresses(w, byIndex)
	if q.centec != nil {
		addrs = q.centec.addresses(w)
	}
	if vendorOf(w[sysObjectID].Str) == "Fortinet" {
		addrs = fortiAddresses(addrs, rows, dev.MgmtIP)
	}
	for _, a := range addrs {
		a.DeviceKey, a.Source = dev.Key, Kind
		snap.Addresses = append(snap.Addresses, a)
	}
	own := map[string]bool{}
	for _, d := range snap.Devices { // also what is on the map already: a controller's Wi-Fi clients
		for _, m := range d.MACs {
			own[m] = true
		}
	}
	for _, i := range snap.Interfaces {
		own[i.MAC] = true
	}
	snap.AddClients(own, nil, arp(w, byIndex))
	if len(rows) == 0 {
		snap.Warnf("no IF-MIB interfaces: the agent's view may exclude ifTable")
	}
	if m, ok := raw["_missing.txt"]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			snap.Warnf("not read: %s", l)
		}
	}
	snap.Sort()
	return snap, nil
}

// physicalPorts counts the ports a cable can plug into.
func physicalPorts(rows []*ifRow) int {
	n := 0
	for _, r := range rows {
		if r.Kind.IsPhysical() {
			n++
		}
	}
	return n
}

// topChassis is the ENTITY-MIB index of the chassis (class 3) at the top of the containment tree, "" without one. In a
// stack (class 11) that is its first member: a switch that can be stacked sits in one even when it is alone.
func topChassis(w Walk) string {
	class := w.Column(entPhysicalClass)
	in := func(idx string) string {
		n, _ := w[entPhysicalContainedIn+"."+idx].Number()
		return strconv.FormatInt(n, 10)
	}
	best := ""
	for idx, v := range class {
		if n, _ := v.Number(); n != 3 {
			continue
		}
		if up := in(idx); up != "0" {
			if n, _ := class[up].Number(); n != 11 || in(up) != "0" {
				continue
			}
		}
		if best == "" || atoi(idx) < atoi(best) {
			best = idx
		}
	}
	return best
}

// entityRow is the ENTITY-MIB index of the device itself: its chassis, or, when the agent gives no
// class for anything, the only entry that says what it is. "" when there is no telling.
func entityRow(w Walk) string {
	if best := topChassis(w); best != "" || len(w.Column(entPhysicalClass)) > 0 {
		return best
	}
	only := ""
	for _, col := range []string{entPhysicalModelName, entPhysicalSerialNum, entPhysicalSoftwareRev, entPhysicalMfgName} {
		for idx, v := range w.Column(col) {
			if strings.TrimSpace(v.Text()) == "" || idx == only {
				continue
			}
			if up, ok := w[entPhysicalContainedIn+"."+idx].Number(); only != "" || ok && up != 0 {
				return ""
			}
			only = idx
		}
	}
	return only
}

// entity fills model, vendor, serial and version from the ENTITY-MIB entry of the device.
func entity(w Walk, d *model.Device) {
	best := entityRow(w)
	if best == "" {
		return
	}
	str := func(col string) string { return strings.TrimSpace(w.Text(col + "." + best)) }
	if s := str(entPhysicalModelName); s != "" {
		d.Model = s
	}
	if s := str(entPhysicalMfgName); s != "" {
		d.Vendor = s
	}
	if s := str(entPhysicalSerialNum); s != "" {
		d.Serial = s
	}
	if s := str(entPhysicalSoftwareRev); s != "" {
		d.OSVersion = s
	}
}

// interfaces builds one row per IF-MIB interface (loopbacks skipped).
// Names: ifName when unique on the device, else ifDescr, else "if<index>";
// the other one becomes an alias. ifAlias (user text) is the label.
func interfaces(w Walk, q quirks) []*ifRow {
	idx := map[int]bool{}
	for _, col := range []string{ifDescr, ifType, ifName} {
		for k := range w.Column(col) {
			if n := atoi(k); n > 0 {
				idx[n] = true
			}
		}
	}
	list := make([]int, 0, len(idx))
	for n := range idx {
		list = append(list, n)
	}
	sort.Ints(list)

	count := map[string]int{}
	for _, n := range list {
		for _, col := range []string{ifName, ifDescr} {
			if s := strings.TrimSpace(w.Text(fmt.Sprintf("%s.%d", col, n))); s != "" {
				count[col+"|"+s]++
			}
		}
	}
	var rows []*ifRow
	pos := 0
	for _, n := range list {
		at := func(col string) Value { return w[fmt.Sprintf("%s.%d", col, n)] }
		t, _ := at(ifType).Number()
		if t == 24 { // softwareLoopback
			continue
		}
		r := &ifRow{index: n}
		r.Kind = kindOf(t)
		nm, ds := strings.TrimSpace(at(ifName).Text()), strings.TrimSpace(at(ifDescr).Text())
		switch {
		case q.labelNames:
			r.Name = fmt.Sprintf("Port%d", n)
			r.Label = cmp.Or(nm, ds)
		case nm != "" && count[ifName+"|"+nm] == 1:
			r.Name = nm
		case ds != "" && count[ifDescr+"|"+ds] == 1:
			r.Name = ds
		default:
			r.Name = fmt.Sprintf("if%d", n)
		}
		if !q.labelNames {
			for _, a := range []string{nm, ds} {
				if a != "" && a != r.Name && !slices.Contains(r.Aliases, a) {
					r.Aliases = append(r.Aliases, a)
				}
			}
			if al := strings.TrimSpace(at(ifAlias).Text()); al != "" && al != r.Name {
				r.Label = al
			}
		}
		if m := macBytes(at(ifPhysAddress).Bytes); model.UsableMAC(m) {
			r.MAC = m
		}
		if q.edgeos && r.Kind == model.IfEthernet {
			r.Kind = edgeosKind(r.Name)
		}
		if q.linux && r.Kind == model.IfEthernet {
			r.Kind = linuxKind(r.Name, func(s string) bool { return count[ifName+"|"+s] > 0 || count[ifDescr+"|"+s] > 0 })
		}
		if q.forti && nm == "internal" && r.Kind == model.IfEthernet {
			r.Kind = model.IfVirtual // the switch's own address, no socket
		}
		if q.sfp[n] && r.Kind == model.IfEthernet {
			r.Kind = model.IfSFP
		}
		if q.centec != nil && r.Kind == model.IfEthernet {
			r.Kind = cmp.Or(q.centec.port(r.Name), r.Kind)
		}
		admin, _ := at(ifAdminStatus).Number()
		oper, _ := at(ifOperStatus).Number()
		r.OperUp = oper == 1 && admin != 2
		if r.OperUp {
			if hs, ok := at(ifHighSpeed).Number(); ok && hs > 0 {
				r.SpeedMbps = int(hs)
			} else if s, ok := at(ifSpeed).Number(); ok && s > 0 && s < 4294967295 {
				r.SpeedMbps = int(s / 1_000_000)
			}
		}
		if r.Kind.IsPhysical() {
			pos++
			r.PortIndex = pos
		}
		rows = append(rows, r)
	}
	return rows
}

// kindOf maps IANAifType to an interface kind.
func kindOf(t int64) model.InterfaceKind {
	switch t {
	case 6, 62, 69, 117: // ethernetCsmacd, fastEther, fastEtherFX, gigabitEthernet
		return model.IfEthernet
	case 161: // ieee8023adLag
		return model.IfBond
	case 135, 136: // l2vlan, l3ipvlan
		return model.IfVLAN
	case 209: // bridge
		return model.IfBridge
	case 71: // ieee80211
		return model.IfWireless
	}
	return model.IfVirtual
}

// bridgePorts maps BRIDGE-MIB port numbers to ifIndex.
func bridgePorts(w Walk) map[int]int {
	out := map[int]int{}
	for k, v := range w.Column(dot1dBasePortIfIndex) {
		if n, ok := v.Number(); ok && n > 0 {
			out[atoi(k)] = int(n)
		}
	}
	return out
}

// macPorts is bridge for the MAC table. A FortiSwitch numbers the rows of
// dot1dBasePortTable, and only its MAC table names a port by the bridge port: the
// VLANs (dot1qPortVlanTable) go by the row, like bridge.
func macPorts(w Walk, bridge map[int]int) map[int]int {
	ports := w.Column(dot1dBasePort)
	if len(ports) == 0 {
		return bridge
	}
	out := map[int]int{}
	for k, v := range ports {
		if n, ok := v.Number(); ok && n > 0 {
			if i, ok := bridge[atoi(k)]; ok {
				out[int(n)] = i
			}
		}
	}
	return out
}

// lag applies IEEE8023-LAG-MIB: member → aggregate, LACP partner system and port.
func lag(w Walk, rows map[int]*ifRow, at func(int) int) {
	for k, v := range w.Column(dot3adAggPortAttachedAggID) {
		m, agg := rows[at(atoi(k))], 0
		if n, ok := v.Number(); ok {
			agg = at(int(n))
		}
		if m == nil || agg <= 0 || agg == m.index || rows[agg] == nil {
			continue
		}
		m.BondParent = rows[agg].Name
		rows[agg].Kind = model.IfBond
		if p := macBytes(w[dot3adAggPortPartnerOperSystemID+"."+k].Bytes); model.UsableMAC(p) {
			m.LACPPartner = p
			if n, ok := w[dot3adAggPortPartnerOperPort+"."+k].Number(); ok && n > 0 {
				m.LACPPartnerPort = int(n)
			}
		}
	}
}

// vlans applies Q-BRIDGE-MIB: native VLAN (PVID) and tagged VLANs per port.
func vlans(w Walk, bridge map[int]int, rows map[int]*ifRow) {
	for k, v := range w.Column(dot1qPvid) {
		if r := rows[bridge[atoi(k)]]; r != nil {
			if n, ok := v.Number(); ok && n > 0 && n < 4095 {
				r.NativeVLAN = int(n)
			}
		}
	}
	untagged := w.Column(dot1qVlanStaticUntaggedPorts)
	for k, v := range w.Column(dot1qVlanStaticEgressPorts) {
		vid := atoi(k)
		if vid <= 0 || vid > 4094 {
			continue
		}
		un := untagged[k].Bytes
		for _, bp := range bitmapPorts(v.Bytes) {
			if inBitmap(un, bp) {
				continue
			}
			if r := rows[bridge[bp]]; r != nil && !containsInt(r.TaggedVLANs, vid) {
				r.TaggedVLANs = append(r.TaggedVLANs, vid)
			}
		}
	}
	for _, r := range rows {
		sort.Ints(r.TaggedVLANs)
	}
}

// bitmapPorts lists the bridge ports set in a PortList (bit 7 of byte 0 = port 1).
func bitmapPorts(b []byte) []int {
	var out []int
	for i, x := range b {
		for bit := range 8 {
			if x&(0x80>>bit) != 0 {
				out = append(out, i*8+bit+1)
			}
		}
	}
	return out
}

func inBitmap(b []byte, port int) bool {
	i := (port - 1) / 8
	return port > 0 && i < len(b) && b[i]&(0x80>>((port-1)%8)) != 0
}

// macTable reads the MAC table: Q-BRIDGE when the agent has it, else
// BRIDGE-MIB. Entries the agent marks as its own (status self) or invalid
// are dropped. A bridge port with no ifIndex (some switches put their LAGs
// there) gets its own interface "BridgePort<n>", so its MACs aren't lost.
func macTable(w Walk, bridge map[int]int, rows map[int]*ifRow) ([]model.FDBEntry, []model.Interface) {
	type ent struct {
		mac  string
		vlan int
		port int
	}
	var list []ent
	if q := w.Column(dot1qTpFdbPort); len(q) > 0 {
		vlanOf := map[int]int{} // fdbId → VLAN
		for k, v := range w.Column(dot1qVlanFdbID) {
			a := arcs(k)
			if n, ok := v.Number(); ok && len(a) == 2 && n > 0 {
				vlanOf[int(n)] = a[1]
			}
		}
		status := w.Column(dot1qTpFdbStatus)
		for k, v := range q {
			a := arcs(k)
			if len(a) != 7 || skipStatus(status[k]) {
				continue
			}
			p, _ := v.Number()
			vlan := vlanOf[a[0]]
			if vlan == 0 && len(vlanOf) == 0 && a[0] > 0 && a[0] < 4095 {
				vlan = a[0] // no FDB→VLAN table: the common case is fdbId = VLAN ID
			}
			list = append(list, ent{macFromArcs(a[1:]), vlan, int(p)})
		}
	} else {
		status, addr := w.Column(dot1dTpFdbStatus), w.Column(dot1dTpFdbAddress)
		for k, v := range w.Column(dot1dTpFdbPort) {
			if skipStatus(status[k]) {
				continue
			}
			p, _ := v.Number()
			mac := macBytes(addr[k].Bytes) // a FortiSwitch numbers the rows, where the MIB has the MAC
			if a := arcs(k); len(a) == 6 {
				mac = macFromArcs(a)
			}
			list = append(list, ent{mac, 0, int(p)})
		}
	}
	var out []model.FDBEntry
	var extra []model.Interface
	made := map[int]bool{}
	for _, e := range list {
		if e.port <= 0 || !model.UsableMAC(e.mac) {
			continue
		}
		var port string
		if r := rows[bridge[e.port]]; r != nil {
			port = r.Name
		} else {
			port = fmt.Sprintf("BridgePort%d", e.port)
			if !made[e.port] {
				made[e.port] = true
				extra = append(extra, model.Interface{Name: port, Kind: model.IfVirtual, OperUp: true,
					Label: "no ifIndex: a LAG?"})
			}
		}
		out = append(out, model.FDBEntry{Port: port, MAC: e.mac, VLAN: e.vlan})
	}
	return out, extra
}

// skipStatus: dot1d/dot1q FDB status invalid(2) or self(4).
func skipStatus(v Value) bool {
	n, ok := v.Number()
	return ok && (n == 2 || n == 4)
}

// neighbors reads the LLDP remote table. The local port number is resolved
// through lldpLocPortTable (by name, then MAC), falling back to the same
// ifIndex; LLDP on a logical interface counts for the port under it (at).
// A locally assigned (subtype 7) port ID, often an ifIndex, is what the
// neighbour reports as this port, so the port takes it as an alias.
func neighbors(w Walk, rows map[int]*ifRow, at func(int) int) ([]model.Neighbor, []string) {
	byName := map[string]*ifRow{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	local := map[int]string{}
	for k, v := range w.Column(lldpLocPortID) {
		st, _ := w[lldpLocPortIDSubtype+"."+k].Number()
		desc := strings.TrimSpace(w.Text(lldpLocPortDesc + "." + k))
		r := byName[matchLocal(st, v, desc, rows)]
		if r == nil {
			continue
		}
		r = rows[at(r.index)]
		if id := strings.TrimSpace(v.Text()); st == 7 && id != "" && id != r.Name && !slices.Contains(r.Aliases, id) {
			r.Aliases = append(r.Aliases, id)
		}
		local[atoi(k)] = r.Name
	}
	mgmt := map[string][]string{}
	for k := range w.Column(lldpRemManAddrIfSubtype) {
		if a := arcs(k); len(a) > 3 {
			if ip, _ := remManAddr(a); ip.Is4() {
				key := joinArcs(a[:3])
				mgmt[key] = append(mgmt[key], ip.String())
			}
		}
	}
	var out []model.Neighbor
	var warn []string
	keys := sortedKeys(w.Column(lldpRemChassisID))
	for _, k := range keys {
		a := arcs(k)
		if len(a) != 3 {
			continue
		}
		port := local[a[1]]
		if port == "" {
			if r := rows[at(a[1])]; r != nil {
				port = r.Name
			}
		}
		if port == "" {
			warn = append(warn, fmt.Sprintf("LLDP neighbour on local port %d: port not found in IF-MIB", a[1]))
			continue
		}
		n := model.Neighbor{
			LocalPort: port,
			Protocol:  "lldp",
			ChassisID: chassisID(w[lldpRemChassisIDSubtype+"."+k], w[lldpRemChassisID+"."+k]),
			PortID:    portID(w[lldpRemPortIDSubtype+"."+k], w[lldpRemPortID+"."+k]),
			PortDesc:  strings.TrimSpace(w.Text(lldpRemPortDesc + "." + k)),
			SysName:   strings.TrimSpace(w.Text(lldpRemSysName + "." + k)),
			MgmtIPs:   mgmt[k],
		}
		out = append(out, n)
	}
	return out, warn
}

// remManAddr is the address in an lldpRemManAddrTable index, and the arc it starts
// at: timeMark.localPort.remIndex.addrSubtype.length.address. FortiSwitches leave the
// length out.
func remManAddr(a []int) (netip.Addr, int) {
	if len(a) < 4 {
		return netip.Addr{}, 0
	}
	size := map[int]int{1: 4, 2: 16}[a[3]] // ipV4, ipV6
	at := len(a) - size
	if size == 0 || at != 4 && (at != 5 || a[4] != size) {
		return netip.Addr{}, 0
	}
	b := make([]byte, size)
	for i, x := range a[at:] {
		if x > 255 {
			return netip.Addr{}, 0
		}
		b[i] = byte(x) //nolint:gosec // checked ≤ 255 above
	}
	ip, _ := netip.AddrFromSlice(b)
	return ip, at
}

// matchLocal finds the interface an lldpLocPortId names.
func matchLocal(subtype int64, id Value, desc string, rows map[int]*ifRow) string {
	if subtype == 3 { // macAddress
		m := macBytes(id.Bytes)
		for _, r := range sortedRows(rows) {
			if m != "" && r.MAC == m && r.Kind.IsPhysical() {
				return r.Name
			}
		}
		return ""
	}
	s := strings.TrimSpace(id.Text())
	for _, r := range sortedRows(rows) {
		if s != "" && (r.Name == s || slices.Contains(r.Aliases, s)) {
			return r.Name
		}
	}
	if subtype == 7 { // local: often the ifIndex as a number
		if n, err := strconv.Atoi(s); err == nil && rows[n] != nil {
			return rows[n].Name
		}
	}
	for _, r := range sortedRows(rows) {
		if desc != "" && (r.Name == desc || slices.Contains(r.Aliases, desc)) {
			return r.Name
		}
	}
	return ""
}

// chassisID renders an LLDP chassis ID: a MAC (subtype 4; six bytes, or spelled
// out, as FortiSwitches do) or an IPv4 network address (5) normalised, anything
// else as text (or hex).
func chassisID(sub, v Value) string {
	n, _ := sub.Number()
	switch n {
	case 4:
		return cmp.Or(macBytes(v.Bytes), model.MustMAC(v.Text()))
	case 5:
		if len(v.Bytes) == 5 && v.Bytes[0] == 1 {
			return netip.AddrFrom4([4]byte(v.Bytes[1:])).String()
		}
	}
	return textOrHex(v)
}

// portID renders an LLDP port ID: a MAC (subtype 3) normalised, else text.
func portID(sub, v Value) string {
	if n, _ := sub.Number(); n == 3 {
		if m := macBytes(v.Bytes); m != "" {
			return m
		}
	}
	return textOrHex(v)
}

func textOrHex(v Value) string {
	if printable(v.Bytes) {
		return strings.TrimSpace(v.Text())
	}
	return fmt.Sprintf("%x", v.Bytes)
}

// addresses reads ipAddrTable (IPv4 only; loopback skipped).
func addresses(w Walk, rows map[int]*ifRow) []model.Address {
	var out []model.Address
	for _, k := range sortedKeys(w.Column(ipAdEntIfIndex)) {
		ip, err := netip.ParseAddr(k)
		if err != nil || !ip.Is4() || ip.IsLoopback() || ip.IsUnspecified() {
			continue
		}
		a := model.Address{IP: ip.String()}
		if n, ok := w[ipAdEntIfIndex+"."+k].Number(); ok {
			if r := rows[int(n)]; r != nil {
				a.Interface = r.Name
			}
		}
		if m := w[ipAdEntNetMask+"."+k]; m.Type == 'a' {
			if mask, err := netip.ParseAddr(m.Str); err == nil && mask.Is4() {
				b := mask.As4()
				a.PrefixLen = ones(b[:])
			}
		}
		out = append(out, a)
	}
	return out
}

// arp reads the ARP table (IPv4): the hosts on the networks this device routes
// for. Left out are the hosts on the interface of its default route (a
// router's provider; for a device that doesn't route, that is all of them),
// its own container networks, and entries someone typed in, which don't say
// that the host is there.
func arp(w Walk, rows map[int]*ifRow) []collector.Seen {
	wan, hasWAN := w[ipRouteDefaultIf].Number()
	macs := w.Column(ipNetToMediaPhysAddress)
	var out []collector.Seen
	for _, k := range sortedKeys(macs) {
		i, addr, _ := strings.Cut(k, ".")
		n := atoi(i)
		ip, err := netip.ParseAddr(addr)
		mac := macBytes(macs[k].Bytes)
		if err != nil || !model.UsableMAC(mac) || hasWAN && int64(n) == wan {
			continue
		}
		if t, ok := w[ipNetToMediaType+"."+k].Number(); ok && (t == 2 || t == 4) { // invalid, static
			continue
		}
		var name string
		if r := rows[n]; r != nil {
			name = r.Name
		}
		if model.CountableIP(ip, name) {
			out = append(out, collector.Seen{MAC: mac, IP: addr})
		}
	}
	return out
}

func ones(b []byte) int {
	n := 0
	for _, x := range b {
		for x != 0 {
			n += int(x & 1)
			x >>= 1
		}
	}
	return n
}

func sortedKeys(m map[string]Value) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return oidLess("."+out[i], "."+out[j]) })
	return out
}

func sortedRows(rows map[int]*ifRow) []*ifRow {
	out := make([]*ifRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].index < out[j].index })
	return out
}

func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

func containsInt(xs []int, n int) bool {
	for _, x := range xs {
		if x == n {
			return true
		}
	}
	return false
}
