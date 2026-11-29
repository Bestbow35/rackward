// Package gate grades a correlated result against an answer key
// (lab/expected-topology.yaml, or the scrubbed copy in testdata/gate/).
//
// This is test tooling for the M1 gate. The app never imports it and never
// reads an answer key at runtime: discovery must work without one.
package gate

import (
	"fmt"
	"net/netip"
	"os"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// Key is the answer key.
type Key struct {
	Devices []KeyDevice `yaml:"devices"`
	Links   []KeyLink   `yaml:"links"`
	Guests  []KeyGuest  `yaml:"guests"`
	Gate    struct {
		DuplicateDevices int `yaml:"duplicate_devices"`
		MissingLinks     int `yaml:"missing_links"`
		WrongLinks       int `yaml:"wrong_links"`
	} `yaml:"gate"`
}

// KeyDevice is one expected device.
type KeyDevice struct {
	Name     string   `yaml:"name"`
	Kind     string   `yaml:"kind,omitempty"`
	Vendor   string   `yaml:"vendor,omitempty"`
	Model    string   `yaml:"model,omitempty"`
	MgmtIP   string   `yaml:"mgmt_ip,omitempty"`
	Hostname string   `yaml:"hostname,omitempty"`
	Aliases  []string `yaml:"aliases,omitempty"` // other names sources use for it (e.g. a controller's client alias)
	Sources  []string `yaml:"sources"`           // collector kinds that report it directly
	OS       string   `yaml:"os,omitempty"`      // routeros | swos (dual-boot MikroTik)
	LLDPD    *bool    `yaml:"lldpd,omitempty"`
}

// KeyEnd is one end of an expected cable.
type KeyEnd struct {
	Device   string `yaml:"device"`
	Port     string `yaml:"port"`
	PortSwOS string `yaml:"port_swos,omitempty"` // the port's name when the switch runs SwitchOS
	// PortSNMP is the port's name when a SwitchOS switch is read over SNMP
	// alone (M8, decision 0017); default PortSwOS.
	PortSNMP string `yaml:"port_snmp,omitempty"`
}

// KeyLink is one expected cable.
type KeyLink struct {
	A                KeyEnd `yaml:"a"`
	B                KeyEnd `yaml:"b"`
	ExpectSource     string `yaml:"expect_source"`
	ExpectSourceSwOS string `yaml:"expect_source_swos,omitempty"`
	ExpectSourceSNMP string `yaml:"expect_source_snmp,omitempty"` // SwitchOS switch over SNMP alone; default ExpectSourceSwOS
	Bond             *struct {
		A string `yaml:"a"`
		B string `yaml:"b"`
	} `yaml:"bond,omitempty"`
	Verified   bool   `yaml:"verified"`
	VerifiedBy string `yaml:"verified_by,omitempty"`
}

// KeyGuest is one expected guest.
type KeyGuest struct {
	Name string `yaml:"name"`
	Host string `yaml:"host"`
	Kind string `yaml:"kind"`
	ID   int    `yaml:"id"`
}

// Load reads an answer key.
func Load(path string) (*Key, error) {
	b, err := os.ReadFile(path) //nolint:gosec // test tooling: the answer key path
	if err != nil {
		return nil, err
	}
	var k Key
	if err := yaml.Unmarshal(b, &k); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &k, nil
}

// Report is the grading outcome.
type Report struct {
	Lines      []string // human-readable, one per check
	Failures   []string
	Duplicates int
	Missing    int
	Wrong      int
	Unverified int
}

// Passed applies the key's gate thresholds.
func (r *Report) Passed(k *Key) bool {
	return len(r.Failures) == 0 && r.Duplicates <= k.Gate.DuplicateDevices &&
		r.Missing <= k.Gate.MissingLinks && r.Wrong <= k.Gate.WrongLinks
}

func (r *Report) ok(format string, a ...any) {
	r.Lines = append(r.Lines, "  ok   "+fmt.Sprintf(format, a...))
}
func (r *Report) note(format string, a ...any) {
	r.Lines = append(r.Lines, "  --   "+fmt.Sprintf(format, a...))
}
func (r *Report) fail(format string, a ...any) {
	m := fmt.Sprintf(format, a...)
	r.Lines = append(r.Lines, "  FAIL "+m)
	r.Failures = append(r.Failures, m)
}

type grader struct {
	key   *Key
	res   *correlate.Result
	rep   *Report
	ran   map[string]bool       // collector kinds that produced a snapshot
	devOf map[string]string     // key device name → discovered id
	keyOf map[string]string     // discovered id → key device name
	kd    map[string]*KeyDevice // key device name → entry
	addrs map[string][]string   // discovered id → IPs
	kinds map[string][]string   // discovered id → collector kinds that saw it
	byID  map[string]*model.Device
}

// Compare grades res against k.
func Compare(k *Key, res *correlate.Result) *Report {
	g := &grader{key: k, res: res, rep: &Report{}, ran: map[string]bool{}, devOf: map[string]string{},
		keyOf: map[string]string{}, kd: map[string]*KeyDevice{}, addrs: map[string][]string{},
		kinds: map[string][]string{}, byID: map[string]*model.Device{}}
	for _, kind := range res.Collectors {
		g.ran[kind] = true
	}
	for _, a := range res.Addresses {
		g.addrs[a.DeviceID] = append(g.addrs[a.DeviceID], a.IP)
	}
	for i := range res.Devices {
		d := &res.Devices[i]
		g.byID[d.ID] = d
		for _, s := range d.Sources {
			g.kinds[d.ID] = append(g.kinds[d.ID], res.Collectors[s])
		}
	}
	g.devices()
	g.links()
	g.guests()
	return g.rep
}

func (g *grader) direct(name string) bool {
	kd := g.kd[name]
	if kd == nil {
		return false
	}
	for _, s := range kd.Sources {
		if g.ran[s] {
			return true
		}
	}
	return false
}

func (g *grader) swos(name string) bool {
	kd := g.kd[name]
	return kd != nil && kd.OS == "swos"
}

// viaSNMP: a SwitchOS switch graded from SNMP alone (the swos collector
// didn't run, the snmp one did).
func (g *grader) viaSNMP(name string) bool {
	return g.swos(name) && !g.ran["swos"] && g.ran["snmp"]
}

func eqFold(a, b string) bool {
	return a != "" && strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func (g *grader) devices() {
	r := g.rep
	r.Lines = append(r.Lines, "Devices:")
	for i := range g.key.Devices {
		kd := &g.key.Devices[i]
		g.kd[kd.Name] = kd
		names := append([]string{kd.Name, kd.Hostname}, kd.Aliases...)
		ip := ""
		if a, err := netip.ParseAddr(kd.MgmtIP); err == nil {
			ip = a.String()
		}
		var hits []string
		for j := range g.res.Devices {
			d := &g.res.Devices[j]
			if d.IsGuest() {
				continue
			}
			hit := false
			for _, n := range names {
				hit = hit || eqFold(n, d.Name) || eqFold(n, d.Hostname)
			}
			if ip != "" && (d.MgmtIP == ip || contains(g.addrs[d.ID], ip)) {
				hit = true
			}
			if hit {
				hits = append(hits, d.ID)
			}
		}
		switch len(hits) {
		case 0:
			r.fail("device %q not found (by name, hostname, aliases or mgmt_ip)", kd.Name)
			continue
		case 1:
		default:
			r.Duplicates++
			r.fail("device %q matches %d discovered devices: %s", kd.Name, len(hits), strings.Join(hits, ", "))
			continue
		}
		id := hits[0]
		g.devOf[kd.Name], g.keyOf[id] = id, kd.Name
		seenBy := g.kinds[id]
		var want []string
		for _, s := range kd.Sources {
			if g.ran[s] {
				want = append(want, s)
			}
		}
		missingSrc := false
		for _, s := range want {
			if !contains(seenBy, s) {
				missingSrc = true
				r.fail("device %q: expected from %s, but only seen by %s", kd.Name, s, strings.Join(seenBy, ","))
			}
		}
		if kd.OS == "swos" && g.ran["mikrotik"] && contains(seenBy, "mikrotik") {
			r.fail("device %q: answer key says os: swos, but it was collected via RouterOS — update the key", kd.Name)
		}
		if kd.OS == "routeros" && contains(seenBy, "swos") {
			r.fail("device %q: answer key says os: routeros, but it was collected via SwitchOS — update the key", kd.Name)
		}
		if !missingSrc {
			how := "seen by " + strings.Join(dedupe(seenBy), ",")
			if len(want) == 0 {
				how += " (no direct source ran: ports not checkable)"
			}
			r.ok("device %q = %s (%s)", kd.Name, g.name(id), how)
		}
	}
	for _, d := range correlate.Duplicates(g.res) {
		r.Duplicates++
		r.fail("duplicate: %s", d)
	}
}

func (g *grader) name(id string) string {
	if d := g.byID[id]; d != nil && d.Name != "" {
		return d.Name
	}
	return id
}

func (g *grader) expectedPort(e KeyEnd) string {
	if g.viaSNMP(e.Device) && e.PortSNMP != "" {
		return e.PortSNMP
	}
	if g.swos(e.Device) && e.PortSwOS != "" {
		return e.PortSwOS
	}
	return e.Port
}

// portMatch: does discovered endpoint ep satisfy expected end e?
// level is "exact", "bond" (bond-level only), "unchecked" or "" (no match).
func (g *grader) portMatch(e KeyEnd, ep model.Endpoint, bond string) string {
	if !g.direct(e.Device) {
		return "unchecked"
	}
	if ep.Interface == "" {
		return ""
	}
	want := g.expectedPort(e)
	names := []string{ep.Interface}
	var iface *model.Interface
	if iface = g.res.Interface(ep.DeviceID, ep.Interface); iface != nil {
		names = append(append(names, iface.Display()), iface.Aliases...)
	}
	for _, n := range names {
		if n == want {
			return "exact"
		}
	}
	if bond != "" && !strings.ContainsAny(bond, " /") && ep.Interface == bond &&
		iface != nil && iface.Kind == model.IfBond {
		return "bond"
	}
	return ""
}

func (g *grader) srcFor(kl *KeyLink) string {
	if (g.viaSNMP(kl.A.Device) || g.viaSNMP(kl.B.Device)) && kl.ExpectSourceSNMP != "" {
		return kl.ExpectSourceSNMP
	}
	if (g.swos(kl.A.Device) || g.swos(kl.B.Device)) && kl.ExpectSourceSwOS != "" {
		return kl.ExpectSourceSwOS
	}
	return kl.ExpectSource
}

func (g *grader) links() {
	r := g.rep
	r.Lines = append(r.Lines, "Links:")
	used := make([]bool, len(g.res.Links))
	// A bond-level link whose member ports nobody reports (a SwitchOS LAG over
	// SNMP) stands for every member cable: key links that match it the same
	// way on both ends may share it.
	usedAs := make([]string, len(g.res.Links))
	expectedPorts := map[[2]string]bool{}
	for i := range g.key.Links {
		kl := &g.key.Links[i]
		desc := fmt.Sprintf("%s %s ↔ %s %s", kl.A.Device, g.expectedPort(kl.A), kl.B.Device, g.expectedPort(kl.B))
		if !kl.Verified {
			r.Unverified++
			r.note("not graded (verified: false): %s", desc)
			continue
		}
		da, oka := g.devOf[kl.A.Device]
		db, okb := g.devOf[kl.B.Device]
		if !oka || !okb {
			r.Missing++
			r.fail("%s: device not discovered", desc)
			continue
		}
		if g.direct(kl.A.Device) {
			expectedPorts[[2]string{da, g.expectedPort(kl.A)}] = true
		}
		if g.direct(kl.B.Device) {
			expectedPorts[[2]string{db, g.expectedPort(kl.B)}] = true
		}
		bondA, bondB := "", ""
		if kl.Bond != nil {
			bondA, bondB = kl.Bond.A, kl.Bond.B
		}
		found := -1
		var la, lb string
		for j, l := range g.res.Links {
			for _, flip := range []bool{false, true} {
				ea, eb := l.A, l.B
				if flip {
					ea, eb = l.B, l.A
				}
				if ea.DeviceID != da || eb.DeviceID != db {
					continue
				}
				ma, mb := g.portMatch(kl.A, ea, bondA), g.portMatch(kl.B, eb, bondB)
				if ma == "" || mb == "" {
					continue
				}
				as := ""
				if kl.Bond != nil && (ma == "bond" || mb == "bond") {
					as = kl.A.Device + "|" + g.expectedPort(kl.A) + "|" + ma + "|" + kl.B.Device + "|" + mb + "|" + eb.Interface
				}
				if used[j] && (as == "" || usedAs[j] != as) {
					continue
				}
				found, la, lb = j, ma, mb
				usedAs[j] = as
				break
			}
			if found >= 0 {
				break
			}
		}
		if found < 0 {
			if w := g.wrongAt(da, kl.A, db); w != "" {
				r.Wrong++
				r.fail("%s: %s", desc, w)
			} else if w := g.wrongAt(db, kl.B, da); w != "" {
				r.Wrong++
				r.fail("%s: %s", desc, w)
			} else {
				r.Missing++
				r.fail("%s: missing", desc)
			}
			continue
		}
		used[found] = true
		l := g.res.Links[found]
		want := g.srcFor(kl)
		got := fmt.Sprintf("%s %d", l.Source, l.Confidence)
		if want != "" && string(l.Source) != want {
			r.Wrong++
			r.fail("%s: found, but source %s (expected %s)", desc, got, want)
			continue
		}
		if kl.Bond != nil && !g.bondOK(l, kl) {
			r.Wrong++
			r.fail("%s: found (%s), but not grouped under a bond", desc, got)
			continue
		}
		extra := ""
		if la == "bond" || lb == "bond" {
			extra = ", bond-level"
		}
		if la == "unchecked" || lb == "unchecked" {
			extra += ", far port not checkable"
		}
		r.ok("%s (%s%s)", desc, got, extra)
	}
	// Anything else between key devices, or on an expected port, is wrong.
	for j, l := range g.res.Links {
		if used[j] {
			continue
		}
		ka, oka := g.keyOf[l.A.DeviceID]
		kb, okb := g.keyOf[l.B.DeviceID]
		onExpected := expectedPorts[[2]string{l.A.DeviceID, l.A.Interface}] || expectedPorts[[2]string{l.B.DeviceID, l.B.Interface}] ||
			expectedPorts[[2]string{l.A.DeviceID, g.display(l.A)}] || expectedPorts[[2]string{l.B.DeviceID, g.display(l.B)}]
		if (oka && okb) || onExpected {
			r.Wrong++
			r.fail("unexpected link %s %s ↔ %s %s (%s %d)", orName(ka, g.name(l.A.DeviceID)), g.display(l.A),
				orName(kb, g.name(l.B.DeviceID)), g.display(l.B), l.Source, l.Confidence)
		}
	}
}

func orName(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (g *grader) display(e model.Endpoint) string {
	if i := g.res.Interface(e.DeviceID, e.Interface); i != nil {
		return i.Display()
	}
	if e.Interface == "" {
		return "?"
	}
	return e.Interface
}

// wrongAt: the expected port on dev is linked to something else.
func (g *grader) wrongAt(dev string, e KeyEnd, other string) string {
	if !g.direct(e.Device) {
		return ""
	}
	for _, l := range g.res.Links {
		for _, p := range [][2]model.Endpoint{{l.A, l.B}, {l.B, l.A}} {
			if p[0].DeviceID == dev && g.portMatch(e, p[0], "") == "exact" {
				if p[1].DeviceID != other {
					return fmt.Sprintf("port is linked to %s %s instead (%s %d)", g.name(p[1].DeviceID), g.display(p[1]), l.Source, l.Confidence)
				}
				return fmt.Sprintf("linked to the right device but wrong port %s (%s %d)", g.display(p[1]), l.Source, l.Confidence)
			}
		}
	}
	return ""
}

// bondOK: each directly observed side shows bond membership. A SwitchOS
// switch over SNMP can't (no LAG table): its end is the key's port_snmp,
// which the key names as the LAG's bridge port.
func (g *grader) bondOK(l model.Link, kl *KeyLink) bool {
	for _, e := range []model.Endpoint{l.A, l.B} {
		name := g.keyOf[e.DeviceID]
		if !g.direct(name) {
			continue
		}
		if g.viaSNMP(name) && (kl.A.Device == name && kl.A.PortSNMP == e.Interface ||
			kl.B.Device == name && kl.B.PortSNMP == e.Interface) {
			continue
		}
		if e.Bond != "" {
			continue
		}
		if i := g.res.Interface(e.DeviceID, e.Interface); i != nil && i.Kind == model.IfBond {
			continue
		}
		return false
	}
	return true
}

func (g *grader) guests() {
	r := g.rep
	if len(g.key.Guests) == 0 {
		return
	}
	r.Lines = append(r.Lines, "Guests:")
	bad := 0
	for _, kg := range g.key.Guests {
		host := g.devOf[kg.Host]
		var hit *model.Device
		for i := range g.res.Devices {
			d := &g.res.Devices[i]
			if d.IsGuest() && d.Name == kg.Name && d.GuestID == fmt.Sprint(kg.ID) {
				hit = d
			}
		}
		switch {
		case hit == nil:
			bad++
			r.fail("guest %s (%s %d) not found", kg.Name, kg.Kind, kg.ID)
		case string(hit.GuestKind) != kg.Kind:
			bad++
			r.fail("guest %s: kind %s, expected %s", kg.Name, hit.GuestKind, kg.Kind)
		case hit.ParentID != host:
			bad++
			r.fail("guest %s: attached to %s, expected %s", kg.Name, g.name(hit.ParentID), kg.Host)
		}
	}
	if bad == 0 {
		r.ok("all %d guests found, attached to their host, none a physical device", len(g.key.Guests))
	}
}

// Summary is a one-line result.
func (r *Report) Summary(k *Key) string {
	state := "PASS"
	if !r.Passed(k) {
		state = "FAIL"
	}
	return fmt.Sprintf("M1 gate %s: %d failures, duplicates %d, missing %d, wrong %d, not graded %d",
		state, len(r.Failures), r.Duplicates, r.Missing, r.Wrong, r.Unverified)
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func dedupe(xs []string) []string {
	m := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !m[x] {
			m[x] = true
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}
