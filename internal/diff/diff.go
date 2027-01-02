// Package diff compares one cycle's correlated state with the stored state
// and returns the next stored state plus one event per change (plan §7).
// It is pure: no I/O, no clock (the caller passes Now).
//
// Rules:
//   - Devices keep a stable ID across cycles. A correlated device is matched to
//     a stored one by its last correlate ID, then serial, then (guests) host +
//     guest kind + guest ID, then any shared MAC. What a source reports itself is
//     matched before what others only observe.
//   - A device or link must be missing for GoneAfter consecutive cycles before
//     device_gone / link_down. A cycle in which one of its sources failed does
//     not count as missing, nor does one asked for ahead of schedule (Early).
//   - Status changes reported by a source (VM stopped, AP offline) are events
//     right away: the source said so explicitly.
//   - A Proxmox VM or container its Proxmox source no longer lists is removed
//     (device_removed) after GoneAfter cycles, or at once when another guest
//     has taken its ID (deleted.go, decision 0048). So is a UniFi switch, access
//     point or gateway its controller no longer lists (decision 0128).
//   - Fields listed in ManualFields are never overwritten; manual devices and
//     links are never aged out by discovery.
//   - An observed-only view (a controller's client entry) never overwrites a
//     device that its own API reported.
//   - Clients are "transient" unless an LLDP/LACP link proves they're
//     infrastructure: they get device_new once, but no gone/back and no
//     link events, so ordinary client churn isn't reported as a change.
//   - The first cycle on an empty inventory produces one inventory_baseline
//     event instead of one event per device and link.
package diff

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/exposure"
	"github.com/Bestbow35/rackward/internal/model"
)

// Device is a stored device with its tracking state.
type Device struct {
	model.Device          // ID is the stable ID
	CorrelateID  string   `json:"correlate_id,omitempty"`
	ManualFields []string `json:"manual_fields,omitempty"`
	// ReportedName is the name its source gives it, kept when the user gave it
	// another one (Name, locked in ManualFields: decision 0142).
	ReportedName string `json:"reported_name,omitempty"`
	// ReportedKind is the kind its source gives it, kept when the user chose
	// another one (Kind, locked in ManualFields: decision 0209).
	ReportedKind model.DeviceKind `json:"reported_kind,omitempty"`
	Present      bool             `json:"present"`
	Missing      int              `json:"missing_cycles"`
	// Unlisted: missing from the last list of the system it runs on, which
	// could be trusted: probably deleted, removed after GoneAfter (deleted.go).
	Unlisted  bool      `json:"unlisted,omitempty"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// Renamed: the user gave a discovered device its name.
func (d *Device) Renamed() bool {
	return d.Source != correlate.ManualSource && slices.Contains(d.ManualFields, "name")
}

// SourceName is the name the device's source knows it by, whatever the user
// calls it: what to compare with another system's answer.
func (d *Device) SourceName() string {
	if d.Renamed() {
		return d.ReportedName
	}
	return d.Name
}

// Retyped: the user chose what kind of device a discovered one is.
func (d *Device) Retyped() bool {
	return d.Source != correlate.ManualSource && slices.Contains(d.ManualFields, "kind")
}

// SourceKind is the kind the device's source reports, whatever the user chose:
// what to go by where the kind decides what a source can do with it.
func (d *Device) SourceKind() model.DeviceKind {
	if d.Retyped() {
		return d.ReportedKind
	}
	return d.Kind
}

// Names lists every name a device answers to: the user's, its source's and
// its host name. A rename never breaks what refers to the old name.
func (d *Device) Names() []string {
	var out []string
	for _, n := range []string{d.Name, d.SourceName(), d.Hostname} {
		if n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// Link statuses: the words a device's model.Status uses.
const (
	LinkUp   = string(model.StatusUp)
	LinkDown = string(model.StatusDown)
)

// Link is a stored link with its tracking state.
type Link struct {
	model.Link
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Missing   int       `json:"missing_cycles"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
}

// State is everything the store keeps about the inventory.
type State struct {
	Devices    []Device
	Interfaces []model.Interface // DeviceID = stable device ID
	Addresses  []model.Address
	Links      []Link
	// Services are collectors' port hints (M5), DeviceID = stable ID. Kept like
	// addresses: replaced for devices this cycle fully reports.
	Services []model.Service
	// Removed are deleted guests' MACs (decision 0048).
	Removed []RemovedMAC
	// Health is every device's disks, pools, storage and backups (M7).
	Health []HealthItem
	// Routes are reverse proxies' and tunnels' names (M11), DeviceID = stable
	// ID. A source that answered replaces its routes; one that failed keeps them.
	Routes []model.Route
	// Routers are routers' networks, leases, forwards and VPN peers (M13),
	// DeviceID = stable ID; carried like routes.
	Routers []model.RouterInfo
	// DNS are DNS / DHCP servers' records, leases and state (M15), carried
	// like routers.
	DNS []model.DNSServer
	// Conflicts are open IP conflicts (M16): addresses two or more devices
	// carry, until they've been gone GoneAfter cycles.
	Conflicts []Conflict
	// VirtualIPs are the addresses the user said move between devices, and
	// SubnetVLANs the VLAN they put a subnet on, by CIDR (decision 0208). Read
	// from the store, never written by a cycle.
	VirtualIPs  map[string]bool
	SubnetVLANs map[string]int
	// Exposures are what the internet can reach (M17), with when each
	// appeared; gone ones are kept until GoneAfter cycles without them.
	Exposures []Exposure
	// ExposureSources are the router / proxy / tunnel sources whose exposures
	// are tracked: only theirs raise exposure_new.
	ExposureSources []string
	// Backups are backup systems' jobs, copies and what they should protect
	// (M18), carried per source; BackupStates each protected thing's status.
	Backups      []model.BackupInfo
	BackupStates []BackupState
	// IgnoredBackups are what the user said needs no backup, by backup.Item's
	// Key (decision 0135). Read from the store, never written by a cycle.
	IgnoredBackups map[string]bool
	// CheckIns are the links scripts call when they finish (decision 0157).
	// Read from the store, never written by a cycle.
	CheckIns []model.CheckIn
	// AcceptedExposures are the exposures the user said are meant to be there, by exposure.Item's Key; FineOff the guests
	// and machines that may be off, by device ID (decisions 0141, 0190). Read from the store, never written by a cycle.
	AcceptedExposures map[string]exposure.Accepted
	FineOff           map[string]bool
	// AcceptedHealth are the health items the user said are fine as they are, by HealthSubject (decision 0190). Read from
	// the store, never written by a cycle.
	AcceptedHealth map[string]AcceptedHealth
	// Storage are NAS datasets, shares and volumes with their sizes
	// (decision 0046), carried per source like Backups.
	Storage []model.StorageArea
	// Updates are what systems say about their own updates (M19), carried
	// per source like Backups; Versions what each device, container and app
	// runs, and since when.
	Updates  []model.UpdateInfo
	Versions []VersionState
	// Configs are each device config's latest version (M20).
	Configs []ConfigState
	// Power are UPSes', PDUs', plugs' and servers' readings (M21), carried
	// per source.
	Power []PowerState
	// Usage is what machines use now: processor, memory, since when they run
	// (decision 0156), carried per source like Power.
	Usage []UsageState
	// WiFi are access points' radios and clients (M23), carried per source
	// like Power.
	WiFi []WiFiState
	// Clusters are Kubernetes clusters' apps and what uses what (decision
	// 0139), carried like routes.
	Clusters []ClusterState
	// PrivateNets are private networks over the internet with their machines
	// (decision 0178), carried like Routers.
	PrivateNets []model.PrivateNet
	// Blockers is what CrowdSec blocks (decision 0211), carried like Routers.
	Blockers []model.Blocker
	// ManualWiFi is which access point a device is on, said by hand (decision
	// 0136). Read from the store, never written by a cycle.
	ManualWiFi []ManualWiFi
	// NASPorts holds confirmed LAN assignments by stable NAS ID. Only the user edits them.
	NASPorts map[string][]model.NASPort
	// StorageDays are earlier days' fill levels a source remembers itself
	// (decision 0133): only what this cycle read, for the store to keep.
	StorageDays []model.StorageDay `json:"-"`
	// Suggestions are this cycle's possible unmanaged switches (M8), with
	// stable device IDs. Not diffed: the store keeps the user's decisions.
	Suggestions []correlate.Suggestion
}

// Options for one diff.
type Options struct {
	Now       time.Time
	GoneAfter int             // consecutive missing cycles before *_gone / link_down
	Failed    map[string]bool // collector names that failed this cycle
	// Early: the cycle was asked for ahead of schedule, as an alert does. A
	// device or link it doesn't see isn't counted as missing.
	Early bool
	// BackupMaxAge: a protected thing whose last good copy is older is
	// stale (health.backup_max_age, M18). 0 = 8 days.
	BackupMaxAge time.Duration
	// Fill is how full everything was on the last 30 days, by
	// StorageDay.Key; FullWithin: what will be full within this is a warning
	// (health.full_within, decision 0133). 0 = never. Fill nil: not known this
	// time, so forecasts stay as they were.
	Fill       map[string][]model.StorageDay
	FullWithin time.Duration
}

// Diff returns the next state and the events between prev and the cycle's result.
func Diff(prev *State, res *correlate.Result, o Options) (*State, []model.Event) {
	if prev == nil {
		prev = &State{}
	}
	if o.GoneAfter < 1 {
		o.GoneAfter = 1
	}
	if o.BackupMaxAge <= 0 {
		o.BackupMaxAge = 8 * 24 * time.Hour
	}
	d := &differ{o: o, prev: prev, res: res, mapping: map[string]string{}, claimed: map[string]bool{},
		next: map[string]*Device{}, full: map[string]bool{}}
	before := prev.Removed
	d.devices() // may drop deleted guests' rows from d.prev
	next := &State{}
	// Keep confirmations only while the same NAS occupies this stable ID.
	if len(prev.NASPorts) > 0 {
		next.NASPorts = make(map[string][]model.NASPort)
		for i := range prev.Devices {
			old := &prev.Devices[i]
			if ports := prev.NASPorts[old.ID]; len(ports) > 0 {
				if n := d.next[old.ID]; n != nil && serialKey(n.Serial) == serialKey(old.Serial) {
					next.NASPorts[old.ID] = ports
				}
			}
		}
	}
	d.remember(next, before)
	d.interfaces(next)
	d.links(next)
	d.storageDays(next)
	d.health(next)
	d.routes(next)
	d.routers(next)
	d.dns(next)
	next.Suggestions = d.suggestions()
	for _, id := range sortedKeys(d.next) {
		next.Devices = append(next.Devices, *d.next[id])
	}
	d.storage(next)
	d.updates(next)
	d.power(next)
	d.wifi(next)
	d.usage(next)
	d.clusters(next)
	d.privateNets(next)
	d.blockers(next)
	if len(prev.Devices) == 0 && len(next.Devices) > 0 {
		// The baseline stands for everything found, but an address two
		// devices already share is a problem, not inventory: say so.
		d.events = nil
		d.conflicts(next)
		d.ownBlocked(next)
		d.exposures(next, true)
		d.backups(next, true)
		d.versions(next, true)
		d.configs(next, true)
		return next, append([]model.Event{d.baseline(next)}, d.events...)
	}
	d.conflicts(next)
	d.ownBlocked(next)
	d.exposures(next, false)
	d.backups(next, false)
	d.versions(next, false)
	d.configs(next, false)
	return next, d.events
}

type differ struct {
	o       Options
	prev    *State
	res     *correlate.Result
	mapping map[string]string // correlate ID → stable ID
	claimed map[string]bool   // stable IDs matched this cycle
	next    map[string]*Device
	full    map[string]bool   // stable IDs updated from a self-reported record (interfaces replaced)
	strong  map[string]bool   // stable IDs with an LLDP/LACP link (not transient)
	bonds   map[string]string // stable ID + port → its bond (bondOf)
	isABond map[string]bool   // stable ID + bond (isBond)
	noPort  map[string]bool   // stable ID + interface without a socket (isNoPort)
	down    map[string]bool   // stable ID + port without a link now (stillThere)
	events  []model.Event
	// removedMACs: of the guests deleted this cycle.
	removedMACs []RemovedMAC
	// history: earlier days' fill levels the sources remember, by StorageDay.Key.
	history map[string][]model.StorageDay
}

func (d *differ) emit(e model.Event) {
	e.TS = d.o.Now
	d.events = append(d.events, e)
}

// ok: every source the thing depends on ran without error this cycle.
func (d *differ) ok(sources []string) bool {
	for _, s := range sources {
		if d.o.Failed[s] {
			return false
		}
	}
	return true
}

// --- devices ---

func (d *differ) devices() {
	byID := map[string]*Device{}
	byCID, bySerial, byGuest, byMAC := map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	for i := range d.prev.Devices {
		p := &d.prev.Devices[i]
		byID[p.ID] = p
		if p.CorrelateID != "" {
			byCID[p.CorrelateID] = p.ID
		}
		if s := serialKey(p.Serial); s != "" {
			bySerial[s] = p.ID
		}
		if p.IsGuest() {
			byGuest[guestKey(p.ParentID, p.GuestKind, p.GuestID)] = p.ID
		}
		for _, m := range p.MACs {
			if _, taken := byMAC[m]; !taken {
				byMAC[m] = p.ID
			}
		}
	}

	// Hosts before guests: a guest is matched through its host's stable ID.
	// A host can be a guest itself (the VM that containers run in).
	order := make([]*model.Device, 0, len(d.res.Devices))
	for i := range d.res.Devices {
		order = append(order, &d.res.Devices[i])
	}
	depth := func(c *model.Device) int {
		n := 0
		for ; c != nil && c.IsGuest() && n < 5; c = d.res.Device(c.ParentID) {
			n++
		}
		return n
	}
	// Another device's view of something (a controller's client) comes last: it
	// must not take the stored device of a guest that is listed itself. Not
	// when something runs on it: a guest needs its host's ID.
	hosts := map[string]bool{}
	for _, c := range order {
		hosts[c.ParentID] = true
	}
	rank := func(c *model.Device) int {
		if c.Observed && !c.IsGuest() && !hosts[c.ID] {
			return math.MaxInt
		}
		return depth(c)
	}
	slices.SortStableFunc(order, func(a, b *model.Device) int { return cmp.Compare(rank(a), rank(b)) })

	type decision struct {
		c      *model.Device
		match  string // stored ID, or "" for a new device
		parent string
	}
	var plan []decision
	listers := d.listers()
	replaced := map[string]bool{} // a different guest now has this one's ID
	for _, c := range order {
		parent := ""
		if c.ParentID != "" {
			parent = d.mapping[c.ParentID]
		}
		compatible := func(id string) bool {
			p := byID[id]
			if p == nil || d.claimed[id] || p.Source == correlate.ManualSource && c.Source != correlate.ManualSource {
				return false // one added by hand is only ever itself, also when it has a found one's MAC (decision 0217)
			}
			if !c.Observed && d.listedGuest(p, listers) && otherGuest(p, c) {
				replaced[id] = true
				return false
			}
			return c.Observed || p.IsGuest() == c.IsGuest()
		}
		match := ""
		try := func(id string) {
			if match == "" && id != "" && compatible(id) {
				match = id
			}
		}
		// DSM may have absorbed this client in a previous cycle. Keep the
		// proven cable without treating the controller as a fresh NAS scan.
		if id := d.previousNAS(c, byID[byCID[c.ID]], byID); id != "" {
			d.mapping[c.ID] = id
			continue
		}
		try(byCID[c.ID])
		if id, ok := strings.CutPrefix(c.ID, correlate.ManualSource+"/"); ok {
			try(id) // a manual device is its stable ID (M8)
		}
		try(bySerial[serialKey(c.Serial)])
		if c.IsGuest() && parent != "" {
			try(byGuest[guestKey(parent, c.GuestKind, c.GuestID)])
		}
		for _, m := range c.MACs {
			try(byMAC[m])
		}
		id := match
		if id == "" && d.forgotten(c) {
			continue // a deleted guest an ARP table or client list still names
		}
		if id == "" {
			id = d.newID(c, parent)
			d.next[id] = nil // reserve
		}
		d.mapping[c.ID], d.claimed[id] = id, true
		plan = append(plan, decision{c, match, parent})
	}
	d.computeStrong() // needs the full mapping
	listed := map[string]bool{}
	for _, x := range plan {
		if x.match != "" && !x.c.Observed && x.c.IsGuest() {
			listed[x.match] = true
		}
	}
	gone := map[string]bool{} // guests their system no longer lists
	for i := range d.prev.Devices {
		if p := &d.prev.Devices[i]; !listed[p.ID] && !d.joined(p) && d.listedGuest(p, listers) {
			gone[p.ID] = true
		}
	}
	gear := d.unlistedGear()
	for _, x := range plan {
		if gone[x.match] {
			continue // only another source's view of it: unlisted decides
		}
		if x.match == "" {
			d.add(x.c, x.parent)
		} else {
			d.update(byID[x.match], x.c, x.parent)
		}
	}

	// Not seen this cycle.
	twice := map[string]string{}
	for i := range d.prev.Devices {
		p := d.prev.Devices[i]
		if d.claimed[p.ID] || gone[p.ID] || gear[p.ID] {
			continue
		}
		if d.joined(&p) {
			// It was here twice. Nothing went away, so nothing is said: a container's second entry leaves, a machine's stays as
			// gone, because someone may have given it a place or notes.
			if p.GuestKind != model.GuestContainer {
				p.Present = false
				d.next[p.ID] = &p
			} else {
				twice[p.ID] = "joined"
			}
			continue
		}
		n := p
		if p.Source != "manual" && !d.o.Early && d.ok(p.Sources) && !under(&p, d.res.Unread) {
			n.Missing, n.Unlisted = n.Missing+1, false
			if n.Present && n.Missing >= d.o.GoneAfter {
				n.Present = false
				if !d.transientPrev(&p) {
					d.emit(model.Event{Kind: model.EventDeviceGone, DeviceID: p.ID,
						Summary: fmt.Sprintf("%s gone (not seen for %d cycles)", label(&p.Device), n.Missing),
						Before:  map[string]any{"present": true}, After: map[string]any{"present": false}})
				}
			}
		}
		d.next[p.ID] = &n
	}
	d.unlisted(gone, gear, replaced)
	if len(twice) > 0 {
		d.prev = without(d.prev, twice)
	}
}

// joined: what p was made from is part of another stored device now (decision 0166).
func (d *differ) joined(p *Device) bool {
	id := d.mapping[d.res.Joined[p.CorrelateID]]
	return id != "" && id != p.ID && !d.claimed[p.ID]
}

func (d *differ) add(c *model.Device, parent string) {
	id := d.mapping[c.ID]
	n := &Device{Device: *c, CorrelateID: c.ID, Present: true, FirstSeen: d.o.Now, LastSeen: d.o.Now}
	n.ID, n.Key, n.ParentID, n.ReportedName, n.ReportedKind = id, "", parent, c.Name, c.Kind
	n.AttachedID, n.AttachedIP = d.mapping[c.AttachedID], ""
	d.full[id] = true
	d.next[id] = n
	d.emit(model.Event{Kind: model.EventDeviceNew, DeviceID: id, Summary: "new " + d.describe(n),
		After: map[string]any{"kind": n.Kind, "name": n.Name, "mgmt_ip": n.MgmtIP, "macs": n.MACs}})
}

func (d *differ) update(p *Device, c *model.Device, parent string) {
	n := *p
	n.Present, n.Missing, n.Unlisted, n.LastSeen = true, 0, false, d.o.Now
	observedOnly := c.Observed && !p.Observed
	if observedOnly {
		// Another device's view of it: proves presence, changes nothing else.
		n.Sources = union(p.Sources, c.Sources)
	} else {
		d.full[p.ID] = true
		n.CorrelateID, n.ReportedName, n.ReportedKind = c.ID, c.Name, c.Kind
		apply(&n.Device, c, p.ManualFields)
		if parent != "" && !slices.Contains(p.ManualFields, "parent_device_id") {
			n.ParentID = parent
		}
		// Not found this time: the machine it was plugged into stays.
		if id := d.mapping[c.AttachedID]; id != "" {
			n.AttachedID = id
		}
	}
	d.next[p.ID] = &n

	if !p.Present && !p.Unlisted && !d.transientPrev(p) { // unlisted: nothing said it was gone
		d.emit(model.Event{Kind: model.EventDeviceBack, DeviceID: p.ID, Summary: label(&n.Device) + " is back",
			Before: map[string]any{"present": false}, After: map[string]any{"present": true}})
	}
	if observedOnly {
		return
	}
	if was, is := p.Status, n.Status; was != is && (was == model.StatusUp || was == model.StatusDown) &&
		(is == model.StatusUp || is == model.StatusDown) {
		kind := model.EventDeviceDown
		verb := "is down"
		switch {
		case n.IsGuest() && is == model.StatusDown:
			kind, verb = model.EventGuestStopped, "stopped"
		case n.IsGuest():
			kind, verb = model.EventGuestStarted, "started"
		case is == model.StatusUp:
			kind, verb = model.EventDeviceUp, "is up"
		}
		d.emit(model.Event{Kind: kind, DeviceID: p.ID, Summary: d.describe(&n) + " " + verb,
			Before: map[string]any{"status": was}, After: map[string]any{"status": is}})
	}
	// A virtual address coming or going is what it is for, not a change of the device.
	if p.MgmtIP != "" && n.MgmtIP != "" && p.MgmtIP != n.MgmtIP && !d.prev.VirtualIPs[p.MgmtIP] && !d.prev.VirtualIPs[n.MgmtIP] {
		d.emit(model.Event{Kind: model.EventIPChanged, DeviceID: p.ID,
			Summary: fmt.Sprintf("%s management IP %s → %s", label(&n.Device), p.MgmtIP, n.MgmtIP),
			Before:  map[string]any{"mgmt_ip": p.MgmtIP}, After: map[string]any{"mgmt_ip": n.MgmtIP}})
	}
}

// apply copies discovered fields onto dst, except locked (manual) ones.
func apply(dst *model.Device, src *model.Device, locked []string) {
	set := func(field string, f func()) {
		if !slices.Contains(locked, field) {
			f()
		}
	}
	set("kind", func() { dst.Kind = src.Kind })
	set("name", func() { dst.Name = src.Name })
	set("hostname", func() { dst.Hostname = src.Hostname })
	set("vendor", func() { dst.Vendor = src.Vendor })
	set("model", func() { dst.Model = src.Model })
	set("model_code", func() { dst.ModelCode = src.ModelCode })
	set("serial", func() { dst.Serial = src.Serial })
	set("os", func() { dst.OS = src.OS })
	set("os_version", func() { dst.OSVersion = src.OSVersion })
	set("mgmt_ip", func() { dst.MgmtIP = src.MgmtIP })
	set("chassis_id", func() { dst.ChassisID = src.ChassisID })
	set("macs", func() { dst.MACs = src.MACs })
	set("guest_kind", func() { dst.GuestKind, dst.GuestID = src.GuestKind, src.GuestID })
	set("status", func() { dst.Status = src.Status })
	dst.Image, dst.ImageDigest = src.Image, src.ImageDigest // not lockable: what the container runs (M14)
	dst.HomeLabels = src.HomeLabels                         // not lockable, no event: Home suggestions (M36)
	dst.PortNote = src.PortNote                             // not lockable, no event: why nothing checks it (0125)
	dst.Install = src.Install                               // not lockable, no event: how to update it (0183)
	dst.Observed = src.Observed
	dst.Source = src.Source
	dst.Sources = src.Sources
}

// ManualFieldNames are the device fields a user can lock (column names).
var ManualFieldNames = []string{"kind", "name", "hostname", "vendor", "model", "model_code", "serial",
	"os", "os_version", "mgmt_ip", "chassis_id", "macs", "guest_kind", "status", "parent_device_id"}

func (d *differ) newID(c *model.Device, parent string) string {
	basis := "cid:" + c.ID
	switch {
	case serialKey(c.Serial) != "":
		basis = "sn:" + serialKey(c.Serial)
	case c.IsGuest() && parent != "":
		basis = "guest:" + guestKey(parent, c.GuestKind, c.GuestID)
		if isProxmoxGuest(c) && len(c.MACs) > 0 {
			// The next guest to get this ID is another device: it must not
			// inherit this one's notes (decision 0048).
			basis += "/" + slices.Min(c.MACs)
		}
	case len(c.MACs) > 0:
		basis = "mac:" + slices.Min(c.MACs)
	}
	taken := func(id string) bool {
		if _, ok := d.next[id]; ok {
			return true
		}
		for i := range d.prev.Devices {
			if d.prev.Devices[i].ID == id {
				return true
			}
		}
		return false
	}
	for n := 0; ; n++ {
		b := basis
		if n > 0 {
			b = fmt.Sprintf("%s#%d", basis, n)
		}
		if id := "dev_" + hash(b); !taken(id) {
			return id
		}
	}
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

func serialKey(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

func guestKey(parent string, k model.GuestKind, id string) string {
	return parent + "/" + string(k) + "/" + id
}

// --- transient clients ---

func (d *differ) isTransient(dev *Device) bool {
	return dev != nil && dev.Kind == model.KindClient && dev.Observed && !d.strong[dev.ID]
}

func (d *differ) transientPrev(p *Device) bool { return d.isTransient(p) }

// computeStrong marks devices with an LLDP/LACP link, now or before.
func (d *differ) computeStrong() {
	d.strong = map[string]bool{}
	for _, l := range d.res.Links {
		if l.Source == model.LinkLLDP || l.Source == model.LinkLACP {
			d.strong[d.mapping[l.A.DeviceID]] = true
			d.strong[d.mapping[l.B.DeviceID]] = true
		}
	}
	for _, l := range d.prev.Links {
		if l.Source == model.LinkLLDP || l.Source == model.LinkLACP {
			d.strong[l.A.DeviceID], d.strong[l.B.DeviceID] = true, true
		}
	}
}

// --- interfaces and addresses ---

func (d *differ) interfaces(next *State) {
	prevIf := map[string]*model.Interface{}
	for k := range d.prev.Interfaces {
		if p := &d.prev.Interfaces[k]; p.Name != "" {
			prevIf[p.DeviceID+"/"+p.Name] = p
		}
	}
	for _, i := range d.res.Interfaces {
		if id, ok := d.mapping[i.DeviceID]; ok && d.full[id] {
			i.DeviceID = id
			next.Interfaces = append(next.Interfaces, i)
			// A confirmed address can age out of a switch's MAC table
			// even when the carrier is still up. Do not emit port flaps.
			if p := prevIf[id+"/"+i.Name]; p != nil && i.Name != "" && p.Source != model.SourceNASPort && i.Source != model.SourceNASPort {
				d.port(p, &i)
			}
		}
	}
	for _, i := range d.prev.Interfaces {
		if !d.full[i.DeviceID] {
			next.Interfaces = append(next.Interfaces, i)
		}
	}
	for _, a := range d.res.Addresses {
		if id, ok := d.mapping[a.DeviceID]; ok && d.full[id] {
			a.DeviceID = id
			next.Addresses = append(next.Addresses, a)
		}
	}
	for _, a := range d.prev.Addresses {
		if !d.full[a.DeviceID] {
			next.Addresses = append(next.Addresses, a)
		}
	}
	for _, v := range d.res.Services {
		if id, ok := d.mapping[v.DeviceID]; ok && d.full[id] {
			v.DeviceID = id
			next.Services = append(next.Services, v)
		}
	}
	for _, v := range d.prev.Services {
		if !d.full[v.DeviceID] {
			next.Services = append(next.Services, v)
		}
	}
}

// routes carries the proxies' routes: this cycle's for every source that
// answered, the last ones for a source that failed. No events (decision 0025).
func (d *differ) routes(next *State) {
	for _, r := range d.res.Routes {
		r.DeviceID = d.stable(r.DeviceID)
		next.Routes = append(next.Routes, r)
	}
	next.Routes = carry(next.Routes, d.prev.Routes, func(r *model.Route) string { return r.Source }, d.failedKeeps)
}

// routers carries routers' state (M13) the way routes are carried: this
// cycle's for every source that answered, the last one for a source that
// failed. No events: a gateway's state is a health item (decision 0028).
func (d *differ) routers(next *State) {
	for _, r := range d.res.Routers {
		r.DeviceID = d.stable(r.DeviceID)
		next.Routers = append(next.Routers, r)
	}
	next.Routers = carry(next.Routers, d.prev.Routers, func(r *model.RouterInfo) string { return r.Source }, d.failedKeeps)
}

// dns carries DNS / DHCP servers' state (M15) like routers': this cycle's for
// every source that answered, the last one for a source that failed. No
// events: blocking and daemon state are health items (decision 0030).
func (d *differ) dns(next *State) {
	for _, x := range d.res.DNS {
		x.DeviceID = d.stable(x.DeviceID)
		next.DNS = append(next.DNS, x)
	}
	next.DNS = carry(next.DNS, d.prev.DNS, func(x *model.DNSServer) string { return x.Source }, d.failedKeeps)
}

// port emits port_up / port_down / port_speed when a physical port of an
// infrastructure device changed between two reads (decision 0021). Guests'
// and clients' NICs are left out: their state follows the guest or client.
func (d *differ) port(p, c *model.Interface) {
	dev := d.next[c.DeviceID]
	if dev == nil || dev.IsGuest() || dev.Kind == model.KindClient || !c.Kind.IsPhysical() {
		return
	}
	name := label(&dev.Device)
	port := c.Display()
	ev := model.Event{DeviceID: c.DeviceID, Subject: "port:" + c.DeviceID + "/" + c.Name,
		Before: map[string]any{"oper_up": p.OperUp, "speed_mbps": p.SpeedMbps},
		After:  map[string]any{"oper_up": c.OperUp, "speed_mbps": c.SpeedMbps, "port": c.Name}}
	switch {
	case !p.OperUp && c.OperUp:
		ev.Kind, ev.Summary = model.EventPortUp, fmt.Sprintf("port up: %s %s%s", name, port, speedText(c.SpeedMbps))
	case p.OperUp && !c.OperUp:
		ev.Kind, ev.Summary = model.EventPortDown, fmt.Sprintf("port down: %s %s", name, port)
	case c.OperUp && p.SpeedMbps > 0 && c.SpeedMbps > 0 && p.SpeedMbps != c.SpeedMbps:
		ev.Kind = model.EventPortSpeed
		ev.Summary = fmt.Sprintf("port speed changed: %s %s %s → %s", name, port, speedName(p.SpeedMbps), speedName(c.SpeedMbps))
	default:
		return
	}
	d.emit(ev)
}

func speedText(mbps int) string {
	if mbps <= 0 {
		return ""
	}
	return " at " + speedName(mbps)
}

func speedName(mbps int) string {
	if mbps >= 1000 && mbps%1000 == 0 {
		return fmt.Sprintf("%d Gbps", mbps/1000)
	}
	if mbps >= 1000 {
		return fmt.Sprintf("%.1f Gbps", float64(mbps)/1000)
	}
	return fmt.Sprintf("%d Mbps", mbps)
}

// --- links ---

// LinkID is a link's stable ID: a hash of its two ends, order-independent.
func LinkID(a, b model.Endpoint) string {
	x, y := a.DeviceID+"|"+a.Interface, b.DeviceID+"|"+b.Interface
	if y < x {
		x, y = y, x
	}
	return "lnk_" + hash(x+"↔"+y)
}

func (d *differ) links(next *State) {
	prev := map[string]*Link{}
	for i := range d.prev.Links {
		prev[d.prev.Links[i].ID] = &d.prev.Links[i]
	}
	seen := map[string]bool{}
	consumed := map[string]bool{}
	var out []Link

	for _, l := range d.res.Links {
		a, okA := d.mapping[l.A.DeviceID]
		b, okB := d.mapping[l.B.DeviceID]
		if !okA || !okB || d.next[a] == nil || d.next[b] == nil {
			continue
		}
		l.A.DeviceID, l.B.DeviceID = a, b
		id := LinkID(l.A, l.B)
		if seen[id] {
			continue
		}
		seen[id] = true
		transient := d.isTransient(d.next[a]) || d.isTransient(d.next[b])
		if p, ok := prev[id]; ok && p.Source != model.LinkManual {
			n := *p
			n.Link, n.Status, n.Missing, n.LastSeen = l, LinkUp, 0, d.o.Now
			if p.Status == LinkDown && !transient {
				d.emit(model.Event{Kind: model.EventLinkUp, DeviceID: a, LinkID: id,
					Summary: d.linkLabel(&n.Link) + " is back up", Before: map[string]any{"status": LinkDown},
					After: map[string]any{"status": LinkUp}})
			}
			out = append(out, n)
			continue
		} else if ok {
			out = append(out, *p) // manual link: discovery never touches it
			continue
		}
		n := Link{Link: l, ID: id, Status: LinkUp, FirstSeen: d.o.Now, LastSeen: d.o.Now}
		// The same cable reported more or less precisely (e.g. the far port is
		// unknown while the collector that names it is failing): not a change.
		if p := d.sameCable(n.Link, seen, consumed); p != nil {
			consumed[p.ID] = true
			// A complete MAC-table reading supersedes an earlier guess.
			// In particular a cleared or ambiguous jack must stay unnamed.
			freshFDB := n.Source == model.LinkFDB && p.Source == model.LinkFDB && d.full[a] && d.full[b] && d.ok(p.Sources)
			if lessSpecific(n.Link, p.Link) && !freshFDB && !d.isNoPort(p.A) && !d.isNoPort(p.B) || d.stillThere(p, n.Link) {
				k := *p
				k.Status, k.Missing, k.LastSeen = LinkUp, 0, d.o.Now
				seen[p.ID] = true
				out = append(out, k)
				continue
			}
			n.FirstSeen = p.FirstSeen
			out = append(out, n)
			if p.Status == LinkDown && !transient {
				d.emit(model.Event{Kind: model.EventLinkUp, DeviceID: a, LinkID: id,
					Summary: d.linkLabel(&n.Link) + " is back up", After: linkJSON(&n.Link)})
			}
			continue
		}
		// An address went to another port of the same aggregate, which no cable did (issue 93).
		if p := d.sameTrunk(n.Link, seen, consumed); p != nil {
			consumed[p.ID] = true
			n.FirstSeen = p.FirstSeen
			out = append(out, n)
			continue
		}
		out = append(out, n)
		// Moved: an up link that is gone this cycle shared one exact port with this one.
		var moved *Link
		for _, p := range d.prev.Links {
			if seen[p.ID] || consumed[p.ID] || p.Source == model.LinkManual || d.inResult(p.ID) {
				continue
			}
			if sharesPort(p.Link, n.Link) {
				consumed[p.ID] = true
				if p.Status == LinkUp && moved == nil {
					pp := p
					moved = &pp
				}
			}
		}
		switch {
		case transient:
		case moved != nil:
			d.emit(model.Event{Kind: model.EventLinkMoved, DeviceID: a, LinkID: id,
				Summary: fmt.Sprintf("link moved: %s → %s", d.linkLabel(&moved.Link), d.linkLabel(&n.Link)),
				Before:  linkJSON(&moved.Link), After: linkJSON(&n.Link)})
		default:
			d.emit(model.Event{Kind: model.EventLinkUp, DeviceID: a, LinkID: id,
				Summary: "new link " + d.linkLabel(&n.Link), After: linkJSON(&n.Link)})
		}
	}

	shared := map[string]string{} // port + device → evidence
	for _, e := range d.res.SharedPorts {
		shared[d.mapping[e.Port.DeviceID]+"|"+e.Port.Interface+"|"+d.mapping[e.DeviceID]] = e.Evidence
	}
	var manual []model.Link
	for _, p := range d.prev.Links {
		if p.Source == model.LinkManual {
			manual = append(manual, p.Link)
		}
	}
	noPort := map[string]bool{}
	for _, e := range d.res.NoSuchPorts {
		noPort[d.mapping[e.DeviceID]+"|"+e.Interface] = true
	}
	onWiFi := map[string]bool{} // near end + device
	for _, w := range d.res.WiFiBehind {
		onWiFi[d.mapping[w.From.DeviceID]+"|"+w.From.Interface+"|"+d.mapping[w.DeviceID]] = true
	}
	now := out
	for _, p := range d.prev.Links {
		if seen[p.ID] || consumed[p.ID] {
			continue
		}
		if p.Source != model.LinkManual && slices.ContainsFunc(manual, func(m model.Link) bool { return sharesPort(m, p.Link) }) {
			continue // a cable added by hand took its port: replaced, not down (M8)
		}
		if p.Source == model.LinkFDB && (noPort[p.A.DeviceID+"|"+p.A.Interface] || noPort[p.B.DeviceID+"|"+p.B.Interface]) {
			continue // drawn to a port its device doesn't have: never was a cable, so not down (issue 7)
		}
		if p.Source == model.LinkFDB && (onWiFi[p.A.DeviceID+"|"+p.A.Interface+"|"+p.B.DeviceID] || onWiFi[p.B.DeviceID+"|"+p.B.Interface+"|"+p.A.DeviceID]) {
			continue // drawn to a device on Wi-Fi: never was a cable either
		}
		if p.Source != model.LinkManual && slices.ContainsFunc(now, func(l Link) bool { return d.twice(p.Link, l.Link) }) {
			continue // that cable is there, by its ports: it was there twice, so not down (issue 59)
		}
		n := p
		ev := cmp.Or(shared[p.A.DeviceID+"|"+p.A.Interface+"|"+p.B.DeviceID], shared[p.B.DeviceID+"|"+p.B.Interface+"|"+p.A.DeviceID])
		if p.Source != model.LinkFDB {
			ev = ""
		}
		if ev != "" || d.quiet(p.Link, now) {
			n.Status, n.Missing, n.LastSeen = LinkUp, 0, d.o.Now
			if ev != "" { // on its port still, with devices that are cabled to it by hand
				n.Evidence = []string{ev}
			}
			if p.Status == LinkDown && !d.isTransient(d.next[p.A.DeviceID]) && !d.isTransient(d.next[p.B.DeviceID]) {
				d.emit(model.Event{Kind: model.EventLinkUp, DeviceID: p.A.DeviceID, LinkID: p.ID,
					Summary: d.linkLabel(&p.Link) + " is back up", Before: map[string]any{"status": LinkDown},
					After: map[string]any{"status": LinkUp}})
			}
			out = append(out, n)
			continue
		}
		if p.Source != model.LinkManual && !d.o.Early && d.ok(p.Sources) {
			n.Missing++
			if n.Status == LinkUp && n.Missing >= d.o.GoneAfter {
				if d.isTransient(d.next[p.A.DeviceID]) || d.isTransient(d.next[p.B.DeviceID]) || d.agedNASLink(next, p.Link) {
					continue // stale client evidence, not a physical outage
				}
				n.Status = LinkDown
				if d.isUnlisted(p.A.DeviceID) || d.isUnlisted(p.B.DeviceID) {
					out = append(out, n) // its device was deleted: not an outage
					continue
				}
				d.emit(model.Event{Kind: model.EventLinkDown, DeviceID: p.A.DeviceID, LinkID: p.ID,
					Summary: fmt.Sprintf("%s down (not seen for %d cycles)", d.linkLabel(&p.Link), n.Missing),
					Before:  map[string]any{"status": LinkUp}, After: map[string]any{"status": LinkDown}})
			}
		}
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	next.Links = out
}

func (d *differ) isUnlisted(id string) bool { return d.next[id] != nil && d.next[id].Unlisted }

func (d *differ) inResult(id string) bool {
	for _, l := range d.res.Links {
		a, b := l.A, l.B
		a.DeviceID, b.DeviceID = d.mapping[a.DeviceID], d.mapping[b.DeviceID]
		if LinkID(a, b) == id {
			return true
		}
	}
	return false
}

// sameCable finds a stored link (not in this cycle's result) that is l reported
// more or less precisely: they share a named port and reach the same device at the
// other end, where one of the two far ports is unknown, or an end is named by its
// port in one and by the bond that port is in in the other. One that names the same
// port goes before one that is only on the same bond.
func (d *differ) sameCable(l model.Link, seen, consumed map[string]bool) *Link {
	var onBond *Link
	for i := range d.prev.Links {
		p := &d.prev.Links[i]
		if seen[p.ID] || consumed[p.ID] || p.Source == model.LinkManual || d.inResult(p.ID) {
			continue
		}
		for _, pair := range [][2]model.Endpoint{{p.A, p.B}, {p.B, p.A}} {
			for _, mine := range [][2]model.Endpoint{{l.A, l.B}, {l.B, l.A}} {
				if pair[0].Interface != "" && d.samePort(pair[0], mine[0]) && pair[1].DeviceID == mine[1].DeviceID &&
					(pair[1].Interface == "" || mine[1].Interface == "" || d.samePort(pair[1], mine[1])) {
					if sharesPort(p.Link, l) {
						return p
					}
					if onBond == nil {
						onBond = p
					}
				}
			}
		}
	}
	return onBond
}

// twice: p is l's cable once more. Normally both name the same physical
// port and at the other end one names a port and the other its bond.
func (d *differ) twice(p, l model.Link) bool {
	// A UniFi observation of the whole Synology bond already includes every
	// member. Keeping a quiet MAC-table entry would count its speed twice.
	if p.Source == model.LinkFDB && l.Source == model.LinkFDB && d.isBond(l.A) && d.isBond(l.B) {
		a, b := d.next[l.A.DeviceID], d.next[l.B.DeviceID]
		return (a.Source == "unifi" && b.Source == "synology" || b.Source == "unifi" && a.Source == "synology") &&
			d.besideInBond(p, l)
	}
	for _, x := range [][2]model.Endpoint{{p.A, p.B}, {p.B, p.A}} {
		for _, y := range [][2]model.Endpoint{{l.A, l.B}, {l.B, l.A}} {
			if x[0].Interface != "" && x[0].DeviceID == y[0].DeviceID && x[0].Interface == y[0].Interface && !d.isBond(x[0]) &&
				x[1].Interface != y[1].Interface && d.samePort(x[1], y[1]) {
				return true
			}
		}
	}
	return false
}

// samePort: both ends name one port, or one names it and the other the bond it is in.
func (d *differ) samePort(x, y model.Endpoint) bool {
	return x.DeviceID == y.DeviceID && (x.Interface == y.Interface || d.bondOf(x) == y.Interface || d.bondOf(y) == x.Interface)
}

// bondOf is the bond a link's port is in: as the link says, else as it is now. "-" without one.
func (d *differ) bondOf(e model.Endpoint) string {
	if e.Bond != "" {
		return e.Bond
	}
	d.readInterfaces()
	return cmp.Or(d.bonds[e.DeviceID+"|"+e.Interface], "-")
}

// isBond: the end is a bond itself, not a port.
func (d *differ) isBond(e model.Endpoint) bool {
	d.readInterfaces()
	return d.isABond[e.DeviceID+"|"+e.Interface]
}

// stillThere: l only names the bond where p names the port in it. Which port it is was
// worked out before, from what went through the cable, and holds for as long as the
// cable is up: that it can't be told in one cycle doesn't make it unknown.
func (d *differ) stillThere(p *Link, l model.Link) bool {
	if p.Source != model.LinkLLDP || p.Status != LinkUp || p.Missing > 0 {
		return false
	}
	for _, x := range [][2]model.Endpoint{{p.A, p.B}, {p.B, p.A}} {
		for _, y := range [][2]model.Endpoint{{l.A, l.B}, {l.B, l.A}} {
			if x[0].DeviceID == y[0].DeviceID && d.isBond(y[0]) && d.bondOf(x[0]) == y[0].Interface && !d.down[x[0].DeviceID+"|"+x[0].Interface] &&
				x[1].DeviceID == y[1].DeviceID && x[1].Interface == y[1].Interface {
				return true
			}
		}
	}
	return false
}

// trunk is the bond an end is on now: the bond itself, or the one its port is in. "" without one.
func (d *differ) trunk(e model.Endpoint) string {
	if d.isBond(e) {
		return e.Interface
	}
	return d.bonds[e.DeviceID+"|"+e.Interface]
}

// besideInBond: p is a cable in a port that is up and in a bond, and l one in the same
// bond that leads to the same place. A switch can learn an address on any port of a bond,
// so in its MAC table such cables stand for each other (issue 93).
func (d *differ) besideInBond(p, l model.Link) bool {
	for _, x := range [][2]model.Endpoint{{p.A, p.B}, {p.B, p.A}} {
		t := d.trunk(x[0])
		if t == "" || d.isBond(x[0]) || d.down[x[0].DeviceID+"|"+x[0].Interface] {
			continue
		}
		for _, y := range [][2]model.Endpoint{{l.A, l.B}, {l.B, l.A}} {
			if x[0].DeviceID != y[0].DeviceID || d.trunk(y[0]) != t || x[1].DeviceID != y[1].DeviceID {
				continue
			}
			if x[1].Interface == "" || y[1].Interface == "" || x[1].Interface == y[1].Interface ||
				d.trunk(x[1]) != "" && d.trunk(x[1]) == d.trunk(y[1]) {
				return true
			}
		}
	}
	return false
}

// sameTrunk finds the stored cable that l, known only from a MAC table, stands for: one
// in another port of the same bond, that no link of this cycle names.
func (d *differ) sameTrunk(l model.Link, seen, consumed map[string]bool) *Link {
	if l.Source != model.LinkFDB {
		return nil
	}
	for i := range d.prev.Links {
		p := &d.prev.Links[i]
		if seen[p.ID] || consumed[p.ID] || p.Source != model.LinkFDB || p.Status != LinkUp || d.inResult(p.ID) {
			continue
		}
		if d.besideInBond(p.Link, l) && !d.bondPortTaken(p.Link, d.foundLinks()) {
			return p
		}
	}
	return nil
}

// quiet: p, known only from a MAC table, isn't in it this cycle, but its port is up and
// in the same bond as another cable to the same place. An address moved, not a cable.
func (d *differ) quiet(p model.Link, now []Link) bool {
	if p.Source != model.LinkFDB {
		return false
	}
	links := make([]model.Link, 0, len(now))
	for _, l := range now {
		if l.Status == LinkUp && l.LastSeen.Equal(d.o.Now) {
			links = append(links, l.Link)
		}
	}
	return slices.ContainsFunc(links, func(l model.Link) bool { return d.besideInBond(p, l) }) && !d.bondPortTaken(p, links)
}

// bondPortTaken: one of links is in the port that p names in a bond.
func (d *differ) bondPortTaken(p model.Link, links []model.Link) bool {
	for _, e := range []model.Endpoint{p.A, p.B} {
		if e.Interface != "" && !d.isBond(e) && slices.ContainsFunc(links, func(l model.Link) bool {
			return l.A.DeviceID == e.DeviceID && l.A.Interface == e.Interface || l.B.DeviceID == e.DeviceID && l.B.Interface == e.Interface
		}) {
			return true
		}
	}
	return false
}

// foundLinks are this cycle's links, by stable device ID.
func (d *differ) foundLinks() []model.Link {
	out := make([]model.Link, 0, len(d.res.Links))
	for _, l := range d.res.Links {
		l.A.DeviceID, l.B.DeviceID = d.mapping[l.A.DeviceID], d.mapping[l.B.DeviceID]
		out = append(out, l)
	}
	return out
}

// isNoPort: the end is an interface its device has, but that has no socket.
func (d *differ) isNoPort(e model.Endpoint) bool {
	d.readInterfaces()
	return d.noPort[e.DeviceID+"|"+e.Interface]
}

func (d *differ) readInterfaces() {
	if d.bonds != nil {
		return
	}
	d.bonds, d.isABond, d.noPort, d.down = map[string]string{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, i := range d.res.Interfaces {
		dev := d.mapping[i.DeviceID]
		d.down[dev+"|"+i.Name] = !i.OperUp
		if i.Name != "" && i.BondParent != "" {
			d.bonds[dev+"|"+i.Name] = i.BondParent
			d.isABond[dev+"|"+i.BondParent] = true
		}
		switch i.Kind {
		case model.IfBond:
			d.isABond[dev+"|"+i.Name] = true
		case model.IfVirtual:
			d.noPort[dev+"|"+i.Name] = true
		}
	}
}

// lessSpecific: l names fewer ports than p.
func lessSpecific(l, p model.Link) bool {
	n := func(x model.Link) int {
		c := 0
		if x.A.Interface != "" {
			c++
		}
		if x.B.Interface != "" {
			c++
		}
		return c
	}
	return n(l) < n(p)
}

// sharesPort: both links use the same named port on the same device.
func sharesPort(x, y model.Link) bool {
	for _, e := range []model.Endpoint{x.A, x.B} {
		if e.Interface == "" {
			continue
		}
		for _, f := range []model.Endpoint{y.A, y.B} {
			if e.DeviceID == f.DeviceID && e.Interface == f.Interface {
				return true
			}
		}
	}
	return false
}

func linkJSON(l *model.Link) map[string]any {
	return map[string]any{
		"a":      map[string]string{"device_id": l.A.DeviceID, "interface": l.A.Interface},
		"b":      map[string]string{"device_id": l.B.DeviceID, "interface": l.B.Interface},
		"source": l.Source, "confidence": l.Confidence,
	}
}

// suggestions maps the result's suggestions to stable IDs.
func (d *differ) suggestions() []correlate.Suggestion {
	var out []correlate.Suggestion
	for _, sg := range d.res.Suggestions {
		id, ok := d.mapping[sg.DeviceID]
		if !ok || d.next[id] == nil {
			continue
		}
		sg.DeviceID = id
		var devs []string
		for _, x := range sg.Devices {
			if m, ok := d.mapping[x]; ok && d.next[m] != nil {
				devs = append(devs, m)
			}
		}
		sg.Devices = devs
		out = append(out, sg)
	}
	return out
}

// ManualInput builds correlate's manual input from the stored state: the
// devices, ports and links the user added, and every device's last
// correlate ID (how a manual link's discovered end is found again).
func ManualInput(st *State) *correlate.Manual {
	m := &correlate.Manual{CorrelateIDs: map[string]string{}}
	if st == nil {
		return m
	}
	manualDev := map[string]bool{}
	for _, dv := range st.Devices {
		if dv.Source == correlate.ManualSource {
			manualDev[dv.ID] = true
			x := dv.Device
			m.Devices = append(m.Devices, x)
		} else if dv.CorrelateID != "" {
			m.CorrelateIDs[dv.ID] = dv.CorrelateID
			if ports := st.NASPorts[dv.ID]; len(ports) > 0 && dv.SourceKind() == model.KindNAS && dv.Source == "synology" && correlate.SerialKey(dv.Serial) != "" {
				if m.NASPorts == nil {
					m.NASPorts = make(map[string]correlate.NASPorts)
				}
				m.NASPorts[dv.CorrelateID] = correlate.NASPorts{Serial: dv.Serial, Ports: ports}
			}
		}
	}
	for _, i := range st.Interfaces {
		if manualDev[i.DeviceID] {
			m.Interfaces = append(m.Interfaces, i)
		}
	}
	for _, l := range st.Links {
		if l.Source == model.LinkManual {
			m.Links = append(m.Links, l.Link)
		}
	}
	return m
}

// --- labels ---

func label(d *model.Device) string {
	switch {
	case d.Name != "":
		return d.Name
	case d.Hostname != "":
		return d.Hostname
	case len(d.MACs) > 0:
		return d.MACs[0]
	}
	return d.ID
}

func (d *differ) describe(n *Device) string {
	if n.IsGuest() {
		host := "?"
		if h := d.next[n.ParentID]; h != nil {
			host = label(&h.Device)
		} else {
			for i := range d.prev.Devices {
				if d.prev.Devices[i].ID == n.ParentID {
					host = label(&d.prev.Devices[i].Device)
				}
			}
		}
		return fmt.Sprintf("%s %s (%s on %s)", n.GuestKind, label(&n.Device), n.GuestID, host)
	}
	return fmt.Sprintf("%s %s", n.Kind, label(&n.Device))
}

func (d *differ) linkLabel(l *model.Link) string {
	end := func(e model.Endpoint) string {
		name := e.DeviceID
		if n := d.next[e.DeviceID]; n != nil {
			name = label(&n.Device)
		}
		p := e.Interface
		if p == "" {
			p = "?"
		}
		return name + " " + p
	}
	return fmt.Sprintf("%s ↔ %s (%s)", end(l.A), end(l.B), l.Source)
}

func (d *differ) baseline(next *State) model.Event {
	counts := map[string]int{}
	for _, dev := range next.Devices {
		switch {
		case dev.IsGuest():
			counts["guests"]++
		case dev.Kind == model.KindClient:
			counts["clients"]++
		default:
			counts["infrastructure"]++
		}
	}
	counts["links"] = len(next.Links)
	return model.Event{TS: d.o.Now, Kind: model.EventBaseline,
		Summary: fmt.Sprintf("inventory baseline: %d infrastructure devices, %d clients, %d guests, %d links",
			counts["infrastructure"], counts["clients"], counts["guests"], counts["links"]),
		After: map[string]any{"counts": counts}}
}

func union(a, b []string) []string {
	out := append([]string(nil), a...)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
