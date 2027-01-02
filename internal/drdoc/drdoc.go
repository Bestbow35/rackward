// Package drdoc builds the disaster-recovery document (M22, decision 0037)
// from what Rackward knows: dependencies (boot order, blast radius), power
// feeds, racks, management controllers, configs and backups kept, and the
// user's notes, runbooks and credentials locations. It never holds a secret:
// credentials are listed by where they're kept. The document is Markdown;
// PDF renders that Markdown.
package drdoc

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/alert"
	"github.com/Bestbow35/rackward/internal/backup"
	"github.com/Bestbow35/rackward/internal/collector/proxmox"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/notes"
	"github.com/Bestbow35/rackward/internal/store"
)

// Title of the document.
const Title = "Disaster recovery plan"

// Source is what the document is built from (the store).
type Source interface {
	LoadState(ctx context.Context) (*diff.State, error)
	Services(ctx context.Context) ([]store.Service, error)
	LoadMedia(ctx context.Context) (*store.MediaState, error)
	PowerFeeds(ctx context.Context) ([]store.PowerFeed, error)
	BMCs(ctx context.Context) ([]store.BMC, error)
	Racks(ctx context.Context) ([]store.Rack, error)
	Rooms(ctx context.Context) ([]store.HomeRoom, error)
	NoteList(ctx context.Context, q store.NoteQuery) ([]store.Note, error)
	CredentialRefs(ctx context.Context) ([]store.CredentialRef, error)
}

// Options for Load.
type Options struct {
	Now          time.Time
	Version      string        // Rackward's version, for the header
	BackupMaxAge time.Duration // health.backup_max_age (0 = 8 days)
}

// Input is everything the document is built from.
type Input struct {
	Options
	State    *diff.State
	Services []store.Service
	Media    *store.MediaState
	Feeds    []store.PowerFeed
	BMCs     []store.BMC
	Racks    []store.Rack
	Rooms    []store.HomeRoom
	Notes    []store.Note
	Creds    []store.CredentialRef
}

// Load reads the input from the store.
func Load(ctx context.Context, src Source, o Options) (*Input, error) {
	in := &Input{Options: o}
	var err error
	if in.State, err = src.LoadState(ctx); err != nil {
		return nil, err
	}
	if in.Services, err = src.Services(ctx); err != nil {
		return nil, err
	}
	if in.Media, err = src.LoadMedia(ctx); err != nil {
		return nil, err
	}
	if in.Feeds, err = src.PowerFeeds(ctx); err != nil {
		return nil, err
	}
	if in.BMCs, err = src.BMCs(ctx); err != nil {
		return nil, err
	}
	if in.Racks, err = src.Racks(ctx); err != nil {
		return nil, err
	}
	if in.Rooms, err = src.Rooms(ctx); err != nil {
		return nil, err
	}
	if in.Notes, err = src.NoteList(ctx, store.NoteQuery{}); err != nil {
		return nil, err
	}
	if in.Creds, err = src.CredentialRefs(ctx); err != nil {
		return nil, err
	}
	return in, nil
}

// Gap is something the document can't say yet.
type Gap struct {
	Kind     string `json:"kind"` // credentials | runbook | backup
	DeviceID string `json:"device_id,omitempty"`
	Name     string `json:"name"`
	Text     string `json:"text"`
}

// Doc is the built document.
type Doc struct {
	Title       string    `json:"title"`
	Markdown    string    `json:"markdown"`
	Gaps        []Gap     `json:"gaps"`
	Devices     int       `json:"devices"`  // infrastructure in the document
	Guests      int       `json:"guests"`   //
	Services    int       `json:"services"` //
	Documented  int       `json:"documented"`
	GeneratedAt time.Time `json:"generated_at"`
}

// Boot order tiers.
const (
	tierPower = iota
	tierNetwork
	tierStorage
	tierServers
	tierOther
)

var tierTitle = [...]string{"Power", "Network", "Storage", "Servers", "Other devices"}
var tierWhy = [...]string{
	"Bring power back first: UPSes and PDUs, so everything after them has a protected supply.",
	"Then the network, from the router outward, so every device after it can be reached.",
	"Then storage, so servers that keep their disks or backups on it find them.",
	"Then servers. Their guests follow in the order the hosts start them.",
	"Anything else you documented.",
}

// entry is a device in the document.
type entry struct {
	d     *diff.Device
	tier  int
	hops  int
	notes []store.Note // its own and its services' (runbooks first)
}

type builder struct {
	in      *Input
	g       *alert.Graph
	dev     map[string]*diff.Device
	guests  map[string][]*diff.Device
	svcsOf  map[string][]store.Service
	notesOf map[string][]store.Note // subject → notes
	creds   map[string]string       // subject → location
	bmcOf   map[string]string       // host device → controller device
	rackOf  map[string]string       // device → "rack · U5"
	roomOf  map[string]string       // device → "Living room · TV stand"
	feeds   map[string][]store.PowerFeed
	power   map[string]*diff.PowerState // device → its UPS / PDU / plug reading
	configs map[string][]diff.ConfigState
	backups map[string]backup.Item
	hosted  map[string][]backup.Item // host → its protected data that isn't a device (datasets…)
	boot    map[string]bootInfo
	md      strings.Builder
	gaps    []Gap
}

// Build writes the document.
func Build(in *Input) *Doc {
	if in.Now.IsZero() {
		in.Now = time.Now()
	}
	if in.State == nil {
		in.State = &diff.State{}
	}
	if in.BackupMaxAge <= 0 {
		in.BackupMaxAge = 8 * 24 * time.Hour
	}
	b := &builder{in: in, dev: map[string]*diff.Device{}, guests: map[string][]*diff.Device{},
		svcsOf: map[string][]store.Service{}, notesOf: map[string][]store.Note{}, creds: map[string]string{},
		bmcOf: map[string]string{}, rackOf: map[string]string{}, roomOf: map[string]string{}, feeds: map[string][]store.PowerFeed{},
		power: map[string]*diff.PowerState{}, configs: map[string][]diff.ConfigState{}, backups: map[string]backup.Item{},
		hosted: map[string][]backup.Item{}, boot: map[string]bootInfo{}}
	b.index()
	doc := &Doc{Title: Title, GeneratedAt: in.Now, Gaps: []Gap{}}
	entries := b.entries()
	b.write(doc, entries)
	doc.Markdown = b.md.String()
	doc.Gaps = append(doc.Gaps, b.gaps...)
	return doc
}

func (b *builder) index() {
	st := b.in.State
	b.g = alert.NewGraph(st, b.in.Services, b.in.Media, b.in.Now)
	var rows [][2]string
	for _, f := range b.in.Feeds {
		if f.DeviceID != "" {
			rows = append(rows, [2]string{f.Feed, f.DeviceID})
			b.feeds[f.DeviceID] = append(b.feeds[f.DeviceID], f)
		}
	}
	b.g.SetPower(alert.PowerFeeders(rows))
	for i := range st.Devices {
		d := &st.Devices[i]
		b.dev[d.ID] = d
	}
	for i := range st.Devices {
		d := &st.Devices[i]
		if d.IsGuest() && d.ParentID != "" && d.Present {
			b.guests[d.ParentID] = append(b.guests[d.ParentID], d)
		}
	}
	for _, v := range b.in.Services {
		if v.DeviceID != "" {
			b.svcsOf[v.DeviceID] = append(b.svcsOf[v.DeviceID], v)
		}
	}
	for _, n := range b.in.Notes {
		b.notesOf[n.Subject] = append(b.notesOf[n.Subject], n)
	}
	for _, list := range b.notesOf {
		sort.SliceStable(list, func(i, j int) bool {
			if (list[i].Kind == store.NoteKindRunbook) != (list[j].Kind == store.NoteKindRunbook) {
				return list[i].Kind == store.NoteKindRunbook
			}
			return strings.ToLower(list[i].Title) < strings.ToLower(list[j].Title)
		})
	}
	for _, c := range b.in.Creds {
		b.creds[c.Subject] = c.Location
	}
	for _, m := range b.in.BMCs {
		if m.HostDeviceID != "" {
			b.bmcOf[m.HostDeviceID] = m.DeviceID
		}
	}
	for _, r := range b.in.Racks {
		for _, it := range r.Items {
			if it.DeviceID == "" {
				continue
			}
			b.rackOf[it.DeviceID] = r.Name + " · " + r.Where(it)
		}
	}
	for _, r := range b.in.Rooms {
		for _, it := range r.Items {
			if it.DeviceID != "" {
				b.roomOf[it.DeviceID] = r.Where(it)
			}
		}
	}
	for i := range st.Power {
		p := &st.Power[i]
		if p.DeviceID != "" && p.Kind != model.PowerServer {
			if _, ok := b.power[p.DeviceID]; !ok {
				b.power[p.DeviceID] = p
			}
		}
	}
	for _, c := range st.Configs {
		b.configs[c.DeviceID] = append(b.configs[c.DeviceID], c)
		if bi, ok := parseBoot(c.Content); ok || c.Name == proxmox.ConfigVM || c.Name == proxmox.ConfigLXC {
			b.boot[c.DeviceID] = bi
		}
	}
	firstSeen := func(_, id string) time.Time {
		if d := b.dev[id]; d != nil {
			return d.FirstSeen
		}
		return time.Time{}
	}
	items, _ := backup.Assess(backup.WithCheckIns(st.Backups, st.CheckIns), b.in.Now, b.in.BackupMaxAge, firstSeen, st.IgnoredBackups)
	for _, it := range items {
		if it.DeviceID != "" {
			if old, ok := b.backups[it.DeviceID]; !ok || backup.Rank(it.Status) > backup.Rank(old.Status) {
				b.backups[it.DeviceID] = it
			}
		} else {
			b.hosted[it.HostID] = append(b.hosted[it.HostID], it)
		}
	}
}

func subjectOf(id string) string { return "device:" + id }

func (b *builder) name(id string) string {
	d := b.dev[id]
	if d == nil {
		return id
	}
	for _, s := range []string{d.Name, d.Hostname, d.MgmtIP} {
		if s != "" {
			return s
		}
	}
	if len(d.MACs) > 0 {
		return d.MACs[0]
	}
	return d.ID
}

// entries are the infrastructure devices in boot order.
func (b *builder) entries() []*entry {
	controllers := map[string]bool{}
	for _, c := range b.bmcOf {
		controllers[c] = true
	}
	var out []*entry
	for i := range b.in.State.Devices {
		d := &b.in.State.Devices[i]
		if d.IsGuest() || controllers[d.ID] {
			continue
		}
		e := &entry{d: d, tier: -1}
		_, isPower := b.power[d.ID]
		documented := len(b.notesOf[subjectOf(d.ID)]) > 0 || b.creds[subjectOf(d.ID)] != ""
		switch {
		case isPower:
			e.tier = tierPower
		case d.Kind == model.KindRouter || d.Kind == model.KindSwitch || d.Kind == model.KindAP || d.Kind == model.KindUnmanaged:
			e.tier = tierNetwork
		case d.Kind == model.KindNAS:
			e.tier = tierStorage
		case d.Kind == model.KindServer:
			e.tier = tierServers
		case documented, d.Kind == model.KindOther && d.Present:
			e.tier = tierOther
		}
		if e.tier < 0 || !d.Present && !documented {
			continue
		}
		e.hops = 1 << 20
		if h, ok := b.g.Hops(d.ID); ok {
			e.hops = h
		}
		if e.tier == tierNetwork && d.Kind != model.KindRouter && e.hops == 0 {
			e.hops = 1
		}
		e.notes = append(e.notes, b.notesOf[subjectOf(d.ID)]...)
		for _, v := range b.svcsOf[d.ID] {
			e.notes = append(e.notes, b.notesOf["service:"+strconv.FormatInt(v.ID, 10)]...)
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, c := out[i], out[j]
		if a.tier != c.tier {
			return a.tier < c.tier
		}
		if a.tier == tierNetwork && a.hops != c.hops {
			return a.hops < c.hops
		}
		if a.tier == tierPower {
			// What feeds the others first (a UPS before the PDU on it), UPSes first.
			da, dc := b.powerDepth(a.d.ID, 0), b.powerDepth(c.d.ID, 0)
			if da != dc {
				return da < dc
			}
			ka, kc := powerRank[b.power[a.d.ID].Kind], powerRank[b.power[c.d.ID].Kind]
			if ka != kc {
				return ka < kc
			}
		}
		return strings.ToLower(b.name(a.d.ID)) < strings.ToLower(b.name(c.d.ID))
	})
	return out
}

var powerRank = map[string]int{model.PowerUPS: 0, model.PowerPDU: 1, model.PowerPlug: 2}

// powerDepth is how many power devices are upstream of id (0 = on mains).
func (b *builder) powerDepth(id string, depth int) int {
	if depth > 8 {
		return depth // a loop typed in by hand
	}
	best := 0
	for _, f := range b.feeds[id] {
		_, rest, _ := strings.Cut(f.Feed, ":")
		from, _, _ := strings.Cut(rest, "/")
		if _, ok := b.power[from]; ok && from != id {
			best = max(best, 1+b.powerDepth(from, depth+1))
		}
	}
	return best
}

// --- boot order of guests (Proxmox's onboot / startup in the kept config) ---

type bootInfo struct {
	onboot bool
	order  int // 0 = none
	up     int // seconds to wait after it
	known  bool
}

var reStartup = regexp.MustCompile(`(?:^|,)\s*(order|up)=(\d+)`)

// parseBoot reads "onboot: 1" and "startup: order=2,up=30" from a guest's
// config (Proxmox's key: value form). A Proxmox guest config without them is
// a guest its host doesn't start.
func parseBoot(content string) (bootInfo, bool) {
	var bi bootInfo
	for _, ln := range strings.Split(content, "\n") {
		k, v, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "onboot":
			bi.known, bi.onboot = true, strings.TrimSpace(v) == "1"
		case "startup":
			bi.known = true
			for _, m := range reStartup.FindAllStringSubmatch(v, -1) {
				n, _ := strconv.Atoi(m[2])
				if m[1] == "order" {
					bi.order = n
				} else {
					bi.up = n
				}
			}
		}
	}
	return bi, bi.known
}

// guestOrder sorts a host's guests the way it starts them: an order first
// (lowest first), then the rest started at boot, then those it doesn't start.
func (b *builder) guestOrder(gs []*diff.Device) []*diff.Device {
	out := append([]*diff.Device(nil), gs...)
	rank := func(d *diff.Device) (int, int) {
		bi, ok := b.boot[d.ID]
		switch {
		case !ok:
			return 2, 0
		case bi.onboot && bi.order > 0:
			return 0, bi.order
		case bi.onboot:
			return 1, 0
		}
		return 3, 0
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, oi := rank(out[i])
		rj, oj := rank(out[j])
		if ri != rj {
			return ri < rj
		}
		if oi != oj {
			return oi < oj
		}
		ni, _ := strconv.Atoi(out[i].GuestID)
		nj, _ := strconv.Atoi(out[j].GuestID)
		if ni != nj {
			return ni < nj
		}
		return b.name(out[i].ID) < b.name(out[j].ID)
	})
	return out
}

// --- writing ---

var mdSpecial = strings.NewReplacer(`\`, `\\`, "`", "\\`", `*`, `\*`, `_`, `\_`, `[`, `\[`, `]`, `\]`, `<`, `\<`, `|`, `\|`)

// esc makes text safe inside Markdown.
func esc(s string) string { return mdSpecial.Replace(s) }

func (b *builder) p(format string, a ...any) { fmt.Fprintf(&b.md, format, a...) }

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func kindWord(d *diff.Device) string {
	if d.IsGuest() {
		switch d.GuestKind {
		case model.GuestVM:
			return "VM"
		case model.GuestLXC:
			return "container (LXC)"
		case model.GuestContainer:
			return "container"
		case model.GuestApp:
			return "app"
		}
	}
	return map[model.DeviceKind]string{model.KindRouter: "router", model.KindSwitch: "switch", model.KindAP: "access point",
		model.KindServer: "server", model.KindNAS: "NAS", model.KindUnmanaged: "unmanaged switch", model.KindClient: "device",
		model.KindOther: "device"}[d.Kind]
}

func status(d *diff.Device) string {
	switch {
	case !d.Present:
		return "not seen now"
	case d.Status == model.StatusDown && d.IsGuest():
		return "stopped"
	case d.Status == model.StatusDown:
		return "down"
	case d.Status == model.StatusUp:
		return "up"
	}
	return string(d.Status)
}

func (b *builder) write(doc *Doc, entries []*entry) {
	in := b.in
	guests, services := 0, len(in.Services)
	for _, e := range entries {
		guests += len(b.guests[e.d.ID])
		if len(e.notes) > 0 || b.creds[subjectOf(e.d.ID)] != "" {
			doc.Documented++
		}
	}
	doc.Devices, doc.Guests, doc.Services = len(entries), guests, services

	b.p("# %s\n\n", Title)
	ver := ""
	if in.Version != "" {
		ver = " " + esc(in.Version)
	}
	b.p("Generated %s by Rackward%s from what it knew at that moment. Credentials are listed by **where they're kept**, never with a password. Notes are as you wrote them.\n\n",
		in.Now.Format("2006-01-02 15:04 MST"), ver)
	b.p("> Keep a copy where it doesn't depend on the lab: printed, on a laptop, in your password manager. Rackward may be down when you need this.\n\n")

	b.p("## At a glance\n\n")
	b.p("- %s, %s, %s\n", plural(len(entries), "device", "devices"), plural(guests, "guest", "guests"), plural(services, "service", "services"))
	var ups []string
	for _, e := range entries {
		if p := b.power[e.d.ID]; p != nil && p.Kind == model.PowerUPS {
			s := esc(b.name(e.d.ID))
			if p.RuntimeS != nil {
				s += fmt.Sprintf(" (%s of runtime at the last reading)", minutes(*p.RuntimeS))
			}
			ups = append(ups, s)
		}
	}
	if len(ups) > 0 {
		b.p("- UPS: %s\n", strings.Join(ups, ", "))
	}
	counts, protected := map[string]int{}, len(b.backups)
	for _, it := range b.backups {
		counts[it.Status]++
	}
	for _, its := range b.hosted {
		protected += len(its)
		for _, it := range its {
			counts[it.Status]++
		}
	}
	if protected > 0 {
		ok, pending := counts[backup.StatusOK], counts[backup.StatusPending]
		b.p("- Backups: %d ok", ok)
		if pending > 0 {
			b.p(", %d not copied yet", pending)
		}
		b.p(", %d need a look\n", protected-ok-pending)
	}
	b.p("- Documented: %d of %d devices have notes or a credentials location\n\n", doc.Documented, len(entries))

	b.bootOrder(entries)
	for t := tierPower; t <= tierOther; t++ {
		var here []*entry
		for _, e := range entries {
			if e.tier == t {
				here = append(here, e)
			}
		}
		if len(here) == 0 {
			continue
		}
		b.p("## %s\n\n", tierTitle[t])
		for _, e := range here {
			b.device(e)
		}
	}
	b.labNotes()
	b.servicesToCheck()
	b.orphans(entries)
	b.missing()
}

func minutes(s float64) string {
	m := int(s/60 + 0.5)
	if m >= 120 {
		return fmt.Sprintf("%d h %02d min", m/60, m%60)
	}
	return fmt.Sprintf("%d min", m)
}

// bootOrder is the numbered start-up list.
func (b *builder) bootOrder(entries []*entry) {
	b.p("## Boot order\n\n")
	b.p("Suggested from the dependencies Rackward sees (power feeds, cabling towards the router, what runs on what). Change it in a runbook if your lab needs another order.\n\n")
	step := 0
	for t := tierPower; t <= tierOther; t++ {
		var names []string
		for _, e := range entries {
			if e.tier == t {
				names = append(names, esc(b.name(e.d.ID)))
			}
		}
		if len(names) == 0 {
			continue
		}
		step++
		b.p("%d. **%s**: %s. %s\n", step, tierTitle[t], strings.Join(names, ", "), tierWhy[t])
	}
	for _, e := range entries {
		gs := b.guestOrder(b.guests[e.d.ID])
		if len(gs) == 0 {
			continue
		}
		step++
		b.p("%d. **Guests on %s**, in the order it starts them:\n", step, esc(b.name(e.d.ID)))
		for _, g := range gs {
			b.p("   - %s\n", b.guestLine(g))
		}
	}
	if len(b.in.Services) > 0 {
		step++
		b.p("%d. **Check the services** (%s): see *Services to check* at the end.\n", step, plural(len(b.in.Services), "service", "services"))
	}
	b.p("\n")
}

func (b *builder) guestLine(g *diff.Device) string {
	s := esc(b.name(g.ID))
	if g.GuestID != "" && g.GuestKind != model.GuestContainer && g.GuestID != g.Name {
		s = esc(g.GuestID) + " " + s
	}
	s += " (" + kindWord(g) + ")"
	if bi, ok := b.boot[g.ID]; ok {
		switch {
		case bi.onboot && bi.order > 0:
			s += fmt.Sprintf(": starts at boot, order %d", bi.order)
		case bi.onboot:
			s += ": starts at boot"
		default:
			s += ": **not started at boot**, start it by hand if you need it"
		}
		if bi.up > 0 && bi.onboot {
			s += fmt.Sprintf(", then waits %d s", bi.up)
		}
	}
	if g.Status == model.StatusDown {
		s += " · stopped now"
	}
	return s
}

// device writes one device's section.
func (b *builder) device(e *entry) {
	d := e.d
	id := d.ID
	mdl := strings.TrimSpace(strings.Join([]string{d.Vendor, d.Model}, " "))
	b.p("### %s\n\n", esc(b.name(id)))
	line := kindWord(d)
	if p := b.power[id]; p != nil {
		line = map[string]string{model.PowerUPS: "UPS", model.PowerPDU: "PDU", model.PowerPlug: "smart plug"}[p.Kind]
	}
	if mdl != "" {
		line += " · " + esc(mdl)
	}
	b.p("*%s · %s*\n\n", line, status(d))

	if d.MgmtIP != "" {
		b.p("- **Management:** %s\n", esc(d.MgmtIP))
	}
	if d.Hostname != "" && d.Hostname != d.Name {
		b.p("- **Host name:** %s\n", esc(d.Hostname))
	}
	if c := b.bmcOf[id]; c != "" {
		s := esc(b.name(c))
		if cd := b.dev[c]; cd != nil && cd.MgmtIP != "" && cd.MgmtIP != b.name(c) {
			s += " at " + esc(cd.MgmtIP)
		}
		b.p("- **Management controller:** %s\n", s)
	}
	if r := b.rackOf[id]; r != "" {
		b.p("- **Rack:** %s\n", esc(r))
	}
	if r := b.roomOf[id]; r != "" {
		b.p("- **Room:** %s\n", esc(r))
	}
	if fs := b.feeds[id]; len(fs) > 0 {
		var on []string
		for _, f := range fs {
			s := esc(b.feedName(f.Feed))
			if f.Outlet != "" {
				s += " outlet " + esc(f.Outlet)
			}
			on = append(on, s)
		}
		b.p("- **Power:** on %s\n", strings.Join(on, " and "))
	}
	if ps := b.g.Parents(id); len(ps) > 0 {
		var up []string
		for _, p := range ps {
			up = append(up, esc(b.name(p))+b.portTo(id, p))
		}
		b.p("- **Uplink:** %s\n", strings.Join(up, "; "))
	}
	if loc := b.creds[subjectOf(id)]; loc != "" {
		b.p("- **Credentials:** %s\n", esc(loc))
	} else {
		b.p("- **Credentials:** *not recorded* (add where they're kept on its device page)\n")
		b.gaps = append(b.gaps, Gap{Kind: "credentials", DeviceID: id, Name: b.name(id), Text: "No credentials location"})
	}
	for _, c := range b.configs[id] {
		b.p("- **Config kept in Rackward:** %s, version of %s (Monitoring › Configs)\n", esc(c.Name), c.Since.In(b.in.Now.Location()).Format("2006-01-02"))
	}
	if it, ok := b.backups[id]; ok {
		b.p("- **Backup:** %s\n", backupLine(it, b.in.Now))
	}
	if its := b.hosted[id]; len(its) > 0 {
		b.p("- **Backups of its data:**\n")
		for _, it := range its {
			b.p("  - %s: %s\n", esc(cmp.Or(it.Name, it.Target)), backupLine(it, b.in.Now))
			if needsBackup(it) {
				b.gaps = append(b.gaps, Gap{Kind: "backup", DeviceID: id, Name: cmp.Or(it.Name, it.Target), Text: "Backup " + it.Status})
			}
		}
	}
	im := b.g.Impact(alert.DeviceKey(id))
	if n := len(im.Devices) + len(im.Services); n > 0 {
		var parts []string
		if len(im.Devices) > 0 {
			parts = append(parts, plural(len(im.Devices), "device", "devices"))
		}
		if len(im.Services) > 0 {
			parts = append(parts, plural(len(im.Services), "service", "services"))
		}
		s := strings.Join(parts, " and ") + " go down with it"
		if len(im.Degraded) > 0 {
			s += fmt.Sprintf("; %s lose redundancy", plural(len(im.Degraded), "device", "devices"))
		}
		b.p("- **If it goes down:** %s\n", s)
	}
	if n := len(b.svcsOf[id]); n > 0 {
		b.p("- **Services on it:** %d\n", n)
	}
	b.p("\n")

	hasRunbook := false
	for _, n := range e.notes {
		hasRunbook = hasRunbook || n.Kind == store.NoteKindRunbook
		b.note(n, 4)
	}
	if !hasRunbook && (e.tier != tierOther) {
		b.gaps = append(b.gaps, Gap{Kind: "runbook", DeviceID: id, Name: b.name(id), Text: "No runbook"})
	}

	gs := b.guestOrder(b.guests[id])
	if len(gs) == 0 {
		return
	}
	b.p("#### Guests on %s\n\n", esc(b.name(id)))
	for _, g := range gs {
		s := b.guestLine(g)
		if it, ok := b.backups[g.ID]; ok {
			s += " · backup: " + backupLine(it, b.in.Now)
			if needsBackup(it) {
				b.gaps = append(b.gaps, Gap{Kind: "backup", DeviceID: g.ID, Name: b.name(g.ID), Text: "Backup " + it.Status})
			}
		}
		if loc := b.creds[subjectOf(g.ID)]; loc != "" {
			s += " · credentials: " + esc(loc)
		}
		b.p("- %s\n", s)
	}
	b.p("\n")
	for _, g := range gs {
		ns := b.notesOf[subjectOf(g.ID)]
		for _, v := range b.svcsOf[g.ID] {
			ns = append(ns, b.notesOf["service:"+strconv.FormatInt(v.ID, 10)]...)
		}
		for _, n := range ns {
			n.Title = b.name(g.ID) + ": " + n.Title
			b.note(n, 5)
		}
	}
}

// portTo is " port X" for the uplink's far end, when known.
func (b *builder) portTo(id, parent string) string {
	var ports []string
	for _, l := range b.in.State.Links {
		var far model.Endpoint
		switch {
		case l.A.DeviceID == id && l.B.DeviceID == parent:
			far = l.B
		case l.B.DeviceID == id && l.A.DeviceID == parent:
			far = l.A
		default:
			continue
		}
		p := far.Interface
		if far.Bond != "" {
			p = far.Bond
		}
		if p != "" && !slices.Contains(ports, p) {
			ports = append(ports, p)
		}
	}
	if len(ports) == 0 {
		return ""
	}
	sort.Strings(ports)
	return " port " + esc(strings.Join(ports, ", "))
}

// feedName names a power reading key ("ups:<device>/<name>").
func (b *builder) feedName(key string) string {
	_, rest, _ := strings.Cut(key, ":")
	dev, name, _ := strings.Cut(rest, "/")
	n := b.name(dev)
	if name != "" && name != n && b.dev[dev] != nil {
		return n + " (" + name + ")"
	}
	return n
}

// needsBackup: no recent good copy, so "What's missing" lists it.
func needsBackup(it backup.Item) bool {
	return !it.Ignored && (it.Status == backup.StatusMissing || it.Status == backup.StatusFailed || it.Status == backup.StatusStale)
}

func backupLine(it backup.Item, now time.Time) string {
	s := map[string]string{backup.StatusOK: "ok", backup.StatusPending: "in a job, not copied yet",
		backup.StatusLocal: "local snapshots only", backup.StatusStale: "**stale**", backup.StatusFailed: "**failed**",
		backup.StatusMissing: "**none**"}[it.Status]
	if s == "" {
		s = it.Status
	}
	if it.Ignored {
		s = "not needed"
	}
	if it.LastSuccess != nil {
		s += ", last good copy " + it.LastSuccess.In(now.Location()).Format("2006-01-02")
	}
	if len(it.Copies) > 0 && it.Copies[0].Dest != "" {
		s += " on " + esc(it.Copies[0].Dest)
	}
	return s
}

var reHead = regexp.MustCompile(`(?m)^( {0,3})(#{1,6})(\s)`)

// demote pushes a note's own headings below level (so "# Steps" in a note
// can't break the document's outline).
func demote(body string, level int) string {
	return reHead.ReplaceAllStringFunc(body, func(m string) string {
		sub := reHead.FindStringSubmatch(m)
		n := min(len(sub[2])+level, 6)
		return sub[1] + strings.Repeat("#", n) + sub[3]
	})
}

// plainLinks turns a note's [[links]] into the names they stand for: the
// document is read without Rackward, where a link goes nowhere (M29).
func (b *builder) plainLinks(body string) string {
	return notes.RewriteLinks(body, func(l notes.Link) string {
		if l.Label != "" {
			return l.Label
		}
		switch l.Kind {
		case notes.LinkDevice:
			if b.dev[l.Target] != nil {
				return b.name(l.Target)
			}
		case notes.LinkNote:
			for _, ns := range b.notesOf {
				for _, n := range ns {
					if strconv.FormatInt(n.ID, 10) == l.Target {
						return n.Title
					}
				}
			}
		}
		return l.Target
	})
}

func (b *builder) note(n store.Note, level int) {
	kind := "Note"
	if n.Kind == store.NoteKindRunbook {
		kind = "Runbook"
	}
	b.p("%s %s: %s\n\n", strings.Repeat("#", level), kind, esc(n.Title))
	by := ""
	if n.UpdatedBy != "" {
		by = " by " + esc(n.UpdatedBy)
	}
	b.p("*Version %d, %s%s*\n\n", n.Version, n.UpdatedAt.In(b.in.Now.Location()).Format("2006-01-02"), by)
	body := strings.TrimSpace(demote(b.plainLinks(n.Body), level))
	if body != "" {
		b.p("%s\n\n", body)
	}
	if len(n.Attachments) > 0 {
		var names []string
		for _, a := range n.Attachments {
			names = append(names, esc(a.Name))
		}
		b.p("*Attached in Rackward:* %s\n\n", strings.Join(names, ", "))
	}
}

func (b *builder) labNotes() {
	ns := b.notesOf[""]
	if len(ns) == 0 {
		return
	}
	b.p("## Runbooks and notes for the whole lab\n\n")
	for _, n := range ns {
		b.note(n, 3)
	}
}

func (b *builder) servicesToCheck() {
	if len(b.in.Services) == 0 {
		return
	}
	svcs := append([]store.Service(nil), b.in.Services...)
	sort.SliceStable(svcs, func(i, j int) bool {
		if svcs[i].DeviceName != svcs[j].DeviceName {
			return svcs[i].DeviceName < svcs[j].DeviceName
		}
		return svcs[i].Name < svcs[j].Name
	})
	b.p("## Services to check\n\n")
	b.p("Once everything is up, these should answer (Rackward checks them too).\n\n")
	b.p("| Service | On | Check |\n|---|---|---|\n")
	for _, v := range svcs {
		on := v.DeviceName
		if on == "" {
			on = "—"
		}
		b.p("| %s | %s | %s |\n", esc(v.Name), esc(on), esc(v.Check.Target))
	}
	b.p("\n")
}

// orphans: notes about things no longer in the inventory.
func (b *builder) orphans(entries []*entry) {
	in := map[string]bool{"": true}
	for _, e := range entries {
		in[subjectOf(e.d.ID)] = true
		for _, v := range b.svcsOf[e.d.ID] {
			in["service:"+strconv.FormatInt(v.ID, 10)] = true
		}
		for _, g := range b.guests[e.d.ID] {
			in[subjectOf(g.ID)] = true
			for _, v := range b.svcsOf[g.ID] {
				in["service:"+strconv.FormatInt(v.ID, 10)] = true
			}
		}
	}
	var subjects []string
	for s := range b.notesOf {
		if !in[s] {
			subjects = append(subjects, s)
		}
	}
	if len(subjects) == 0 {
		return
	}
	sort.Strings(subjects)
	b.p("## Notes about things not in the inventory now\n\n")
	for _, s := range subjects {
		for _, n := range b.notesOf[s] {
			if id, ok := strings.CutPrefix(s, "device:"); ok && b.dev[id] != nil {
				n.Title = b.name(id) + ": " + n.Title
			}
			b.note(n, 3)
		}
	}
}

func (b *builder) missing() {
	b.p("## What's missing\n\n")
	if len(b.gaps) == 0 {
		b.p("Nothing: every device has a credentials location and a runbook, and every guest a recent backup.\n")
		return
	}
	by := map[string][]string{}
	for _, g := range b.gaps {
		by[g.Kind] = append(by[g.Kind], esc(g.Name))
	}
	if n := by["credentials"]; len(n) > 0 {
		b.p("- **No credentials location** (%d): %s\n", len(n), strings.Join(n, ", "))
	}
	if n := by["runbook"]; len(n) > 0 {
		b.p("- **No runbook** (%d): %s\n", len(n), strings.Join(n, ", "))
	}
	if n := by["backup"]; len(n) > 0 {
		b.p("- **No recent backup** (%d): %s\n", len(n), strings.Join(n, ", "))
	}
	b.p("\nAdd them on each device's page in Rackward, then export this document again.\n")
}
