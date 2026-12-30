package snmp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gosnmp/gosnmp"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Cisco (decision 0174). IOS, IOS XE and NX-OS switches keep what the standard MIBs give elsewhere in Cisco's own:
// neighbours in CDP (LLDP is off until someone turns it on), port VLANs in the VTP and VLAN membership MIBs, and one MAC
// table per VLAN, each read under a community or context of its own. The small business switches (SG, CBS, C1200/C1300)
// serve the standard MIBs and only need their ghost ports removed. Access points: ciscowifi.go.
const (
	ciscoEnterprise = ".1.3.6.1.4.1.9"

	// CISCO-CDP-MIB cdpCacheTable (index = local ifIndex . neighbour number).
	cdpCacheAddressType = ".1.3.6.1.4.1.9.9.23.1.2.1.1.3" // 1 = IPv4
	cdpCacheAddress     = ".1.3.6.1.4.1.9.9.23.1.2.1.1.4"
	cdpCacheVersion     = ".1.3.6.1.4.1.9.9.23.1.2.1.1.5"
	cdpCacheDeviceID    = ".1.3.6.1.4.1.9.9.23.1.2.1.1.6"
	cdpCacheDevicePort  = ".1.3.6.1.4.1.9.9.23.1.2.1.1.7"
	cdpCachePlatform    = ".1.3.6.1.4.1.9.9.23.1.2.1.1.8"
	cdpCacheCaps        = ".1.3.6.1.4.1.9.9.23.1.2.1.1.9"

	// CISCO-VTP-MIB: the VLANs (index = domain . VLAN) and the trunks (index = ifIndex).
	vtpVlanState      = ".1.3.6.1.4.1.9.9.46.1.3.1.1.2" // 1 = operational
	vlanTrunkEnabled  = ".1.3.6.1.4.1.9.9.46.1.6.1.1.4" // bitmap, bit 0 = VLAN 0
	vlanTrunkNative   = ".1.3.6.1.4.1.9.9.46.1.6.1.1.5"
	vlanTrunkStatus   = ".1.3.6.1.4.1.9.9.46.1.6.1.1.14" // 1 = trunking now
	vlanTrunkEnabled2 = ".1.3.6.1.4.1.9.9.46.1.6.1.1.17" // VLAN 1024 and up
	vlanTrunkEnabled3 = ".1.3.6.1.4.1.9.9.46.1.6.1.1.18"
	vlanTrunkEnabled4 = ".1.3.6.1.4.1.9.9.46.1.6.1.1.19"

	// CISCO-VLAN-MEMBERSHIP-MIB (index = ifIndex).
	vmVlan        = ".1.3.6.1.4.1.9.9.68.1.2.2.1.2"
	vmVoiceVlanID = ".1.3.6.1.4.1.9.9.68.1.5.1.1.1"

	// CISCO-PAGP-MIB: a member's port channel, also for channels without PAgP.
	pagpGroupIfIndex = ".1.3.6.1.4.1.9.9.98.1.1.1.1.8"

	// CISCO-POWER-ETHERNET-EXT-MIB (index = group . port): milliwatts, and the port as an entPhysicalIndex.
	cpePortPower  = ".1.3.6.1.4.1.9.9.402.1.2.1.9"
	cpePortEntity = ".1.3.6.1.4.1.9.9.402.1.2.1.11"

	// ENTITY-MIB: what something is called, and which ifIndex it is (index = entPhysicalIndex . logical).
	entPhysicalDescr = ".1.3.6.1.2.1.47.1.1.1.1.2"
	entAliasMapping  = ".1.3.6.1.2.1.47.1.3.2.1.2"
	ifIndexColumn    = ".1.3.6.1.2.1.2.2.1.1"
)

var ciscoRoots = []string{
	cdpCacheAddressType, cdpCacheAddress, cdpCacheVersion, cdpCacheDeviceID, cdpCacheDevicePort, cdpCachePlatform, cdpCacheCaps,
	vtpVlanState, vlanTrunkEnabled, vlanTrunkNative, vlanTrunkStatus, vlanTrunkEnabled2, vlanTrunkEnabled3, vlanTrunkEnabled4,
	vmVlan, vmVoiceVlanID, pagpGroupIfIndex, cpePortPower, cpePortEntity, entPhysicalDescr, entAliasMapping,
}

// vlanRoots are read once per VLAN from a switch that keeps one MAC table for each.
var vlanRoots = []string{dot1dBasePortIfIndex, dot1dTpFdbPort, dot1dTpFdbStatus}

func isCisco(oid string) bool {
	return under(oid, ciscoEnterprise) || under(oid, airespaceEnterprise)
}

func under(oid, root string) bool { return oid == root || strings.HasPrefix(oid, root+".") }

// --- reading ---

// vlanFile is the raw file with one VLAN's MAC table, in the walk.txt format.
func vlanFile(vid int) string { return fmt.Sprintf("vlan-%d.txt", vid) }

// vlanOfFile is the VLAN a raw file is about, 0 when it is another file.
func vlanOfFile(name string) int {
	s, ok := strings.CutPrefix(name, "vlan-")
	if s, ok2 := strings.CutSuffix(s, ".txt"); ok && ok2 {
		if n := atoi(s); n > 0 && n < 4095 {
			return n
		}
	}
	return 0
}

// IsWalk reports whether a raw file is in the walk.txt format.
func IsWalk(name string) bool { return name == WalkFile || vlanOfFile(name) > 0 }

// ciscoVLANs are the VLANs in use, sorted, without 1002–1005 (reserved for FDDI and token ring).
func ciscoVLANs(w Walk) []int {
	var out []int
	for k, v := range w.Column(vtpVlanState) {
		a := arcs(k)
		n, _ := v.Number()
		if len(a) != 2 || n != 1 || a[1] < 1 || a[1] > 4094 || a[1] >= 1002 && a[1] <= 1005 || slices.Contains(out, a[1]) {
			continue
		}
		out = append(out, a[1])
	}
	sort.Ints(out)
	return out
}

// perVLAN: the switch keeps a MAC table per VLAN, and what it gives without naming one is VLAN 1's.
func perVLAN(w Walk) bool {
	return isCisco(w[sysObjectID].Str) && len(w.Column(dot1qTpFdbPort)) == 0 && len(ciscoVLANs(w)) > 0
}

const (
	// vlanReserve is the time kept back for the rest of a read: a switch with very many VLANs gives up some of them, not all.
	vlanReserve = 5 * time.Second
	// vlanTimeout: a VLAN the switch doesn't answer for is given up sooner than the switch itself…
	vlanTimeout = 2 * time.Second
	// …and not asked again for a while, so the ones behind it get their turn at the next read.
	vlanQuiet = 15 * time.Minute
)

// quietVLANs remembers which VLANs a switch didn't answer for, from one read to the next.
type quietVLANs struct {
	mu    sync.Mutex
	until map[int]time.Time
}

func (q *quietVLANs) is(vid int) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return time.Now().Before(q.until[vid])
}

func (q *quietVLANs) set(vids ...int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.until == nil {
		q.until = map[int]time.Time{}
	}
	for _, v := range vids {
		q.until[v] = time.Now().Add(vlanQuiet)
	}
}

// fetchVLANs reads the MAC table of every VLAN but 1 (the plain read has that one): as community "<community>@<VLAN>" in v1
// and v2c, as context "vlan-<VLAN>" in v3. A VLAN that can't be read is a problem to report, never the end of the read.
func fetchVLANs(ctx context.Context, g *gosnmp.GoSNMP, w Walk, raw collector.Raw, quiet *quietVLANs, walkInto func(Walk, string) error) []string {
	v3 := g.Version == gosnmp.Version3
	if !perVLAN(w) || len(w.Column(vmVlan)) == 0 || len(w.Column(bsnAPName)) > 0 || !v3 && strings.Contains(g.Community, "@") {
		return nil
	}
	community, timeout := g.Community, g.Timeout
	defer func() { g.Community, g.ContextName, g.Timeout = community, "", timeout }()
	g.Timeout = vlanTimeout
	var failed []int
	var last error
	answered, timeouts := 0, 0
	for _, vid := range ciscoVLANs(w) {
		if vid == 1 {
			continue
		}
		end, limited := ctx.Deadline()
		if ctx.Err() != nil || limited && time.Until(end) < vlanReserve {
			failed = append(failed, vid)
			last = errors.New("out of time")
			continue
		}
		if quiet.is(vid) || timeouts > 1 && answered == 0 || timeouts > 3 { // it doesn't answer for VLANs: don't wait for each
			failed = append(failed, vid)
			last = cmp.Or(last, errors.New("no answer"))
			continue
		}
		if v3 {
			g.ContextName = fmt.Sprintf("vlan-%d", vid)
		} else {
			g.Community = fmt.Sprintf("%s@%d", community, vid)
		}
		one := Walk{}
		var err error
		for _, root := range vlanRoots {
			if err = walkInto(one, root); err != nil {
				break
			}
		}
		if err != nil {
			last = err
			failed = append(failed, vid)
			if isTimeout(err) {
				last = errors.New("no answer")
				quiet.set(vid)
				timeouts++
			}
			continue
		}
		if len(one) > 0 {
			answered++
			raw[vlanFile(vid)] = one.Encode()
		}
	}
	if answered == 0 && timeouts > 0 {
		quiet.set(failed...)
	}
	switch {
	case answered == 0 && len(ciscoVLANs(w)) > 1:
		hint := "with SNMP v2c the switch has to accept the community with the VLAN behind it (community@20), which it does unless an access list or view forbids it"
		if v3 {
			hint = "with SNMP v3 the switch needs: snmp-server group <group> v3 priv context vlan- match prefix"
		}
		s := "the MAC tables of its VLANs: the switch gave none, so devices outside VLAN 1 have no cable; " + hint
		if last != nil {
			s += fmt.Sprintf(" (%v)", last)
		}
		return []string{s}
	case len(failed) > 0:
		names := make([]string, len(failed))
		for i, v := range failed {
			names[i] = strconv.Itoa(v)
		}
		return []string{fmt.Sprintf("the MAC table of VLAN %s: %v", strings.Join(names, ", "), last)}
	}
	return nil
}

// --- the device ---

var (
	ciscoVersion = regexp.MustCompile(`(?i)\bversion:? ([0-9][^\s,]*)`)
	ciscoCode    = regexp.MustCompile(`IOS Software \[[^\]]+\]|IOS[- ]?XE|LINUX_IOSD`) // "Cisco IOS Software [Gibraltar], …" is IOS XE
	// ciscoSmall: the small business switches and access points begin their description with the model.
	ciscoSmall = regexp.MustCompile(`^(?:SG|SF|SX|SLM|SRW|ESW|CBS|WAP|RV|C1[23]00)[0-9A-Z-]*[0-9][0-9A-Z-]*$`)
	// ciscoAP: Aironet and Catalyst access points, and Meraki's.
	ciscoAP = regexp.MustCompile(`(?i)\bAIR-\w*AP|\bC91\d\d|\bCW9\d\d\d|\bCBW\d|\bWAP\d|\bMR\d\d|\bIW\d{4}`)
)

// ciscoOS reads the system and its version from a description (sysDescr, or CDP's version text).
func ciscoOS(descr string) (name, version string) {
	switch {
	case strings.Contains(descr, "NX-OS"):
		name = "NX-OS"
	case strings.Contains(descr, "IOS XR"):
		name = "IOS XR"
	case ciscoCode.MatchString(descr):
		name = "IOS XE"
	case strings.Contains(descr, "IOS Software"), strings.Contains(descr, "IOS (tm)"), strings.Contains(descr, "Internetwork Operating System"):
		name = "IOS"
	default:
		return "", ""
	}
	if m := ciscoVersion.FindStringSubmatch(descr); m != nil {
		version = m[1]
	}
	return name, version
}

// ciscoMaker is whose name is on the front: a Stratix switch runs Cisco's software and says it is Cisco's, but it is sold
// and documented as Rockwell Automation's, under numbers that begin with 1783 (decision 0195).
func ciscoMaker(code string) string {
	if strings.HasPrefix(code, "1783-") {
		return "Rockwell Automation"
	}
	return "Cisco"
}

func ciscoDevice(w Walk, d *model.Device, descr string) {
	defer func() { d.Vendor = ciscoMaker(d.Model) }() // ENTITY-MIB says "Cisco Systems, Inc." and the like
	if name, version := ciscoOS(descr); name != "" {
		d.OS, d.OSVersion = name, cmp.Or(version, d.OSVersion)
	}
	if d.Model == "" {
		if best := topChassis(w); best != "" { // the description is the model on some switches, a sentence on others
			if s := strings.TrimSpace(w.Text(entPhysicalDescr + "." + best)); !strings.ContainsAny(s, " \t") && strings.ContainsAny(s, "0123456789") {
				d.Model = s
			}
		}
	}
	if first, _, _ := strings.Cut(strings.TrimSpace(descr), " "); d.Model == "" && ciscoSmall.MatchString(first) {
		d.Model = first
	}
	if d.Model == "" && d.OS == "" {
		d.OS = firstLine(descr)
	}
	// A controller or router that runs as a virtual machine.
	for _, p := range []string{"C9800-CL", "C8000V", "CSR1000V", "CTVM"} {
		d.MayBeGuest = d.MayBeGuest || strings.HasPrefix(strings.ToUpper(d.Model), p)
	}
}

// --- ports ---

var (
	ciscoPort    = regexp.MustCompile(`^([A-Za-z]+)(\d+)/(\d+)/(\d+)$`) // Gi1/0/24: member, module, port
	ciscoTwoPart = regexp.MustCompile(`^([A-Za-z]+)(\d+)/(\d+)$`)       // Gi1/3 on an industrial switch: module, port
	ciscoChannel = regexp.MustCompile(`(?i)^(?:Po|Port-channel)\d+$`)
	ciscoMgmt    = regexp.MustCompile(`^(?:(?:Fa|Gi|Te)0|mgmt\d+)$`)
)

// ciscoRows makes IF-MIB's rows the ports the switch really has: a small business switch lists every port of every switch
// that could be stacked with it, and IOS XE every module that fits. It also puts the management port behind the numbered
// ones, as on the front, and says which rows are port channels. An industrial switch says "not present" of a cage with
// nothing in it: that port stays, as other ports of its module are there (decision 0195).
func ciscoRows(w Walk, rows []*ifRow) []*ifRow {
	known := map[int]bool{} // the ports ENTITY-MIB has
	for _, v := range w.Column(entAliasMapping) {
		if s, ok := strings.CutPrefix(v.Str, ifIndexColumn+"."); ok {
			known[atoi(s)] = true
		}
	}
	gone := func(r *ifRow) bool {
		n, _ := w[fmt.Sprintf("%s.%d", ifOperStatus, r.index)].Number()
		return n == 6 // notPresent
	}
	module := func(r *ifRow) string { // of Gi1/3: "1"
		if m := ciscoTwoPart.FindStringSubmatch(r.Name); m != nil && m[1] != "Ap" && r.Kind.IsPhysical() {
			return m[2]
		}
		return ""
	}
	here := map[string]bool{} // the modules of an industrial switch that are there
	for _, r := range rows {
		if m := module(r); m != "" && !gone(r) {
			here[m] = true
		}
	}
	threePart, second := false, false
	whole := map[string]bool{} // members whose own ports are all in ENTITY-MIB (cages are only while something is in them)
	for _, r := range rows {
		second = second || r.Name == "Fa1"
		m := ciscoPort.FindStringSubmatch(r.Name)
		if m == nil || !r.Kind.IsPhysical() || m[1] == "Ap" {
			continue
		}
		threePart = true
		if m[3] == "0" {
			if all, seen := whole[m[2]]; all || !seen {
				whole[m[2]] = known[r.index]
			}
		}
	}
	out := rows[:0]
	for _, r := range rows {
		if gone(r) && !here[module(r)] {
			continue
		}
		if m := ciscoPort.FindStringSubmatch(r.Name); m != nil && m[3] != "0" && whole[m[2]] && !known[r.index] && !r.OperUp {
			continue // a module that isn't there
		}
		switch {
		case ciscoChannel.MatchString(r.Name):
			r.Kind = model.IfBond
		case strings.HasPrefix(r.Name, "Ap") && (ciscoPort.MatchString(r.Name) || ciscoTwoPart.MatchString(r.Name)), strings.HasPrefix(r.Name, "Bl"),
			slices.Contains(append(r.Aliases, r.Name), "Virtual Interface"): // to the apps on the switch, its Bluetooth, a controller's own
			r.Kind = model.IfVirtual
		}
		out = append(out, r)
	}
	mgmt := func(r *ifRow) bool {
		if r.Name == "Fa0" && second { // a small router's first port
			return false
		}
		return ciscoMgmt.MatchString(r.Name) || threePart && strings.HasSuffix(r.Name, "0/0") && !ciscoPort.MatchString(r.Name) // Gi0/0 beside Gi1/0/1
	}
	pos := 0
	for _, last := range []bool{false, true} {
		for _, r := range out {
			if !r.Kind.IsPhysical() {
				r.PortIndex = 0
			} else if mgmt(r) == last {
				pos++
				r.PortIndex = pos
			}
		}
	}
	return out
}

// ciscoLinks adds what Cisco says about its ports elsewhere: the members of a port channel, the VLANs, and the power each
// port gives.
func ciscoLinks(w Walk, rows map[int]*ifRow) {
	member := func(port, channel int) {
		p, c := rows[port], rows[channel]
		if p == nil || c == nil || p == c || p.BondParent != "" || !p.Kind.IsPhysical() || c.Kind != model.IfBond {
			return
		}
		p.BondParent = c.Name
	}
	for k, v := range w.Column(pagpGroupIfIndex) {
		if n, ok := v.Number(); ok {
			member(atoi(k), int(n))
		}
	}
	for k, v := range w.Column(ifStackStatus) {
		if n, _ := v.Number(); n == 1 {
			if a := arcs(k); len(a) == 2 {
				member(a[1], a[0])
			}
		}
	}

	exists := ciscoVLANs(w)
	voice := w.Column(vmVoiceVlanID)
	for k, v := range w.Column(vmVlan) {
		r := rows[atoi(k)]
		n, _ := v.Number()
		if r == nil || n < 1 || n > 4094 {
			continue
		}
		r.NativeVLAN = int(n)
		if t, _ := voice[k].Number(); t > 0 && t < 4095 && t != n {
			r.TaggedVLANs = []int{int(t)}
		}
	}
	for k, v := range w.Column(vlanTrunkStatus) {
		r := rows[atoi(k)]
		if n, _ := v.Number(); r == nil || n != 1 {
			continue
		}
		native, _ := w[vlanTrunkNative+"."+k].Number()
		r.NativeVLAN, r.TaggedVLANs = 0, nil
		if native > 0 && native < 4095 {
			r.NativeVLAN = int(native)
		}
		// The bitmaps say which VLANs the trunk may carry ("all" by default): those that exist are the ones it does.
		maps := [4][]byte{}
		for i, col := range []string{vlanTrunkEnabled, vlanTrunkEnabled2, vlanTrunkEnabled3, vlanTrunkEnabled4} {
			maps[i] = w[col+"."+k].Bytes
		}
		for _, vid := range exists {
			b, bit := maps[vid/1024], vid%1024
			if vid != r.NativeVLAN && bit/8 < len(b) && b[bit/8]&(0x80>>(bit%8)) != 0 {
				r.TaggedVLANs = append(r.TaggedVLANs, vid)
			}
		}
	}

	port := map[int]int{} // entPhysicalIndex → ifIndex
	for k, v := range w.Column(entAliasMapping) {
		if s, ok := strings.CutPrefix(v.Str, ifIndexColumn+"."); ok {
			if a := arcs(k); len(a) == 2 {
				port[a[0]] = atoi(s)
			}
		}
	}
	for k, v := range w.Column(cpePortPower) {
		e, _ := w[cpePortEntity+"."+k].Number()
		if mw, ok := v.Number(); ok && mw > 0 {
			if r := rows[port[int(e)]]; r != nil {
				r.PoEWatts = float64(mw) / 1000
			}
		}
	}
}

// vlanTables reads the MAC table of each VLAN file. bridge maps bridge ports to ifIndex and takes the VLANs' own ports in:
// a switch only lists the ones that carry the VLAN asked for.
func vlanTables(raw collector.Raw, bridge map[int]int, rows map[int]*ifRow, at func(int) int) ([]model.FDBEntry, error) {
	var out []model.FDBEntry
	for _, f := range raw.Files() {
		vid := vlanOfFile(f)
		if vid == 0 {
			continue
		}
		w, err := ParseWalk(raw[f])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		for bp, n := range bridgePorts(w) {
			bridge[bp] = at(n)
		}
		list, _ := macTable(w, bridge, rows)
		for _, e := range list {
			if !strings.HasPrefix(e.Port, "BridgePort") {
				e.VLAN = vid
				out = append(out, e)
			}
		}
	}
	return out, nil
}

// --- CDP ---

// Capabilities a CDP neighbour announces.
const (
	cdpRouter = 0x01
	cdpSwitch = 0x08
	cdpPhone  = 0x80
)

var (
	cdpSerial = regexp.MustCompile(`\([0-9A-Za-z-]+\)$`)                                       // NX-OS: "name(SERIAL)"
	cdpMAC    = regexp.MustCompile(`(?i)^(SEP|AP|)([0-9a-f]{4}\.?[0-9a-f]{4}\.?[0-9a-f]{4})$`) // a phone's or access point's own name; a small business switch says its MAC
	nexus     = regexp.MustCompile(`^N\dK-`)
)

// cdp reads the neighbours a Cisco device hears over CDP. An access point under a controller and a desk phone answer no
// SNMP themselves, and a second switch may not be a source of its own: those become observed devices, so their cable has
// two ends. Anything else (a hypervisor, a server) is only a neighbour, for the source that reads it. lldp is what the
// device heard that way: a neighbour that speaks both gives its MAC there, which CDP has no place for.
func cdp(snap *collector.Snapshot, w Walk, rows map[int]*ifRow, at func(int) int, self string, lldp []model.Neighbor) {
	seen := map[string]bool{}
	for _, d := range snap.Devices { // a switch that is a controller too has its access points already
		seen[d.Name], seen[d.MgmtIP] = true, true
	}
	delete(seen, "")
	for _, k := range sortedKeys(w.Column(cdpCacheDeviceID)) {
		a := arcs(k)
		if len(a) != 2 {
			continue
		}
		text := func(col string) string { return strings.TrimSpace(w.Text(col + "." + k)) }
		name := cdpSerial.ReplaceAllString(text(cdpCacheDeviceID), "")
		r := rows[at(a[0])]
		if r == nil || name == "" && text(cdpCacheDevicePort) == "" {
			continue
		}
		n := model.Neighbor{DeviceKey: self, LocalPort: r.Name, Protocol: "cdp", PortID: text(cdpCacheDevicePort), SysName: name, Source: Kind}
		if t, _ := w[cdpCacheAddressType+"."+k].Number(); t == 1 {
			if b := w[cdpCacheAddress+"."+k].Bytes; len(b) == 4 {
				if ip := netip.AddrFrom4([4]byte(b)); !ip.IsUnspecified() {
					n.MgmtIPs = []string{ip.String()}
				}
			}
		}
		mac := ""
		if m := cdpMAC.FindStringSubmatch(name); m != nil {
			if mac = model.MustMAC(strings.ReplaceAll(m[2], ".", "")); mac != "" && m[1] == "" {
				name, n.SysName = "", ""
			}
			n.ChassisID = mac
		}
		for _, l := range lldp {
			if mac == "" && name != "" && l.LocalPort == r.Name && strings.EqualFold(l.SysName, name) {
				mac = model.MustMAC(l.ChassisID)
			}
		}
		snap.Neighbors = append(snap.Neighbors, n)

		platform := text(cdpCachePlatform)
		kind := cdpKind(platform, w[cdpCacheCaps+"."+k].Bytes)
		if id := cmp.Or(name, mac); kind == "" || id == "" || mac == "" && n.MgmtIPs == nil || seen[id] || n.MgmtIPs != nil && seen[n.MgmtIPs[0]] {
			continue
		}
		seen[cmp.Or(name, mac)] = true
		platform, _, _ = strings.Cut(platform, " (PID:") // the small business switches add their order number
		platform = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(platform, "cisco "), "Cisco "))
		d := model.Device{Key: "cdp:" + cmp.Or(name, mac), Kind: kind, Name: name, Vendor: ciscoMaker(platform), Status: model.StatusUp, Observed: true, Source: Kind,
			Model: platform}
		d.OS, d.OSVersion = ciscoOS(text(cdpCacheVersion))
		if mac != "" {
			d.MACs = []string{mac}
		}
		if n.MgmtIPs != nil {
			d.MgmtIP = n.MgmtIPs[0]
		}
		snap.Devices = append(snap.Devices, d)
		// The port is named as the device itself would. A switch or router that is a source too has more of them than this
		// one: its cable shows at the device.
		if (kind == model.KindAP || kind == model.KindClient) && n.PortID != "" {
			i := model.Interface{DeviceKey: d.Key, Name: shortPort(n.PortID), Kind: model.IfEthernet, OperUp: true, Source: Kind}
			if i.Name != n.PortID {
				i.Aliases = []string{n.PortID}
			}
			snap.Interfaces = append(snap.Interfaces, i)
		}
	}
}

func cdpKind(platform string, caps []byte) model.DeviceKind {
	has := func(bit byte) bool { // AireOS has the bytes the other way round
		return len(caps) == 4 && (caps[3]&bit != 0 || caps[3] == 0 && caps[2] == 0 && caps[0]&bit != 0)
	}
	p := strings.ToLower(platform)
	switch {
	case !strings.Contains(p, "cisco") && !strings.Contains(p, "meraki") && !nexus.MatchString(platform):
		return ""
	case ciscoAP.MatchString(platform):
		return model.KindAP
	case strings.Contains(p, "phone"), has(cdpPhone):
		return model.KindClient
	case has(cdpSwitch):
		return model.KindSwitch
	case has(cdpRouter):
		return model.KindRouter
	}
	return ""
}

// shortPort is IOS's short name for a port, as IF-MIB gives it.
func shortPort(s string) string {
	for _, x := range [][2]string{{"TwentyFiveGigE", "Twe"}, {"TenGigabitEthernet", "Te"}, {"FiveGigabitEthernet", "Fi"},
		{"TwoGigabitEthernet", "Tw"}, {"GigabitEthernet", "Gi"}, {"FastEthernet", "Fa"}} {
		if rest, ok := strings.CutPrefix(s, x[0]); ok && rest != "" {
			return x[1] + rest
		}
	}
	return s
}
