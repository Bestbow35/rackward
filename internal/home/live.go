package home

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/backup"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/updates"
)

// What Rackward already holds, on the cards (decision 0101): live figures
// (Fact) and what needs looking at (Problem). Pure: nothing is read here, and
// a problem shows whether or not an alert rule exists for it.

// Levels of a fact and a problem.
const (
	LevelWarn    = "warn"
	LevelDanger  = "danger"
	LevelWarning = "warning" // a problem that can wait
	LevelProblem = "problem" // one that can't
)

// Category says what a problem is about, so what matters most is listed first
// and a card can leave some out (decision 0114).
type Category string

// Categories, the most important first.
const (
	ProblemDown       Category = "down"        // an app, guest or device doesn't work
	ProblemStorage    Category = "storage"     // a disk, pool or file system filling up or failing
	ProblemHardware   Category = "hardware"    // a UPS, battery, sensor or power supply
	ProblemNetwork    Category = "network"     // a gateway, VPN, DNS server, certificate or cable
	ProblemBackup     Category = "backup"      // a backup job
	ProblemSource     Category = "source"      // a source Rackward can't read
	ProblemOther      Category = "other"       // anything else
	ProblemAppMessage Category = "app_message" // what a media app says about itself
	ProblemStalled    Category = "stalled"     // media requests that are stuck
)

// categories in order of importance. Those of one tier are sorted by level
// first: a UPS on battery comes before a disk that is nearly full.
var categories = []struct {
	cat  Category
	tier int
}{
	{ProblemDown, 0}, {ProblemStorage, 0}, {ProblemHardware, 0},
	{ProblemNetwork, 1}, {ProblemBackup, 1}, {ProblemSource, 1},
	{ProblemOther, 2},
	{ProblemAppMessage, 3},
	{ProblemStalled, 4},
}

// rank is a category's place in categories; an unknown one goes with "other".
func (c Category) rank() int {
	for i := range categories {
		if categories[i].cat == c {
			return i
		}
	}
	return ProblemOther.rank()
}

// moreImportant orders problems: by tier, then level, then category.
func moreImportant(a, b Problem) int {
	ra, rb := a.Category.rank(), b.Category.rank()
	level := func(p Problem) int {
		if p.Level == LevelProblem {
			return 0
		}
		return 1
	}
	return cmp.Or(categories[ra].tier-categories[rb].tier, level(a)-level(b), ra-rb)
}

func healthCategory(k model.HealthKind) Category {
	switch k {
	case model.HealthDisk, model.HealthPool, model.HealthStorage, model.HealthFilesystem:
		return ProblemStorage
	case model.HealthUPS, model.HealthBattery, model.HealthSensor, model.HealthPSU, model.HealthPrinter:
		return ProblemHardware
	case model.HealthGateway, model.HealthVPN, model.HealthVPNKey, model.HealthDNS, model.HealthCert:
		return ProblemNetwork
	case model.HealthBackup:
		return ProblemBackup
	case model.HealthContainer: // its own health check fails: the app in it doesn't work
		return ProblemDown
	}
	return ProblemOther
}

// subjectCategory is the category of what an alert is about, by its key.
func subjectCategory(key string) Category {
	kind, rest, _ := strings.Cut(key, ":")
	switch kind {
	case "service", "device", "app":
		return ProblemDown
	case "link":
		return ProblemNetwork
	case "request": // media_request_stuck
		return ProblemStalled
	case "health": // health:<device>/<kind>/<name>
		if p := strings.SplitN(rest, "/", 3); len(p) > 1 {
			return healthCategory(model.HealthKind(p[1]))
		}
	}
	return ProblemOther
}

// incidentCategory goes by an alert's root causes, the most important of them:
// a grouped one ("nas-01: 3 requests stuck") carries its device's key.
func incidentCategory(in *store.Incident) Category {
	if len(in.Roots) == 0 {
		return subjectCategory(in.Key)
	}
	best := subjectCategory(in.Roots[0])
	for _, r := range in.Roots[1:] {
		if c := subjectCategory(r); c.rank() < best.rank() {
			best = c
		}
	}
	return best
}

// Fact is one live figure on a card.
type Fact struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value any    `json:"value"`
	// Format is a widget value's format (internal/widgets), or "ago" (RFC 3339, shown as "5h ago").
	Format string `json:"format"`
	Level  string `json:"level,omitempty"` // warn | danger
	// Main: a figure of the app or system itself, drawn as a block; the rest
	// (its disk, backup, version) go on one line.
	Main bool `json:"main,omitempty"`
	// Href is the Rackward page that says more ("#/backups").
	Href string `json:"href,omitempty"`
}

// Problem is something about a card, or about no card at all, to look at.
type Problem struct {
	Key   string `json:"key"` // the event subject it goes by: health:<device>/<kind>/<name>, app:<name>, service:<id>…
	Level string `json:"level"`
	// Category is what it is about (decision 0114).
	Category Category   `json:"category"`
	Title    string     `json:"title"`
	Text     string     `json:"text,omitempty"`
	Where    string     `json:"where,omitempty"` // the device or app it is about
	Since    *time.Time `json:"since,omitempty"`
	Href     string     `json:"href,omitempty"` // the Rackward page that says more
}

// SourceFail is a source whose last read failed.
type SourceFail struct {
	Name, Kind, URL, Error string
	Since                  time.Time
}

// LiveInput is what the facts and problems come from. Anything may be missing.
type LiveInput struct {
	State     *diff.State
	Media     *store.MediaState
	Incidents []store.Incident // open ones
	Updates   []updates.Item
	Backups   []backup.Item
	Fails     []SourceFail
}

// Live answers for the cards of one start page.
type Live struct {
	in    LiveInput
	devs  map[string]*diff.Device
	byIP  map[string]string // address → device ID
	tiles []Tile
	dev   []string                // the device ID behind each tile ("" = none known)
	media map[int]*store.MediaApp // tile index → the media app it is
	app   map[string]int          // media app name → its tile's index
	off   map[string]bool         // devices that are off and may be (decision 0141)
}

// NewLive indexes the input for these tiles.
func NewLive(tiles []Tile, in LiveInput) *Live {
	l := &Live{in: in, devs: map[string]*diff.Device{}, byIP: map[string]string{}, tiles: tiles,
		media: map[int]*store.MediaApp{}, app: map[string]int{}}
	if in.State == nil {
		l.in.State = &diff.State{}
	}
	st := l.in.State
	l.off = st.OffOnPurpose()
	for i := range st.Devices {
		d := &st.Devices[i]
		l.devs[d.ID] = d
		if d.Present && d.MgmtIP != "" {
			l.byIP[d.MgmtIP] = d.ID
		}
	}
	for _, t := range tiles {
		id := t.DeviceID
		if id == "" {
			if u, err := url.Parse(t.URL); err == nil {
				id = l.byIP[u.Hostname()]
			}
		}
		l.dev = append(l.dev, id)
	}
	for id := range st.SwitchedOff(l.answers) { // decision 0190
		l.off[id] = true
	}
	l.quietAttached()
	if in.Media != nil {
		for i := range in.Media.Apps {
			a := &in.Media.Apps[i]
			if j := l.tileOf(a); j >= 0 {
				l.media[j], l.app[a.Name] = a, j
			}
		}
	}
	return l
}

// quietAttached adds the USB devices of machines that are off: they go quiet with them, as in the alerts. One with a
// cable of its own doesn't depend on the machine.
func (l *Live) quietAttached() {
	st := l.in.State
	cabled := map[string]bool{}
	for i := range st.Links {
		cabled[st.Links[i].A.DeviceID], cabled[st.Links[i].B.DeviceID] = true, true
	}
	for i := range st.Devices {
		if d := &st.Devices[i]; l.off[d.AttachedID] && !cabled[d.ID] {
			l.off[d.ID] = true
		}
	}
}

// tileOf finds a media app's card: its checked service, else its address,
// else the one card of that app on its device. -1 = none.
func (l *Live) tileOf(a *store.MediaApp) int {
	for i, t := range l.tiles {
		for _, id := range append([]int64{a.ServiceID}, a.AliasServices...) {
			if id != 0 && slices.Contains(t.Members, "service:"+strconv.FormatInt(id, 10)) {
				return i
			}
		}
	}
	for i, t := range l.tiles {
		if sameHostPort(t.URL, a.URL) {
			return i
		}
		for _, al := range a.Aliases {
			if sameHostPort(t.URL, al) {
				return i
			}
		}
	}
	found := -1
	for i, t := range l.tiles {
		if a.DeviceID != "" && l.dev[i] == a.DeviceID && AppMedia[t.App] == a.Kind {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	return found
}

func sameHostPort(a, b string) bool {
	u, err1 := url.Parse(a)
	v, err2 := url.Parse(b)
	return err1 == nil && err2 == nil && u.Host != "" && strings.EqualFold(u.Hostname(), v.Hostname()) && portOf(u) == portOf(v)
}

// system: the card is the page of the device itself (a router, a NAS, a
// Proxmox node), not of an app running on it.
func (l *Live) system(i int) bool {
	app := l.tiles[i].App
	if l.tiles[i].Kind == "source" {
		return true
	}
	if app == "esxi" {
		return true
	}
	_, ok := AppSources[app]
	return ok && app != "portainer" && app != "nginx-proxy-manager" && app != "traefik"
}

// deviceCards are the cards a device's problem shows on: every one of a full
// file system (all its apps suffer), else the device's own page, else its
// only card.
func (l *Live) deviceCards(id string, kind model.HealthKind) []int {
	var on, own []int
	for i := range l.tiles {
		if id == "" || l.dev[i] != id || l.tiles[i].AutoHidden {
			continue
		}
		on = append(on, i)
		if l.system(i) {
			own = append(own, i)
		}
	}
	switch {
	case kind == model.HealthFilesystem || len(on) == 1:
		return on
	case len(own) > 0:
		return own[:1]
	}
	return nil
}

// answers says whether cards of a device are down, and whether one is up.
func (l *Live) answers(id string) (failing, answering bool) {
	for i, t := range l.tiles {
		if l.dev[i] == id {
			failing, answering = failing || t.Status == "down", answering || t.Status == "up"
		}
	}
	return failing, answering
}

func (l *Live) deviceName(id string) string {
	if d := l.devs[id]; d != nil {
		return cmp.Or(d.Name, d.Hostname, d.MgmtIP)
	}
	return ""
}

// Problems is everything that needs looking at now, the most important first
// (moreImportant), and which cards (by key) each is about. Both lists leave out what is fine again.
func (l *Live) Problems() (all []Problem, cards map[string][]Problem) {
	cards = map[string][]Problem{}
	seen := map[string]bool{}
	add := func(p Problem, on ...int) {
		if seen[p.Key] {
			return
		}
		seen[p.Key] = true
		all = append(all, p)
		for _, i := range on {
			k := l.tiles[i].Key
			cards[k] = append(cards[k], p)
		}
	}
	for i := range l.in.State.Health {
		h := &l.in.State.Health[i]
		if h.Status != model.HealthWarning && h.Status != model.HealthDegraded {
			continue
		}
		if h.Kind == model.HealthPrinter && l.off[h.DeviceID] {
			continue
		}
		p := Problem{Key: diff.HealthSubject(h.DeviceID, &h.Health), Level: LevelWarning, Category: healthCategory(h.Kind), Title: upperFirst(health.Label(&h.Health)),
			Text: upperFirst(health.Summary(&h.Health)), Where: l.deviceName(h.DeviceID), Href: "#/health"}
		if h.Status == model.HealthDegraded {
			p.Level = LevelProblem
		}
		if h.Kind == model.HealthFilesystem {
			p.Href = "#/health/space"
		}
		if !h.Since.IsZero() {
			t := h.Since
			p.Since = &t
		}
		on := l.deviceCards(h.DeviceID, h.Kind)
		switch h.Kind {
		case model.HealthCert: // the card that opens on that name
			for j, t := range l.tiles {
				if t.Domain != "" && strings.EqualFold(t.Domain, h.Name) {
					on = []int{j}
				}
			}
		case model.HealthContainer: // the card of the app in it
			for j, t := range l.tiles {
				if a := ByGuestName(h.Name); a != nil && l.dev[j] == h.DeviceID && t.App == a.Slug {
					on = []int{j}
				}
			}
		}
		add(p, on...)
	}
	l.mediaProblems(add)
	for _, f := range l.in.Fails {
		p := Problem{Key: "source:" + f.Name, Level: LevelWarning, Category: ProblemSource, Title: "Rackward can't read " + f.Name, Text: upperFirst(f.Error),
			Where: f.Name, Href: "#/sources"}
		if !f.Since.IsZero() {
			t := f.Since
			p.Since = &t
		}
		var on []int
		for i, t := range l.tiles {
			if t.Key == "source:"+f.Name || sameHostPort(t.URL, webURL(f.URL)) {
				on = append(on, i)
			}
		}
		add(p, on...)
	}
	for i, t := range l.tiles {
		// A card that is down says so itself (its dot and badge): only the list names it.
		if t.Status == "down" && !t.Hidden && t.ServiceID != 0 && !l.off[l.dev[i]] {
			add(Problem{Key: "service:" + strconv.FormatInt(t.ServiceID, 10), Level: LevelProblem, Category: ProblemDown, Title: t.Name + " is down",
				Text: "It doesn't answer at " + t.Address + ".", Where: t.DeviceName, Href: "#/services/" + strconv.FormatInt(t.ServiceID, 10)})
		}
	}
	for i := range l.in.Incidents {
		l.incident(&l.in.Incidents[i], seen, add)
	}
	slices.SortStableFunc(all, moreImportant)
	for k := range cards {
		slices.SortStableFunc(cards[k], moreImportant)
	}
	return all, cards
}

// mediaProblems: what the media apps say about themselves, and the requests
// held up in them.
func (l *Live) mediaProblems(add func(Problem, ...int)) {
	if l.in.Media == nil {
		return
	}
	held := map[string][]string{}
	for _, r := range l.in.Media.Requests {
		if r.Stuck && r.StageApp != "" {
			held[r.StageApp] = append(held[r.StageApp], r.Title)
		}
	}
	for i := range l.in.Media.Apps {
		a := &l.in.Media.Apps[i]
		if l.off[a.DeviceID] {
			continue
		}
		var on []int
		where := upperFirst(a.Name)
		if j, ok := l.app[a.Name]; ok {
			on, where = []int{j}, l.tiles[j].Name
		}
		if a.Status == "down" || a.Health == "down" {
			title := where + " doesn't answer"
			if a.Kind == config.MediaCustom && a.URL == "" { // nobody asked it: what it runs on is down
				title = where + " is down"
			}
			p := Problem{Key: "app:" + a.Name, Level: LevelProblem, Category: ProblemDown, Title: title, Text: upperFirst(a.Error), Where: where, Href: "#/media"}
			if !a.Since.IsZero() {
				t := a.Since
				p.Since = &t
			}
			add(p, on...)
			continue // what it said before it went down is old
		}
		for n, is := range a.Issues {
			p := Problem{Key: fmt.Sprintf("app:%s/%d", a.Name, n), Level: LevelWarning, Category: ProblemAppMessage, Title: where + " reports", Text: upperFirst(is.Message),
				Where: where, Href: "#/media"}
			switch strings.ToLower(is.Level) {
			case "error":
				p.Level = LevelProblem
			case "warning":
			default:
				continue // a notice
			}
			add(p, on...)
		}
		if ts := held[a.Name]; len(ts) > 0 {
			p := Problem{Key: "app:" + a.Name + "/requests", Level: LevelWarning, Category: ProblemStalled, Title: ts[0] + " is stuck", Where: where, Href: "#/media"}
			if len(ts) > 1 {
				p.Title = strconv.Itoa(len(ts)) + " requests are stuck"
				p.Text = strings.Join(ts[:min(3, len(ts))], ", ")
			}
			add(p, on...)
		}
	}
}

// incident adds an open alert the stored state doesn't already show.
func (l *Live) incident(in *store.Incident, seen map[string]bool, add func(Problem, ...int)) {
	if in.Notice || in.State != store.IncidentOpen || seen[in.Key] {
		return
	}
	if strings.HasPrefix(in.Key, "health:") {
		return // the latest reading is fine: the alert closes by itself
	}
	if strings.HasPrefix(in.Key, "app:") && l.in.Media != nil {
		return // the media page's state is newer
	}
	p := Problem{Key: in.Key, Level: LevelProblem, Category: incidentCategory(in), Title: in.Title, Text: upperFirst(in.Cause), Where: l.deviceName(in.DeviceID),
		Href: "#/alerts/" + strconv.FormatInt(in.ID, 10)}
	if !in.OpenedAt.IsZero() {
		t := in.OpenedAt
		p.Since = &t
	}
	var on []int
	if in.ServiceID != 0 {
		for i, t := range l.tiles {
			if slices.Contains(t.Members, "service:"+strconv.FormatInt(in.ServiceID, 10)) && t.Status != "down" {
				on = append(on, i)
			}
		}
	}
	if on == nil && in.ServiceID == 0 {
		on = l.deviceCards(in.DeviceID, "")
	}
	add(p, on...)
}

// Facts are a card's live figures, the most telling first. hasWidget: the card
// has a widget, which shows the app's own figures already.
func (l *Live) Facts(key string, hasWidget bool) []Fact {
	i := slices.IndexFunc(l.tiles, func(t Tile) bool { return t.Key == key })
	if i < 0 || l.tiles[i].URL == "" || l.tiles[i].AutoHidden {
		return nil
	}
	t, id := l.tiles[i], l.dev[i]
	var out []Fact
	if a := l.media[i]; a != nil && a.Status != "down" {
		if a.Scan != nil && a.Scan.Running {
			f := Fact{Key: "scan", Label: "scan", Value: "running", Format: "text", Href: "#/media"}
			if a.Scan.Percent != nil {
				f.Value, f.Format = float64(*a.Scan.Percent), "percent"
			}
			out = append(out, f)
		}
		if !hasWidget {
			for n, s := range a.Stats {
				f := Fact{Key: "media" + strconv.Itoa(n), Label: s.Label, Value: s.Value, Format: "text", Main: true, Href: "#/media"}
				if s.Bad && s.Value != "0" {
					f.Level = LevelWarn
				}
				out = append(out, f)
			}
		}
	}
	if id == "" {
		return out
	}
	if l.system(i) {
		out = append(out, l.systemFacts(i, id, hasWidget)...)
	}
	out = append(out, l.diskFact(id)...)
	for n := range l.in.Backups {
		b := &l.in.Backups[n]
		if b.DeviceID != id || b.LastSuccess == nil {
			continue
		}
		f := Fact{Key: "backup", Label: "backup", Value: b.LastSuccess.UTC().Format(time.RFC3339), Format: "ago", Href: "#/backups"}
		if !b.Ignored && (b.Status == backup.StatusFailed || b.Status == backup.StatusStale) {
			f.Level = LevelWarn
		}
		out = append(out, f)
		break
	}
	return append(out, l.versionFact(i, t, id)...)
}

// systemFacts: what a device's own page is asked for: its guests, ports,
// Wi-Fi clients, leases, storage and power.
func (l *Live) systemFacts(i int, id string, hasWidget bool) []Fact {
	st := l.in.State
	var out []Fact
	add := func(key, label string, v any, format, href string) *Fact {
		out = append(out, Fact{Key: key, Label: label, Value: v, Format: format, Main: !hasWidget, Href: href})
		return &out[len(out)-1]
	}
	dev := "#/device/" + url.PathEscape(id)
	run, all := 0, 0
	for n := range st.Devices {
		if d := &st.Devices[n]; d.Present && d.IsGuest() && d.ParentID == id && d.GuestKind != model.GuestApp {
			all++
			if d.Status == model.StatusUp {
				run++
			}
		}
	}
	if all > 0 && !hasWidget {
		add("guests", "guests running", fmt.Sprintf("%d / %d", run, all), "text", dev)
	}
	// A controller's page speaks for every access point it reports.
	clients, aps := st.CountWiFi(func(w *diff.WiFiState) bool {
		return w.DeviceID == id || l.tiles[i].Key == "source:"+w.Source || (l.tiles[i].App == "unifi" && l.sourceOf(id, w.Source))
	})
	if aps > 0 {
		add("wifi", "Wi-Fi clients", float64(clients), "number", dev)
	}
	up, ports := 0, 0
	for n := range st.Interfaces {
		if f := &st.Interfaces[n]; f.DeviceID == id && f.PortIndex > 0 {
			ports++
			if f.OperUp {
				up++
			}
		}
	}
	if ports > 2 {
		add("ports", "ports up", fmt.Sprintf("%d / %d", up, ports), "text", dev)
	}
	leases := 0
	for _, r := range st.Routers {
		if r.DeviceID == id {
			leases += len(r.Leases)
		}
	}
	for _, d := range st.DNS {
		if d.DeviceID == id {
			if d.DHCP {
				leases += len(d.Leases)
			}
			if d.Blocking != "" && !hasWidget {
				f := add("blocking", "blocking", d.Blocking, "text", dev)
				if d.Blocking == "off" {
					f.Level = LevelWarn
				}
			}
		}
	}
	if leases > 0 {
		add("leases", "leases", float64(leases), "number", "#/ipam")
	}
	var full *diff.HealthItem
	hot := 0.0
	for n := range st.Health {
		h := &st.Health[n]
		if h.DeviceID != id {
			continue
		}
		if (h.Kind == model.HealthPool || h.Kind == model.HealthStorage) && h.UsedPct != nil && (full == nil || *h.UsedPct > *full.UsedPct) {
			full = h
		}
		if h.Kind == model.HealthDisk && h.TempC != nil {
			hot = max(hot, *h.TempC)
		}
	}
	if full != nil {
		add("storage", full.Name+" used", *full.UsedPct, "percent", "#/health/space").Level = level(full.Status)
	}
	if hot > 0 {
		add("disk_temp", "warmest disk", hot, "temperature", "#/health")
	}
	watts, metered := 0.0, false
	for _, p := range st.Power {
		if p.DeviceID == id && p.Watts != nil {
			watts, metered = watts+*p.Watts, true
		}
	}
	if metered {
		add("power", "watts", watts, "number", "#/power")
	}
	return out
}

// sourceOf: the device was reported by that source.
func (l *Live) sourceOf(id, source string) bool {
	d := l.devs[id]
	return d != nil && (d.Source == source || slices.Contains(d.Sources, source))
}

func (l *Live) diskFact(id string) []Fact {
	var full *diff.HealthItem
	for n := range l.in.State.Health {
		h := &l.in.State.Health[n]
		if h.DeviceID == id && h.Kind == model.HealthFilesystem && h.UsedPct != nil && (full == nil || *h.UsedPct > *full.UsedPct) {
			full = h
		}
	}
	if full == nil {
		return nil
	}
	return []Fact{{Key: "disk", Label: "disk", Value: *full.UsedPct, Format: "percent", Level: level(full.Status), Href: "#/health/space"}}
}

func level(s model.HealthStatus) string {
	switch s {
	case model.HealthWarning:
		return LevelWarn
	case model.HealthDegraded:
		return LevelDanger
	}
	return ""
}

// versionFact: what the card's app (or system) runs, or the newer version there is.
func (l *Live) versionFact(i int, t Tile, id string) []Fact {
	for n := range l.in.Updates {
		u := &l.in.Updates[n]
		mine := false
		switch u.Kind {
		case "media":
			a := l.media[i]
			mine = a != nil && u.Key == "media:"+a.Name
		case "os", "firmware":
			mine = u.DeviceID == id && l.system(i)
		case "app":
			mine = u.DeviceID == id && t.AppName != "" && strings.EqualFold(u.Name, t.AppName)
		}
		if !mine || u.Version == "" {
			continue
		}
		if u.Status == updates.Outdated && u.Ignored == "" {
			v := "available"
			if u.Latest != "" {
				v = shortVersion(u.Latest)
			} else if u.Packages > 0 {
				v = strconv.Itoa(u.Packages) + " packages"
			}
			return []Fact{{Key: "update", Label: "update", Value: v, Format: "text", Level: LevelWarn, Href: "#/updates"}}
		}
		return []Fact{{Key: "version", Label: "version", Value: shortVersion(u.Version), Format: "text", Href: "#/updates"}}
	}
	return nil
}

// shortVersion drops the build a long version carries ("1.40.2.8395-c67dce28e" → "1.40.2.8395").
func shortVersion(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.IndexAny(v, "-+ "); i > 0 && len(v) > 14 {
		return v[:i]
	}
	return v
}

func upperFirst(s string) string {
	s = strings.TrimSpace(s)
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return ""
	}
	return string(unicode.ToUpper(r)) + s[n:]
}
