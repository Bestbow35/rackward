// Package correlate merges every snapshot of one cycle into one desired
// state: one device per real thing, plus the links between them (plan §6).
//
// Identity: records are merged by serial, then LLDP chassis ID, then any
// shared MAC, then management IP, then matching system serial hints. Names only break
// ties when resolving an LLDP neighbour that offers nothing better. Two
// records from the same snapshot are never merged (the source already said
// they are different things), nor are a guest and a physical device.
//
// Links, strongest first: LLDP seen from both ends (100), from one end (80),
// LACP partner → bond (60), MAC table (50). One link per physical port.
package correlate

import (
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Result is the correlated state.
type Result struct {
	Devices    []model.Device    `json:"devices"`
	Interfaces []model.Interface `json:"interfaces"`
	Links      []model.Link      `json:"links"`
	Addresses  []model.Address   `json:"addresses"`
	// Services are collectors' port hints (M5), DeviceID set. Discovery
	// confirms them before anything is checked.
	Services []model.Service `json:"services,omitempty"`
	// Health is the health items read this cycle (M7), DeviceID set.
	// HealthRead lists the devices (correlate IDs) with a fresh health read,
	// each with the source kinds that read it: "<device id>|<source>".
	Health     []model.Health `json:"health,omitempty"`
	HealthRead []string       `json:"health_read,omitempty"`
	// HealthPartly are those of HealthRead where another source of the same
	// kind has the device too and wasn't read this time, or where the source
	// couldn't read all of it: there may be more.
	HealthPartly []string `json:"health_partly,omitempty"`
	// StorageDays are earlier days' fill levels (decision 0133), DeviceID set.
	StorageDays []model.StorageDay `json:"storage_days,omitempty"`
	// Routes are reverse proxies' and tunnels' names (M11), DeviceID set to
	// the proxy's device when the proxy reported one.
	Routes []model.Route `json:"routes,omitempty"`
	// Routers are routers' networks, leases, forwards and VPN peers (M13),
	// DeviceID set to the router's device.
	Routers []model.RouterInfo `json:"routers,omitempty"`
	// DNS are DNS / DHCP servers' records, leases and state (M15), DeviceID
	// set to the server's device.
	DNS []model.DNSServer `json:"dns,omitempty"`
	// Backups are backup systems' jobs, copies and what they should protect
	// (M18), every DeviceKey turned into a DeviceID.
	Backups []model.BackupInfo `json:"backups,omitempty"`
	// Storage are NAS datasets, shares and volumes with their sizes
	// (decision 0046), with device IDs.
	Storage []model.StorageArea `json:"storage,omitempty"`
	// Updates are what systems say about their own updates (M19), with
	// device IDs; reports for a device correlate didn't find are dropped.
	Updates []model.UpdateInfo `json:"updates,omitempty"`
	// Configs are devices' configurations (M20), with device IDs; a config
	// of a device correlate didn't find is dropped. One without a device (a
	// UniFi site without a gateway) is kept, by source.
	Configs []model.ConfigFile `json:"configs,omitempty"`
	// Power are UPSes', PDUs', plugs' and servers' power readings (M21), with
	// device IDs; a reading of a device correlate didn't find is dropped.
	Power []model.PowerInfo `json:"power,omitempty"`
	// Usage is what machines use now (decision 0156), with stable references.
	Usage []model.Usage `json:"usage,omitempty"`
	// WiFi are access points' radios and clients (M23), with device IDs for
	// the AP and each client it could place; an AP correlate didn't find is
	// dropped.
	WiFi []model.WiFiAP `json:"wifi,omitempty"`
	// PrivateNets are private networks' machines (decision 0178), DeviceID the server's.
	PrivateNets []model.PrivateNet `json:"private_nets,omitempty"`
	// Blockers is what CrowdSec blocks (decision 0211), DeviceID where it runs.
	Blockers []model.Blocker `json:"blockers,omitempty"`
	// Clusters are Kubernetes clusters' apps (decision 0139), with device IDs.
	Clusters []model.Cluster `json:"clusters,omitempty"`
	// Joined names, for each record that is part of another record's device, that device: what was stored under the record's
	// own ID before they were joined is the same thing (decision 0166).
	Joined map[string]string `json:"-"`
	// NoSuchPorts are ports a MAC table named that their device doesn't have
	// (FDBEntry.NoSuchPort). No link ends there.
	NoSuchPorts []model.Endpoint `json:"no_such_ports,omitempty"`
	// WiFiBehind are devices a MAC table has on a port although they are on Wi-Fi:
	// their access point is somewhere behind it, so there is no cable to them.
	WiFiBehind []WiFiBehind `json:"wifi_behind,omitempty"`
	// Collectors maps each snapshot's collector name to its kind.
	Collectors map[string]string `json:"collectors"`
	// GuestsComplete are the collectors whose empty guest list is the truth
	// (Snapshot.GuestsComplete).
	GuestsComplete map[string]bool `json:"guests_complete,omitempty"`
	// GuestLists are the correlate ID prefixes ("<source>/<key prefix>") under
	// which every guest that exists was reported (Snapshot.GuestLists).
	GuestLists []string `json:"guest_lists,omitempty"`
	// Unread are the correlate ID prefixes of what a source couldn't ask (Snapshot.Unread).
	Unread []string `json:"unread,omitempty"`
	// Unresolved lists evidence that points at nothing known (an LLDP
	// neighbour or LACP partner no source reports as a device).
	Unresolved []Unresolved `json:"unresolved,omitempty"`
	// SharedPorts are the devices of ports whose MAC table holds several, all cabled
	// to each other by hand. One of them is plugged in there, but not said which: no
	// link, but one drawn before is still there.
	SharedPorts []SharedPort `json:"shared_ports,omitempty"`
	// Suggestions are switch ports that look like they lead to an unmanaged
	// switch (M8): the user accepts or dismisses each one.
	Suggestions []Suggestion `json:"suggestions,omitempty"`
	// Notes are decisions worth a human look: refused merges, conflicting
	// link evidence, dropped self-neighbours.
	Notes []string `json:"notes,omitempty"`
}

// Suggestion: a switch port whose MAC table holds two or more devices (known
// or not, none of them a switch) with no cable to any of them and no LLDP
// neighbour — most likely a switch nobody can see (plan §6 rule 5).
type Suggestion struct {
	DeviceID string   `json:"device_id"`
	Port     string   `json:"port"`
	Devices  []string `json:"devices,omitempty"` // known devices behind the port
	Unknown  int      `json:"unknown,omitempty"` // MACs no source knows
	MACs     []string `json:"macs,omitempty"`    // MACs learned there (at most maxSuggestionMACs)
	Evidence string   `json:"evidence"`
}

const maxSuggestionMACs = 20

// SharedPort is one device of such a port (Result.SharedPorts).
type SharedPort struct {
	Port     model.Endpoint `json:"port"`
	DeviceID string         `json:"device_id"`
	Evidence string         `json:"evidence"`
}

// Manual is what the user added by hand (M8), as stored: stable device IDs.
type Manual struct {
	Devices    []model.Device    // ID = stable ID, Source = manual
	Interfaces []model.Interface // DeviceID = stable ID (ports of manual devices)
	Links      []model.Link      // ends name stable device IDs
	// CorrelateIDs maps a discovered device's stable ID to its correlate ID
	// in the last cycle (how a manual link's end is found again).
	CorrelateIDs map[string]string
	// NASPorts is indexed by the last correlate ID and checked against the live serial.
	NASPorts map[string]NASPorts
}

// ManualSource is the source and collector name of manual records.
const ManualSource = model.SourceManual

// ManualID is the correlate ID of a manual device.
func ManualID(stableID string) string { return ManualSource + "/" + stableID }

// Unresolved is one piece of evidence that names an unknown device.
type Unresolved struct {
	DeviceID string `json:"device_id"`
	Port     string `json:"port"`
	Kind     string `json:"kind"` // lldp | lacp
	Detail   string `json:"detail"`
}

// Device returns the device with id, or nil.
func (r *Result) Device(id string) *model.Device {
	for i := range r.Devices {
		if r.Devices[i].ID == id {
			return &r.Devices[i]
		}
	}
	return nil
}

// Interface returns the named interface of a device, or nil.
func (r *Result) Interface(devID, name string) *model.Interface {
	for i := range r.Interfaces {
		if r.Interfaces[i].DeviceID == devID && r.Interfaces[i].Name == name {
			return &r.Interfaces[i]
		}
	}
	return nil
}

// record is one device as one snapshot reported it.
type record struct {
	snap  int
	dev   model.Device
	ifs   []model.Interface
	addrs []model.Address
	svcs  []model.Service
	hlth  []model.Health
	hread bool // the snapshot read this record's health
	hpart bool // …but not all of it
	ips   []string
	id    string // assigned group ID
}

type state struct {
	snaps []*collector.Snapshot
	recs  []*record
	byKey map[string]int // snap|key → rec index
	uf    []int
	notes []string

	devs   map[string]*model.Device      // id → merged device
	ifaces map[string][]*model.Interface // id → interfaces
	order  []string                      // device ids, sorted
	byMAC  map[string]string             // mac → device id
	// shared: MACs held by devices that announce different LLDP chassis IDs
	// (a vendor's internal MAC): they identify none of them.
	shared  map[string]bool
	ifByMAC map[string]*model.Interface
	byIP    map[string][]string // ip → device ids
	byChas  map[string]string   // non-MAC chassis id → device id
	fdbDevs map[string]bool     // devices that report a MAC table
	// Switches that never show one (decision 0188), and what has the address
	// of their gateway.
	tableless, gateways map[string]bool
	// nameRank: how much each device's Name is worth (selfNamed for a name
	// the device reported itself; M15, decision 0030).
	nameRank map[string]int

	man      *Manual
	manSnap  int              // index of the manual snapshot, -1 if none
	nbrPorts map[end]bool     // ports with any LLDP neighbour (resolved or not)
	traffic  []stretch        // what went through ports in a bond, the shortest time first
	fdbViews map[end]*fdbView // MAC table per switch port
	fdbKeys  []end            // fdbViews keys, sorted
	wifiMACs map[string]bool  // the clients access points report
	behind   []WiFiBehind     // Result.WiFiBehind
}

// WiFiBehind is a device on Wi-Fi that a MAC table has behind a port. The port is
// unknown behind a switch without a MAC table.
type WiFiBehind struct {
	From     model.Endpoint `json:"from"`
	DeviceID string         `json:"device_id"`
}

// Correlate merges snapshots into one Result. Input order does not matter.
func Correlate(snaps []*collector.Snapshot) *Result { return CorrelateWith(snaps, nil) }

// CorrelateWith also takes what the user added by hand: manual devices join
// as records of their own (merged only with the found device the user said it
// is, decision 0217), manual links
// take their ports first, and the devices behind a port cabled to a manual
// unmanaged switch are linked to it.
func CorrelateWith(snaps []*collector.Snapshot, man *Manual) *Result {
	snaps = append([]*collector.Snapshot(nil), snaps...)
	if man != nil && len(man.Devices) > 0 {
		ms := collector.NewSnapshot(ManualSource, ManualSource)
		for _, d := range man.Devices {
			d.Key, d.ID, d.Source = d.ID, "", ManualSource
			if len(d.MACs) > 0 {
				// It is a device others see (decision 0217): what it uses and whether it
				// is on is theirs to say, in this scan. Nobody says it now: not known.
				d.MgmtIP, d.Hostname, d.Status = "", "", model.StatusUnknown
			}
			ms.Devices = append(ms.Devices, d)
		}
		for _, i := range man.Interfaces {
			i.DeviceKey, i.DeviceID, i.Source = i.DeviceID, "", ManualSource
			ms.Interfaces = append(ms.Interfaces, i)
		}
		snaps = append(snaps, ms)
	}
	sort.SliceStable(snaps, func(i, j int) bool {
		if snaps[i].Kind != snaps[j].Kind {
			return snaps[i].Kind < snaps[j].Kind
		}
		return snaps[i].Collector < snaps[j].Collector
	})
	s := &state{snaps: snaps, byKey: map[string]int{}, man: man, manSnap: -1}
	for i, sn := range snaps {
		if sn.Kind == ManualSource && sn.Collector == ManualSource {
			s.manSnap = i
		}
	}
	s.collect()
	s.confirmNASPorts()
	s.merge()
	s.build()
	res := &Result{}
	s.links(res)
	s.output(res)
	res.Notes = append(res.Notes, s.notes...)
	return res
}

func key(snap int, k string) string { return fmt.Sprintf("%d|%s", snap, k) }

func (s *state) collect() {
	for si, sn := range s.snaps {
		for _, list := range [][]model.Device{sn.Devices, sn.Guests} {
			for _, d := range list {
				r := &record{snap: si, dev: d}
				s.byKey[key(si, d.Key)] = len(s.recs)
				s.recs = append(s.recs, r)
			}
		}
		for _, i := range sn.Interfaces {
			if ri, ok := s.byKey[key(si, i.DeviceKey)]; ok {
				s.recs[ri].ifs = append(s.recs[ri].ifs, i)
			}
		}
		for _, v := range sn.Services {
			if ri, ok := s.byKey[key(si, v.DeviceKey)]; ok {
				s.recs[ri].svcs = append(s.recs[ri].svcs, v)
			}
		}
		for _, h := range sn.Health {
			if ri, ok := s.byKey[key(si, h.DeviceKey)]; ok {
				s.recs[ri].hlth = append(s.recs[ri].hlth, h)
			}
		}
		for _, k := range sn.HealthRead {
			if ri, ok := s.byKey[key(si, k)]; ok {
				s.recs[ri].hread = true
			}
		}
		for _, k := range sn.HealthPartly {
			if ri, ok := s.byKey[key(si, k)]; ok {
				s.recs[ri].hpart = true
			}
		}
		for _, a := range sn.Addresses {
			if ri, ok := s.byKey[key(si, a.DeviceKey)]; ok {
				s.recs[ri].addrs = append(s.recs[ri].addrs, a)
				if ip := usableIP(a.IP); ip != "" {
					s.recs[ri].ips = append(s.recs[ri].ips, ip)
				}
			}
		}
	}
	for _, r := range s.recs {
		if ip := usableIP(r.dev.MgmtIP); ip != "" {
			r.ips = append(r.ips, ip)
		}
	}
}

func usableIP(s string) string {
	a, err := netip.ParseAddr(s)
	if err != nil || a.IsLoopback() || a.IsUnspecified() || a.IsLinkLocalUnicast() || a.IsMulticast() {
		return ""
	}
	return a.Unmap().String()
}

func (r *record) macs() []string {
	var out []string
	add := func(m string) {
		if model.UsableMAC(m) {
			out = append(out, m)
		}
	}
	for _, m := range r.dev.MACs {
		add(m)
	}
	add(model.MustMAC(r.dev.ChassisID))
	for _, i := range r.ifs {
		add(i.MAC)
	}
	return out
}

func serial(d *model.Device) string { return SerialKey(d.Serial) }

// SerialKey is model.SerialKey.
func SerialKey(s string) string { return model.SerialKey(s) }

// --- identity merge (union-find with veto rules) ---

func (s *state) find(i int) int {
	for s.uf[i] != i {
		s.uf[i] = s.uf[s.uf[i]]
		i = s.uf[i]
	}
	return i
}

// members returns every record in i's group.
func (s *state) members(i int) []*record {
	root := s.find(i)
	var out []*record
	for j := range s.recs {
		if s.find(j) == root {
			out = append(out, s.recs[j])
		}
	}
	return out
}

// veto says why two groups must not merge, or "". bySerial: the evidence is a
// shared serial number, which outranks the LLDP chassis ID check.
func (s *state) veto(a, b int, bySerial bool) string {
	ga, gb := s.members(a), s.members(b)
	for _, r := range append(append([]*record(nil), ga...), gb...) {
		if r.snap == s.manSnap {
			return "added by hand (only the user says which found device that is)"
		}
	}
	snapsA := map[int][]*record{}
	serA := map[string]bool{}
	guestA, physA := false, false
	for _, r := range ga {
		snapsA[r.snap] = append(snapsA[r.snap], r)
		if x := serial(&r.dev); x != "" {
			serA[x] = true
		}
		if !r.dev.Observed && !r.dev.MayBeGuest {
			guestA = guestA || r.dev.IsGuest()
			physA = physA || !r.dev.IsGuest()
		}
	}
	serB := map[string]bool{}
	guestB, physB := false, false
	for _, r := range gb {
		if slices.ContainsFunc(snapsA[r.snap], func(x *record) bool { return !cardsOfOne(x, r, ga, gb) }) {
			return "both reported as separate devices by " + s.snaps[r.snap].Collector
		}
		if x := serial(&r.dev); x != "" {
			serB[x] = true
		}
		if !r.dev.Observed && !r.dev.MayBeGuest {
			guestB = guestB || r.dev.IsGuest()
			physB = physB || !r.dev.IsGuest()
		}
	}
	if len(serA) > 0 && len(serB) > 0 {
		shared := false
		for x := range serA {
			shared = shared || serB[x]
		}
		if !shared {
			return "different serial numbers"
		}
	}
	if (guestA && physB) || (physA && guestB) {
		return "a guest and a physical device"
	}
	// Each announces its own, different LLDP identity: a MAC or address they
	// share is a shared one (a vendor's internal MAC, a cloned config), not
	// one device.
	if ca, cb := ownChassis(ga), ownChassis(gb); !bySerial && len(ca) > 0 && len(cb) > 0 && !overlap(ca, cb) {
		return chassisVeto + " (" + strings.Join(ca, ", ") + " and " + strings.Join(cb, ", ") + ")"
	}
	return ""
}

// cardsOfOne: x and y, two observed records of one source, are network cards
// of the same device. A controller or an ARP table lists every MAC as a client
// of its own; the device itself (a VM with two network cards) says that it has
// them all.
func cardsOfOne(x, y *record, groups ...[]*record) bool {
	mx, my := x.macs(), y.macs()
	if !x.dev.Observed || !y.dev.Observed || len(mx) == 0 || len(my) == 0 {
		return false
	}
	for _, g := range groups {
		for _, r := range g {
			if r.dev.Observed {
				continue
			}
			own := r.macs()
			if !slices.ContainsFunc(slices.Concat(mx, my), func(m string) bool { return !slices.Contains(own, m) }) {
				return true
			}
		}
	}
	return false
}

const chassisVeto = "different LLDP chassis IDs"

// ownChassis lists the LLDP chassis MACs a group's records report about
// themselves (an observed record's view of another device doesn't count).
func ownChassis(g []*record) []string {
	var out []string
	for _, r := range g {
		if m := model.MustMAC(r.dev.ChassisID); !r.dev.Observed && model.UsableMAC(m) && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	sort.Strings(out)
	return out
}

func (s *state) union(a, b int, why string, bySerial bool) {
	ra, rb := s.find(a), s.find(b)
	if ra == rb {
		return
	}
	if v := s.veto(a, b, bySerial); v != "" {
		if m, ok := strings.CutPrefix(why, "MAC "); ok && strings.HasPrefix(v, chassisVeto) {
			s.shared[m] = true
		}
		s.notes = append(s.notes, fmt.Sprintf("not merged: %s and %s share %s, but are %s",
			s.label(a), s.label(b), why, v))
		return
	}
	if rb < ra {
		ra, rb = rb, ra
	}
	s.uf[rb] = ra
}

func (s *state) label(i int) string {
	r := s.recs[i]
	n := r.dev.Name
	if n == "" {
		n = r.dev.Key
	}
	return fmt.Sprintf("%q (%s)", n, s.snaps[r.snap].Collector)
}

func (s *state) merge() {
	s.uf = make([]int, len(s.recs))
	s.shared = map[string]bool{}
	for i := range s.uf {
		s.uf[i] = i
	}
	pass := func(why string, idents func(r *record) []string) {
		first := map[string]int{}
		for i, r := range s.recs {
			for _, id := range idents(r) {
				if j, ok := first[id]; ok {
					s.union(j, i, why+" "+id, why == "serial")
				} else {
					first[id] = i
				}
			}
		}
	}
	pass("serial", func(r *record) []string {
		if x := serial(&r.dev); x != "" {
			return []string{x}
		}
		return nil
	})
	pass("LLDP chassis ID", func(r *record) []string {
		if c := strings.TrimSpace(r.dev.ChassisID); c != "" && model.MustMAC(c) == "" {
			return []string{c}
		}
		return nil
	})
	pass("MAC", func(r *record) []string {
		if r.snap == s.manSnap {
			return nil // mergeSaidSame
		}
		return r.macs()
	})
	// Management IP: one record's mgmt IP among another's addresses.
	holders := map[string][]int{}
	for i, r := range s.recs {
		seen := map[string]bool{}
		for _, ip := range r.ips {
			if !seen[ip] {
				seen[ip] = true
				holders[ip] = append(holders[ip], i)
			}
		}
	}
	for i, r := range s.recs {
		ip := usableIP(r.dev.MgmtIP)
		for _, j := range holders[ip] {
			if j == i || s.find(i) == s.find(j) {
				continue
			}
			// The same address on two different MACs is two devices (an IP
			// conflict, or a stale ARP entry or lease), not one.
			if a, b := r.macsOn(ip), s.recs[j].macsOn(ip); len(a) > 0 && len(b) > 0 && !overlap(a, b) {
				s.notes = append(s.notes, fmt.Sprintf("not merged: %s and %s share management IP %s, but it is on MAC %s for one and %s for the other",
					s.label(i), s.label(j), ip, strings.Join(a, ", "), strings.Join(b, ", ")))
				continue
			}
			s.union(i, j, "management IP "+ip, false)
		}
	}
	s.mergeSerialHints()
	s.mergeHostsByName()
	s.mergeContainers()
	s.mergeSaidSame()
}

// mergeSaidSame joins a device added by hand to the found one the user said it
// is, by its MAC (decision 0217). That one is only known from what others see
// of it, such as a router's ARP table. Once a source reads the device itself,
// that says more than what was typed: the two are apart again.
func (s *state) mergeSaidSame() {
	for i, r := range s.recs {
		own := r.macs()
		if r.snap != s.manSnap || len(own) == 0 {
			continue
		}
		var found []int
		read := -1 // a record of a source that reads the device itself
		for j, o := range s.recs {
			if o.snap == s.manSnap || !overlap(own, o.macs()) {
				continue
			}
			found = append(found, j)
			if slices.ContainsFunc(s.members(j), func(m *record) bool {
				return m.snap != s.manSnap && (!m.dev.Observed || m.dev.IsGuest() || m.dev.MayBeGuest)
			}) {
				read = j
			}
		}
		if read >= 0 {
			s.notes = append(s.notes, fmt.Sprintf("not merged: %s was said to be %s, which a source reads itself now", s.label(i), s.label(read)))
			r.dev.MACs = nil
			continue
		}
		for _, j := range found {
			if a, b := s.find(i), s.find(j); a != b {
				s.uf[max(a, b)] = min(a, b)
			}
		}
	}
}

// A hint can come from board firmware with a placeholder in the serial field.
// Be stricter here without changing how other sources compare their serials.
func serialHintKey(raw string) string {
	sn := SerialKey(raw)
	switch sn {
	case "UNKNOWN", "INVALID", "NOT SPECIFIED", "NOT APPLICABLE", "NOT AVAILABLE", "123456789":
		return ""
	}
	if strings.Trim(sn, "0X- ") == "" {
		return ""
	}
	return sn
}

// A controller's serial can confirm one host when the network couldn't
// identify it (issue 63). It never replaces a host serial or vetoes a match.
func (s *state) mergeSerialHints() {
	if !slices.ContainsFunc(s.snaps, func(sn *collector.Snapshot) bool { return len(sn.SerialHints) > 0 }) {
		return
	}
	hints, hosts := map[string][]int{}, map[string][]int{}
	systems := map[int]int{}
	for i, r := range s.recs {
		d := &r.dev
		if r.snap == s.manSnap || d.Observed || d.IsGuest() || d.MayBeGuest || (d.Kind != model.KindServer && d.Kind != model.KindNAS) {
			continue
		}
		systems[s.find(i)]++
		if raw, ok := s.snaps[r.snap].SerialHints[d.Key]; ok {
			if sn := serialHintKey(raw); sn != "" {
				hints[sn] = append(hints[sn], i)
			}
		} else if sn := serial(d); sn != "" {
			hosts[sn] = append(hosts[sn], i)
		}
	}
	for _, sn := range slices.Sorted(maps.Keys(hints)) {
		from, to := hints[sn], hosts[sn]
		if len(from) != 1 || len(to) != 1 {
			continue
		}
		// Leave machines already identified by MAC or IP alone.
		a, b := from[0], to[0]
		if systems[s.find(a)] == 1 && systems[s.find(b)] == 1 {
			s.union(a, b, "a matching system serial", false)
		}
	}
}

// hostNames are the names a record goes by, without a domain, in lower case.
func (r *record) hostNames() []string {
	var out []string
	for _, n := range []string{r.dev.Hostname, r.dev.Name} {
		if n = model.MachineName(n); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// mergeHostsByName joins a Docker host whose agent calls its manager (Komodo 2, Arcane 3) to the machine it is (decision
// 0166). The manager knows such a host by its host name and nothing else: no address, no MAC. This is the one case where a
// name is enough, and only when exactly one VM, container or machine has it.
func (s *state) mergeHostsByName() {
	var nameless []int // hosts of containers with nothing but a name
	seen := map[int]bool{}
	for _, r := range s.recs {
		if r.dev.GuestKind != model.GuestContainer {
			continue
		}
		pi, ok := s.byKey[key(r.snap, r.dev.ParentKey)]
		if !ok || seen[pi] {
			continue
		}
		seen[pi] = true
		h := s.recs[pi]
		if h.dev.Observed && h.dev.Hostname != "" && len(h.ips) == 0 && len(h.macs()) == 0 && serial(&h.dev) == "" {
			nameless = append(nameless, pi)
		}
	}
	sort.Ints(nameless)
	byName := map[string]int{}
	for _, i := range nameless {
		host := *s.recs[i]
		host.dev.Name = "" // the manager's own name for it, not the machine's
		for _, n := range host.hostNames() {
			machines := map[int]int{}
			for j, r := range s.recs {
				if slices.Contains(nameless, j) || r.dev.GuestKind == model.GuestContainer || r.dev.GuestKind == model.GuestApp ||
					!slices.Contains(r.hostNames(), n) {
					continue
				}
				if _, ok := machines[s.find(j)]; !ok {
					machines[s.find(j)] = j
				}
			}
			switch len(machines) {
			case 1:
				for _, j := range machines {
					s.union(j, i, "host name "+n, false)
				}
			case 0: // no other source knows it: two managers of it still mean the same one
				if j, ok := byName[n]; ok {
					s.union(j, i, "host name "+n, false)
				} else {
					byName[n] = i
				}
			default:
				s.notes = append(s.notes, fmt.Sprintf("not merged: %s has only its host name %s, and %d devices have that name", s.label(i), n, len(machines)))
			}
		}
	}
}

// mergeContainers joins a container that several sources list (a Docker host read directly and through a manager): on one
// host a container's name is its own (decisions 0029, 0166).
func (s *state) mergeContainers() {
	first := map[string]int{}
	for i, r := range s.recs {
		if r.dev.GuestKind != model.GuestContainer || r.dev.Name == "" {
			continue
		}
		pi, ok := s.byKey[key(r.snap, r.dev.ParentKey)]
		if !ok {
			continue
		}
		k := fmt.Sprintf("%d|%s", s.find(pi), r.dev.Name)
		if j, ok := first[k]; !ok {
			first[k] = i
		} else if s.recs[j].snap != r.snap {
			s.union(j, i, "host and container name "+r.dev.Name, false)
		}
	}
}

// macsOn returns the MACs the record holds ip on: the MACs of the interfaces
// its addresses put ip on, or, for an observed record with a single MAC (an
// ARP entry, a lease, a controller's client), that MAC. Empty when unknown,
// like a bridge whose MAC the source doesn't report.
func (r *record) macsOn(ip string) []string {
	names := map[string]bool{}
	for _, a := range r.addrs {
		if a.Interface != "" && usableIP(a.IP) == ip {
			names[a.Interface] = true
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, i := range r.ifs {
		if names[i.Name] && model.UsableMAC(i.MAC) && !seen[i.MAC] {
			seen[i.MAC] = true
			out = append(out, i.MAC)
		}
	}
	if len(out) == 0 && r.dev.Observed {
		for _, m := range r.macs() {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
		if len(out) != 1 {
			return nil
		}
	}
	sort.Strings(out)
	return out
}

func overlap(a, b []string) bool {
	for _, x := range a {
		if slices.Contains(b, x) {
			return true
		}
	}
	return false
}

// --- merged devices ---

var kindRank = map[model.DeviceKind]int{
	model.KindRouter: 0, model.KindSwitch: 1, model.KindAP: 2, model.KindUnmanaged: 2, model.KindServer: 3,
	model.KindNAS: 3, model.KindOther: 5, model.KindClient: 6,
}

func (s *state) build() {
	groups := map[int][]int{}
	for i := range s.recs {
		groups[s.find(i)] = append(groups[s.find(i)], i)
	}
	s.devs = map[string]*model.Device{}
	s.ifaces = map[string][]*model.Interface{}
	s.byMAC = map[string]string{}
	s.ifByMAC = map[string]*model.Interface{}
	s.byIP = map[string][]string{}
	s.byChas = map[string]string{}
	s.fdbDevs = map[string]bool{}
	s.tableless, s.gateways = map[string]bool{}, map[string]bool{}
	s.nameRank = map[string]int{}

	roots := make([]int, 0, len(groups))
	for r := range groups {
		roots = append(roots, r)
	}
	sort.Ints(roots)
	for _, root := range roots {
		idx := groups[root]
		// Self-reported records first, those that yield after the others, then snapshot order.
		sort.SliceStable(idx, func(a, b int) bool {
			ra, rb := s.recs[idx[a]], s.recs[idx[b]]
			if ra.dev.Observed != rb.dev.Observed {
				return !ra.dev.Observed
			}
			if ra.dev.Yields != rb.dev.Yields {
				return !ra.dev.Yields
			}
			return ra.snap < rb.snap
		})
		p := s.recs[idx[0]]
		d := p.dev
		d.ID = s.snaps[p.snap].Collector + "/" + p.dev.Key // manual: ManualID(stable ID)
		d.Key = ""
		d.MACs = nil
		d.Sources = nil
		d.Observed = true
		for _, i := range idx {
			r := s.recs[i]
			r.id = d.ID
			fill(&d, &r.dev)
			d.Observed = d.Observed && r.dev.Observed
			src := s.snaps[r.snap].Collector
			if !slices.Contains(d.Sources, src) {
				d.Sources = append(d.Sources, src)
			}
			for _, m := range r.macs() {
				if !slices.Contains(d.MACs, m) && !s.shared[m] {
					d.MACs = append(d.MACs, m)
				}
			}
		}
		// The name: a self-reported one first (fill already took it), else
		// the best-ranked observed one (an alias beats an announced hostname).
		best, name := -1, ""
		for _, i := range idx {
			r := s.recs[i]
			if r.dev.Name == "" {
				continue
			}
			rank := r.dev.NameRank
			if !r.dev.Observed {
				rank = selfNamed
			}
			if rank > best {
				best, name = rank, r.dev.Name
			}
		}
		if name != "" {
			d.Name = name
		}
		s.nameRank[d.ID] = best
		sort.Strings(d.MACs)
		s.devs[d.ID] = &d
		s.order = append(s.order, d.ID)
	}
	// Parents (guest → host) and interfaces.
	for _, r := range s.recs {
		d := s.devs[r.id]
		if r.dev.ParentKey != "" {
			if pi, ok := s.byKey[key(r.snap, r.dev.ParentKey)]; ok {
				d.ParentID = s.recs[pi].id
			}
		}
		if !r.dev.Yields {
			for _, i := range r.ifs {
				s.addIface(d.ID, i)
			}
		}
	}
	for _, r := range s.recs { // after the others, whose names for a guest's cards count
		if r.dev.Yields {
			s.addOwnIfaces(s.devs[r.id], r)
		}
	}
	for _, id := range s.order {
		d := s.devs[id]
		for _, m := range d.MACs {
			if _, taken := s.byMAC[m]; !taken {
				s.byMAC[m] = id
			}
		}
		if c := strings.TrimSpace(d.ChassisID); c != "" && model.MustMAC(c) == "" {
			s.byChas[c] = id
		}
	}
	for _, r := range s.recs {
		for _, ip := range r.ips {
			if !slices.Contains(s.byIP[ip], r.id) {
				s.byIP[ip] = append(s.byIP[ip], r.id)
			}
		}
	}
	s.names()
	s.attach()
	sort.SliceStable(s.order, func(a, b int) bool { return s.less(s.order[a], s.order[b]) })
}

// selfNamed ranks a name a device reported about itself: no hint replaces it.
const selfNamed = 100

// names applies the snapshots' name hints (DNS records, DHCP leases and
// reservations: M15, decision 0030) to the devices other sources found: the
// one with the hint's MAC, else the only one with its address. A hint
// replaces a name only when it ranks higher, so a device's own name, or an
// alias someone gave it, stays. Hints never make a device or merge two.
func (s *state) names() {
	for _, sn := range s.snaps {
		for _, h := range sn.Names {
			name := strings.TrimSpace(h.Name)
			if name == "" {
				continue
			}
			id := ""
			if m := model.MustMAC(h.MAC); m != "" {
				id = s.byMAC[m]
			}
			if ip := usableIP(h.IP); id == "" && ip != "" && len(s.byIP[ip]) == 1 {
				id = s.byIP[ip][0]
			}
			d := s.devs[id]
			if d == nil || h.Rank <= s.nameRank[id] {
				continue
			}
			d.Name, s.nameRank[id] = name, h.Rank
		}
	}
}

func (s *state) less(a, b string) bool {
	da, db := s.devs[a], s.devs[b]
	if kindRank[da.Kind] != kindRank[db.Kind] {
		return kindRank[da.Kind] < kindRank[db.Kind]
	}
	if da.Name != db.Name {
		return da.Name < db.Name
	}
	return a < b
}

// attach finds the machine a USB device is plugged into: the one that has the
// address its source reports (a VM's or container's: its host, and none when
// that isn't known). Not exactly one such machine, or only the device itself:
// none.
func (s *state) attach() {
	hosts := map[string][]string{} // device id → machines at its AttachedIP
	for _, r := range s.recs {
		for _, id := range s.byIP[usableIP(r.dev.AttachedIP)] {
			if h := s.physical(id); h != r.id && !s.devs[h].IsGuest() && !slices.Contains(hosts[r.id], h) {
				hosts[r.id] = append(hosts[r.id], h)
			}
		}
	}
	for id, h := range hosts {
		if len(h) == 1 {
			s.devs[id].AttachedID = h[0]
		}
	}
}

// fill copies empty fields of dst from src.
func fill(dst, src *model.Device) {
	str := func(d *string, v string) {
		if *d == "" {
			*d = v
		}
	}
	str(&dst.Name, src.Name)
	str(&dst.Hostname, src.Hostname)
	if !src.Yields || dst.GuestKind != model.GuestLXC && dst.GuestKind != model.GuestContainer {
		str(&dst.Vendor, src.Vendor) // a container is told its host's
		str(&dst.Model, src.Model)
	}
	str(&dst.ModelCode, src.ModelCode)
	str(&dst.Serial, src.Serial)
	if src.Yields && src.OSVersion != "" && dst.OSVersion == "" {
		dst.OS = "" // the host only knows "Linux" or "Debian"; the system itself says which one (decision 0156)
	}
	str(&dst.OS, src.OS)
	str(&dst.OSVersion, src.OSVersion)
	str(&dst.MgmtIP, src.MgmtIP)
	str(&dst.ChassisID, src.ChassisID)
	str(&dst.Image, src.Image)
	str(&dst.ImageDigest, src.ImageDigest)
	str(&dst.PortNote, src.PortNote)
	str(&dst.AttachedIP, src.AttachedIP)
	if dst.Install == nil {
		dst.Install = src.Install
	}
	if len(dst.HomeLabels) == 0 && len(src.HomeLabels) > 0 {
		dst.HomeLabels = src.HomeLabels
	}
	if dst.Kind == "" || (dst.Kind == model.KindClient && !src.Observed) ||
		(dst.Kind == model.KindOther && src.MayBeGuest && !src.Yields && src.Kind != "") {
		// A router OS reporting itself says what the VM it runs in is (M13).
		dst.Kind = src.Kind
	}
	if dst.GuestKind == "" {
		dst.GuestKind, dst.GuestID = src.GuestKind, src.GuestID
	}
	if dst.Status == "" || dst.Status == model.StatusUnknown {
		dst.Status = src.Status
	}
}

// addOwnIfaces adds what a guest's own system says about its network cards
// (decision 0156). Its host has them already, by its own names ("net0"), with
// the same MAC: the system's name becomes another name for that one, or each
// card would be there twice.
func (s *state) addOwnIfaces(d *model.Device, r *record) {
	for _, i := range r.ifs {
		if d.IsGuest() && i.MAC != "" && i.Name != "" {
			if k := slices.IndexFunc(s.ifaces[d.ID], func(x *model.Interface) bool {
				return x.MAC == i.MAC && x.Name != "" && x.Name != i.Name
			}); k >= 0 {
				x := s.ifaces[d.ID][k]
				if !slices.Contains(x.Aliases, i.Name) {
					x.Aliases = append(x.Aliases, i.Name)
				}
				for a := range r.addrs {
					if r.addrs[a].Interface == i.Name {
						r.addrs[a].Interface = x.Name
					}
				}
				continue
			}
		}
		s.addIface(d.ID, i)
	}
}

func (s *state) addIface(id string, i model.Interface) {
	i.DeviceID = id
	i.DeviceKey = ""
	list := s.ifaces[id]
	for _, x := range list {
		sameName := i.Name != "" && x.Name == i.Name
		sameMAC := i.MAC != "" && x.MAC == i.MAC && (i.Name == "" || x.Name == "")
		if sameName || sameMAC {
			if x.Name == "" && i.Name != "" {
				// Until now only a MAC someone saw (a router's lease, a client list): this one knows the port, so all
				// it says counts (its bond above all), and the other only fills in what it leaves out.
				seen := *x
				*x = i
				i = seen
			}
			if x.MAC == "" {
				x.MAC = i.MAC
			}
			if x.Kind == "" || (x.Kind == model.IfEthernet && i.Kind != "") {
				if i.Kind != "" && i.Kind != model.IfWireless {
					x.Kind = i.Kind
				}
			}
			for _, a := range i.Aliases {
				if !slices.Contains(x.Aliases, a) {
					x.Aliases = append(x.Aliases, a)
				}
			}
			if x.Label == "" {
				x.Label = i.Label
			}
			return
		}
	}
	c := i
	s.ifaces[id] = append(list, &c)
	if model.UsableMAC(c.MAC) && !s.shared[c.MAC] {
		if _, taken := s.ifByMAC[c.MAC]; !taken || c.Name != "" {
			s.ifByMAC[c.MAC] = &c
		}
	}
}

// port finds a device's interface by name or alias (never by label).
func (s *state) port(id, name string) *model.Interface {
	if name == "" {
		return nil
	}
	for _, x := range s.ifaces[id] {
		if x.Name == name {
			return x
		}
	}
	for _, x := range s.ifaces[id] {
		if slices.Contains(x.Aliases, name) || strings.EqualFold(x.Name, name) {
			return x
		}
	}
	return nil
}

// owner is the device a MAC belongs to (interface MACs, device MACs, chassis).
func (s *state) owner(mac string) string {
	if i, ok := s.ifByMAC[mac]; ok {
		return i.DeviceID
	}
	return s.byMAC[mac]
}

func (s *state) output(res *Result) {
	res.Collectors = map[string]string{}
	for _, sn := range s.snaps {
		res.Collectors[sn.Collector] = sn.Kind
		if sn.GuestsComplete {
			if res.GuestsComplete == nil {
				res.GuestsComplete = map[string]bool{}
			}
			res.GuestsComplete[sn.Collector] = true
		}
		for _, p := range sn.GuestLists {
			res.GuestLists = append(res.GuestLists, sn.Collector+"/"+p)
		}
		for _, p := range sn.Unread {
			res.Unread = append(res.Unread, sn.Collector+"/"+p)
		}
	}
	res.Joined = map[string]string{}
	for _, r := range s.recs {
		if own := s.snaps[r.snap].Collector + "/" + r.dev.Key; own != r.id {
			res.Joined[own] = r.id
		}
	}
	seenAddr := map[string]bool{}
	for _, r := range s.recs {
		for _, a := range r.addrs {
			a.DeviceID, a.DeviceKey = r.id, ""
			k := a.DeviceID + "|" + a.Interface + "|" + a.IP
			if !seenAddr[k] {
				seenAddr[k] = true
				res.Addresses = append(res.Addresses, a)
			}
		}
	}
	seenSvc := map[string]bool{}
	for _, r := range s.recs {
		for _, v := range r.svcs {
			v.DeviceID, v.DeviceKey = r.id, ""
			k := fmt.Sprintf("%s|%d|%s", v.DeviceID, v.Port, v.Protocol)
			if !seenSvc[k] {
				seenSvc[k] = true
				res.Services = append(res.Services, v)
			}
		}
	}
	reads := map[string]map[int]bool{} // device + kind → snapshot → whether it read the health
	for _, r := range s.recs {
		k := r.id + "|" + s.snaps[r.snap].Kind
		if reads[k] == nil {
			reads[k] = map[int]bool{}
		}
		reads[k][r.snap] = (reads[k][r.snap] || r.hread) && !r.hpart
	}
	seenH := map[string]bool{}
	var yielding []model.Health // items another source's own come before (decision 0156)
	for _, r := range s.recs {
		if r.hread {
			k := r.id + "|" + s.snaps[r.snap].Kind
			if !seenH[k] {
				seenH[k] = true
				res.HealthRead = append(res.HealthRead, k)
				for _, read := range reads[k] {
					if !read {
						res.HealthPartly = append(res.HealthPartly, k)
						break
					}
				}
			}
		}
		for _, h := range r.hlth {
			if !r.hread {
				continue // only a fresh read replaces what's stored
			}
			h.DeviceID, h.DeviceKey = r.id, ""
			if h.Yields {
				if d := s.devs[r.id]; d != nil && (d.GuestKind == model.GuestLXC || d.GuestKind == model.GuestContainer) &&
					(h.Kind == model.HealthDisk || h.Kind == model.HealthPool || h.Kind == model.HealthSensor) {
					continue // a container sees its host's hardware as its own
				}
				yielding = append(yielding, h)
				continue
			}
			if k := h.DeviceID + "|" + h.Key(); !seenH[k] {
				seenH[k] = true
				res.Health = append(res.Health, h)
			}
		}
	}
	for _, h := range yielding {
		if k := h.DeviceID + "|" + h.Key(); !seenH[k] {
			seenH[k] = true
			res.Health = append(res.Health, h)
		}
	}
	for si, sn := range s.snaps {
		for _, rt := range sn.Routes {
			if rt.DeviceKey != "" {
				if ri, ok := s.byKey[key(si, rt.DeviceKey)]; ok {
					rt.DeviceID = s.recs[ri].id
				}
			}
			rt.DeviceKey = ""
			res.Routes = append(res.Routes, rt)
		}
	}
	for si, sn := range s.snaps {
		for _, ri := range sn.Routers {
			if x, ok := s.byKey[key(si, ri.DeviceKey)]; ok && ri.DeviceKey != "" {
				ri.DeviceID = s.recs[x].id
			}
			ri.DeviceKey = ""
			res.Routers = append(res.Routers, ri)
		}
	}
	sort.SliceStable(res.Routers, func(i, j int) bool { return res.Routers[i].Source < res.Routers[j].Source })
	for si, sn := range s.snaps {
		for _, x := range sn.DNS {
			if i, ok := s.byKey[key(si, x.DeviceKey)]; ok && x.DeviceKey != "" {
				x.DeviceID = s.recs[i].id
			}
			x.DeviceKey = ""
			res.DNS = append(res.DNS, x)
		}
	}
	sort.SliceStable(res.DNS, func(i, j int) bool { return res.DNS[i].Source < res.DNS[j].Source })
	for si, sn := range s.snaps {
		id := func(k string) string {
			if i, ok := s.byKey[key(si, k)]; ok && k != "" {
				return s.recs[i].id
			}
			return ""
		}
		for _, b := range sn.Backups {
			b.DeviceID, b.DeviceKey = id(b.DeviceKey), ""
			b.Copies = slices.Clone(b.Copies)
			for i := range b.Copies {
				c := &b.Copies[i]
				c.DeviceID, c.DeviceKey = id(c.DeviceKey), ""
			}
			b.Protect = slices.Clone(b.Protect)
			for i := range b.Protect {
				t := &b.Protect[i]
				t.DeviceID, t.DeviceKey = id(t.DeviceKey), ""
			}
			res.Backups = append(res.Backups, b)
		}
		for _, x := range sn.StorageDays {
			if x.DeviceID, x.DeviceKey = id(x.DeviceKey), ""; x.DeviceID != "" {
				res.StorageDays = append(res.StorageDays, x)
			}
		}
		for _, a := range sn.Storage {
			a.DeviceID, a.DeviceKey, a.Source = id(a.DeviceKey), "", sn.Collector
			res.Storage = append(res.Storage, a)
		}
		for _, u := range sn.Updates {
			u.DeviceID, u.DeviceKey = id(u.DeviceKey), ""
			if u.DeviceID != "" {
				res.Updates = append(res.Updates, u)
			}
		}
		for _, p := range sn.Power {
			p.DeviceID, p.DeviceKey, p.Source = id(p.DeviceKey), "", sn.Collector
			if p.DeviceID != "" {
				p.Outlets = slices.Clone(p.Outlets)
				res.Power = append(res.Power, p)
			}
		}
		for _, u := range sn.Usage {
			u.DeviceID, u.DeviceKey, u.Source = id(u.DeviceKey), "", sn.Collector
			if u.DeviceID != "" && !u.Empty() {
				res.Usage = append(res.Usage, u)
			}
		}
		for _, w := range sn.WiFi {
			w.DeviceID, w.DeviceKey, w.Source = id(w.DeviceKey), "", sn.Collector
			if w.DeviceID == "" {
				continue
			}
			w.Radios = slices.Clone(w.Radios)
			w.Clients = slices.Clone(w.Clients)
			for i := range w.Clients {
				c := &w.Clients[i]
				c.DeviceID, c.DeviceKey = id(c.DeviceKey), ""
			}
			res.WiFi = append(res.WiFi, w)
		}
		for _, p := range sn.PrivateNets {
			p.DeviceID, p.DeviceKey, p.Source = id(p.DeviceKey), "", sn.Collector
			p.Machines = slices.Clone(p.Machines)
			res.PrivateNets = append(res.PrivateNets, p)
		}
		for _, b := range sn.Blockers {
			b.DeviceID, b.DeviceKey, b.Source = id(b.DeviceKey), "", sn.Collector
			res.Blockers = append(res.Blockers, b)
		}
		for _, c := range sn.Clusters {
			c.DeviceID, c.DeviceKey, c.Source = id(c.DeviceKey), "", sn.Collector
			c.Workloads = slices.Clone(c.Workloads)
			for i := range c.Workloads {
				w := &c.Workloads[i]
				w.DeviceID, w.DeviceKey = id(w.DeviceKey), ""
			}
			res.Clusters = append(res.Clusters, c)
		}
		for _, c := range sn.Configs {
			had := c.DeviceKey != ""
			c.DeviceID, c.DeviceKey, c.Source = id(c.DeviceKey), "", sn.Collector
			if c.DeviceID != "" || !had {
				res.Configs = append(res.Configs, c)
			}
		}
	}
	sort.SliceStable(res.Configs, func(i, j int) bool { return res.Configs[i].Key() < res.Configs[j].Key() })
	sort.SliceStable(res.Backups, func(i, j int) bool { return res.Backups[i].Key() < res.Backups[j].Key() })
	sort.SliceStable(res.Storage, func(i, j int) bool { return res.Storage[i].Key() < res.Storage[j].Key() })
	sort.SliceStable(res.Updates, func(i, j int) bool { return res.Updates[i].Key() < res.Updates[j].Key() })
	sort.SliceStable(res.Power, func(i, j int) bool { return res.Power[i].Key() < res.Power[j].Key() })
	sort.SliceStable(res.Usage, func(i, j int) bool { return res.Usage[i].Key() < res.Usage[j].Key() })
	sort.SliceStable(res.WiFi, func(i, j int) bool { return res.WiFi[i].Key() < res.WiFi[j].Key() })
	sort.SliceStable(res.Routes, func(i, j int) bool {
		a, b := res.Routes[i], res.Routes[j]
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		return a.Key() < b.Key()
	})
	sort.Strings(res.HealthRead)
	sort.Strings(res.HealthPartly)
	sort.SliceStable(res.Health, func(i, j int) bool {
		a, b := res.Health[i], res.Health[j]
		if a.DeviceID != b.DeviceID {
			return a.DeviceID < b.DeviceID
		}
		return a.Key() < b.Key()
	})
	sort.SliceStable(res.Services, func(i, j int) bool {
		a, b := res.Services[i], res.Services[j]
		if a.DeviceID != b.DeviceID {
			return a.DeviceID < b.DeviceID
		}
		if a.Port != b.Port {
			return a.Port < b.Port
		}
		return a.Protocol < b.Protocol
	})
	sort.SliceStable(res.Addresses, func(i, j int) bool {
		a, b := res.Addresses[i], res.Addresses[j]
		if a.DeviceID != b.DeviceID {
			return a.DeviceID < b.DeviceID
		}
		return a.IP < b.IP
	})
	for _, id := range s.order {
		res.Devices = append(res.Devices, *s.devs[id])
		list := s.ifaces[id]
		sort.SliceStable(list, func(a, b int) bool {
			x, y := list[a], list[b]
			if x.PortIndex != y.PortIndex {
				if x.PortIndex == 0 || y.PortIndex == 0 {
					return y.PortIndex == 0
				}
				return x.PortIndex < y.PortIndex
			}
			if x.Name != y.Name {
				return x.Name < y.Name
			}
			return x.MAC < y.MAC
		})
		for _, i := range list {
			res.Interfaces = append(res.Interfaces, *i)
		}
	}
	if res.Devices == nil {
		res.Devices = []model.Device{}
	}
	if res.Interfaces == nil {
		res.Interfaces = []model.Interface{}
	}
	if res.Links == nil {
		res.Links = []model.Link{}
	}
}
