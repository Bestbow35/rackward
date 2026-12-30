package media

import (
	"cmp"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Request stages, in pipeline order.
const (
	StagePending     = "pending"     // waiting for approval in the app it was made in
	StageDeclined    = "declined"    // declined there (final)
	StageSending     = "sending"     // approved, not (yet) in Sonarr/Radarr
	StageUnreleased  = "unreleased"  // in Sonarr/Radarr, not released / aired yet
	StageSearching   = "searching"   // released, no download yet
	StageDownloading = "downloading" // in the download client
	StageImporting   = "importing"   // downloaded, Sonarr/Radarr importing it
	StageProcessing  = "processing"  // FileFlows working on it
	StageAdding      = "adding"      // file in place, not playable in the media server yet
	StageAvailable   = "available"   // playable in the media server (final)
)

// Stages lists the stages in order.
var Stages = []string{StagePending, StageDeclined, StageSending, StageUnreleased, StageSearching, StageDownloading,
	StageImporting, StageProcessing, StageAdding, StageAvailable}

// Thresholds: how long a request may stay at a stage before it is stuck.
// Pending, unreleased, declined and available never get stuck on time alone.
// The Blocked entry: how long an app a request waits on may be down before
// the request counts as stuck, whatever its stage.
type Thresholds map[string]time.Duration

// Blocked is the Thresholds key for requests held up by a down app.
const Blocked = "blocked"

// Options for Build.
type Options struct {
	Stuck Thresholds
	// DownAfter: an app must fail this many rounds in a row before it is down
	// (default 2): one timeout is not an outage.
	DownAfter int
	// Quick: this round came early, because someone is looking (decision 0121).
	// A failure in it isn't counted, so an app isn't called down any sooner.
	Quick bool
}

// Inventory is what Build matches apps against: devices by address, and the
// service checked on that device and port.
type Inventory struct {
	State    *diff.State
	Services []store.Service
}

// Build turns one round into the next stored state and its events.
func Build(s *Snapshot, prev *store.MediaState, inv Inventory, o Options) (*store.MediaState, []model.Event) {
	if prev == nil {
		prev = &store.MediaState{}
	}
	if o.DownAfter < 1 {
		o.DownAfter = 2
	}
	b := &builder{s: s, prev: prev, o: o, now: s.At, prevApp: map[string]store.MediaApp{}, prevReq: map[string]store.MediaRequest{}}
	for _, a := range prev.Apps {
		b.prevApp[a.Name] = a
	}
	for _, r := range prev.Requests {
		b.prevReq[r.Key()] = r
	}
	next := &store.MediaState{At: s.At}
	next.Apps = b.apps(inv)
	b.next = map[string]store.MediaApp{}
	for _, a := range next.Apps {
		b.next[a.Name] = a
	}
	next.Edges = b.edges()
	b.aliases(next.Apps, inv)
	next.Requests = b.requests()
	next.Libraries = s.Libraries
	if len(prev.Apps) == 0 {
		b.events = nil // first round: a baseline, not a list of changes
	}
	return next, b.events
}

type builder struct {
	s       *Snapshot
	prev    *store.MediaState
	o       Options
	now     time.Time
	prevApp map[string]store.MediaApp
	prevReq map[string]store.MediaRequest
	next    map[string]store.MediaApp
	events  []model.Event
}

func (b *builder) emit(e model.Event) {
	e.TS = b.now
	b.events = append(b.events, e)
}

// --- apps ---

func (b *builder) apps(inv Inventory) []store.MediaApp {
	var out []store.MediaApp
	for _, a := range b.s.Apps {
		p, had := b.prevApp[a.Name]
		var c customState
		if a.Kind == config.MediaCustom {
			c = b.custom(a, inv)
			a = &c.app
		}
		x := store.MediaApp{Name: a.Name, Kind: a.Kind, URL: a.URL, Version: a.Version, CheckedAt: b.now,
			Issues: issues(a.Issues), Stats: stats(a.Stats), Torrents: a.Torrents, Scan: a.Scan, TakesRequests: a.TakesRequests || !a.Up && p.TakesRequests}
		x.DeviceID, x.ServiceID = matchDevice(a.URL, inv)
		if c.deviceID != "" && c.deviceID != x.DeviceID { // where the user says it runs
			x.DeviceID, x.ServiceID = c.deviceID, 0
		}
		x.Unchecked = c.unchecked
		if a.Version == "" && had && (!a.Up || a.Kind == "bazarr") { // down, or it couldn't say: the version it last reported
			x.Version = p.Version
		}
		switch {
		case a.Up:
			x.Status, x.Fails = "up", 0
		case had && p.Status == "up" && !c.sure && (b.o.Quick || p.Fails+1 < b.o.DownAfter):
			// Failed once: still up, but say so.
			x.Status, x.Fails, x.Error = "up", p.Fails, a.Error
			if !b.o.Quick {
				x.Fails++
			}
			x.Issues = append(x.Issues, store.MediaIssue{Level: "warning", Source: "rackward", Message: "didn't answer: " + a.Error})
			x.Stats, x.Torrents, x.Scan = p.Stats, p.Torrents, p.Scan
		default:
			x.Status, x.Fails, x.Error = "down", p.Fails+1, a.Error
		}
		x.Since = p.Since
		if !had || p.Status != x.Status || x.Since.IsZero() {
			x.Since = b.now
		}
		// Where it keeps things; what it last said when this round didn't.
		if f := a.Folders; a.Up && (len(f.Roots)+len(f.SavePaths)+len(f.Sections)+len(f.Music) > 0) {
			x.Folders = &f
		} else if had && (!a.Up || a.Kind != "sabnzbd") { // SABnzbd always says; none is an answer
			x.Folders = p.Folders
		}
		x.Health = health(x)
		if had && p.Status != x.Status && !x.Unchecked { // not known to be up again: no news
			e := model.Event{DeviceID: x.DeviceID, Subject: "app:" + x.Name, Before: map[string]any{"status": p.Status},
				After: map[string]any{"status": x.Status, "error": x.Error}}
			if x.Status == "down" {
				e.Kind, e.Summary = model.EventMediaStageDown, fmt.Sprintf("%s (%s) is down: %s", x.Name, x.Kind, x.Error)
			} else {
				e.Kind, e.Summary = model.EventMediaStageUp, fmt.Sprintf("%s (%s) is answering again", x.Name, x.Kind)
			}
			if x.Kind == config.MediaCustom {
				e.Summary = x.Name + " is running again"
				if x.Status == "down" {
					e.Summary = x.Name + " is down: " + x.Error
				}
			}
			if x.ServiceID != 0 {
				e.ServiceID = fmt.Sprint(x.ServiceID)
			}
			b.emit(e)
		}
		if had && p.Version != "" && x.Version != "" && p.Version != x.Version {
			// Version history (M19, decision 0034): the app was updated.
			b.emit(model.Event{Kind: model.EventVersionChanged, DeviceID: x.DeviceID, Subject: "version:media:" + x.Name,
				Summary: fmt.Sprintf("%s: %s %s → %s", x.Name, x.Kind, p.Version, x.Version),
				Before:  map[string]any{"version": p.Version},
				After:   map[string]any{"version": x.Version, "kind": "app", "name": x.Kind}})
		}
		out = append(out, x)
	}
	return out
}

func issues(in []Issue) []store.MediaIssue {
	out := make([]store.MediaIssue, 0, len(in))
	for _, x := range in {
		out = append(out, store.MediaIssue{Level: x.Level, Source: x.Source, Message: x.Message})
	}
	return out
}

func stats(in []Stat) []store.MediaStat {
	out := make([]store.MediaStat, 0, len(in))
	for _, x := range in {
		out = append(out, store.MediaStat{Label: x.Label, Value: x.Value, Bad: x.Bad})
	}
	return out
}

func health(a store.MediaApp) string {
	if a.Status == "down" {
		return "down"
	}
	for _, i := range a.Issues {
		if i.Level == "error" {
			return "degraded"
		}
	}
	for _, s := range a.Stats {
		if s.Bad {
			return "degraded"
		}
	}
	return "ok"
}

// matchDevice finds the device whose address is the app's host, and the
// checked service on that device and port. An app reached by name rather
// than IP isn't matched (no DNS lookups, no guessing).
func matchDevice(rawURL string, inv Inventory) (string, int64) {
	host, port := hostPort(rawURL, 0)
	ip, err := netip.ParseAddr(host)
	if err != nil || inv.State == nil {
		return "", 0
	}
	dev := ""
	for _, a := range inv.State.Addresses {
		if x, err := netip.ParseAddr(a.IP); err == nil && x == ip {
			dev = a.DeviceID
			break
		}
	}
	if dev == "" {
		for _, d := range inv.State.Devices {
			if d.MgmtIP == host {
				dev = d.ID
				break
			}
		}
	}
	if dev == "" {
		return "", 0
	}
	for _, v := range inv.Services {
		if v.OnPort(dev, port) {
			return dev, v.ID
		}
	}
	return dev, 0
}

// aliases records the other addresses apps reach each app at (a port
// forward: Seerr → 10.0.1.106:7878 is Radarr, proven by Radarr's API
// key), and the checked services at those addresses. A check on an alias
// fails with the app, so alerts treat it as depending on the app.
func (b *builder) aliases(apps []store.MediaApp, inv Inventory) {
	idx := map[string]int{}
	for i, a := range apps {
		idx[a.Name] = i
	}
	for _, src := range b.s.Apps {
		for _, r := range src.Refs {
			t := b.s.resolve(r)
			if t == nil || r.Host == "" || r.Port == 0 {
				continue
			}
			h, p := appHostPort(t)
			if h == r.Host && p == r.Port {
				continue // its own address
			}
			hp := net.JoinHostPort(r.Host, strconv.Itoa(r.Port))
			a := &apps[idx[t.Name]]
			if !slices.Contains(a.Aliases, hp) {
				a.Aliases = append(a.Aliases, hp)
			}
		}
	}
	for i := range apps {
		a := &apps[i]
		for _, v := range inv.Services {
			h, p := hostPort(v.Check.Target, v.Port)
			if h == "" || v.ID == a.ServiceID {
				continue
			}
			if slices.Contains(a.Aliases, net.JoinHostPort(h, strconv.Itoa(p))) && !slices.Contains(a.AliasServices, v.ID) {
				a.AliasServices = append(a.AliasServices, v.ID)
			}
		}
		sort.Strings(a.Aliases)
		slices.Sort(a.AliasServices)
	}
}

// --- edges ---

func (b *builder) edges() []store.MediaEdge {
	seen := map[string]bool{}
	var out []store.MediaEdge
	add := func(from, to, role, detail string) {
		k := from + "|" + to + "|" + role
		if from == "" || to == "" || from == to || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, store.MediaEdge{From: from, To: to, Role: role, Detail: detail, LastSeen: b.now})
	}
	for _, a := range b.s.Apps {
		for _, r := range a.Refs {
			if t := b.s.resolve(r); t != nil {
				add(a.Name, t.Name, r.Role, r.Detail)
			}
		}
	}
	customEdges(b.s, b.next, add)
	// Files seen by two apps: an imported file FileFlows is working on, or
	// that an item of the media server plays.
	for arrName, items := range b.s.Items {
		for _, it := range items {
			for _, f := range b.s.FFFiles {
				if (it.File != "" && f.Rel == it.File) || (it.File == "" && it.Folder != "" && strings.HasPrefix(f.Rel, it.Folder+"/")) {
					add(arrName, f.App, "files", "FileFlows processes the files it imports")
				}
			}
		}
	}
	for _, r := range b.s.Requests {
		arr := b.s.arrFor(r)
		pi, ok := b.s.PlexItems[r.itemKey()]
		if arr == nil || !ok {
			continue
		}
		if it, ok := b.s.Items[arr.Name][r.ItemID]; ok && it.File != "" {
			for _, f := range pi.Files {
				if strings.HasSuffix(f, "/"+it.File) {
					add(arr.Name, pi.App, "files", b.player(pi.App)+" plays the files it imports")
				}
			}
		}
	}
	// File-evidence edges stay for a week after last seen (evidence comes and goes).
	for _, e := range b.prev.Edges {
		if e.Role == "files" && !seen[e.From+"|"+e.To+"|"+e.Role] && b.now.Sub(e.LastSeen) < 7*24*time.Hour &&
			b.s.app(e.From) != nil && b.s.app(e.To) != nil {
			seen[e.From+"|"+e.To+"|"+e.Role] = true
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		if out[i].To != out[j].To {
			return out[i].To < out[j].To
		}
		return out[i].Role < out[j].Role
	})
	return out
}

// --- requests ---

// placed is where a request is now.
type placed struct {
	stage, app string
	since      time.Time // a better "since" than now, if known
	progress   float64
	detail     string
	reason     string // why it is stuck (set = stuck now, whatever the time)
	why        string // what the app says holds it up (stuck only once it has taken too long)
	needs      []string
	waits      bool // it is up to someone to add it: never stuck, however long it takes
	// downloadPath: where the download client has the files, while they download or wait to be moved.
	downloadPath string
}

// read: the app answered this round (true for "" or an app not configured).
func (b *builder) read(app string) bool {
	a := b.s.app(app)
	return a == nil || a.Up
}

func (b *builder) down(app string) bool {
	a, ok := b.next[app]
	return ok && a.Status == "down"
}

func (b *builder) requests() []store.MediaRequest {
	var out []store.MediaRequest
	for _, r := range b.s.Requests {
		key := fmt.Sprintf("%s/%d", r.App, r.ID)
		p, had := b.prevReq[key]
		pl := b.place(r)
		x := store.MediaRequest{App: r.App, ID: r.ID, Type: r.Type, RequestedAt: r.Created, UpdatedAt: b.now,
			Stage: pl.stage, StageApp: pl.app, Progress: pl.progress, Detail: pl.detail, Title: p.Title, Year: p.Year,
			Steps: p.Steps, AvailableAt: p.AvailableAt, DownloadPath: pl.downloadPath, Held: pl.why != "", Waits: pl.waits}
		if r.Said != nil {
			x.Manager, x.ManagerPath = r.App, r.saidPage()
		}
		if r.Own && r.Ready { // it isn't looked for any more: what was known of it
			x.Manager, x.ManagerPath, x.Path = p.Manager, p.ManagerPath, p.Path
		}
		if arr := b.s.arrFor(r); arr != nil {
			x.Manager, x.ManagerPath = arr.Name, p.ManagerPath // still its page while the app is down
			if it, ok := b.s.Items[arr.Name][r.ItemID]; ok {
				x.ManagerPath = pageIn(arr.Kind, it.Slug)
				if it.Title != "" {
					x.Title, x.Year = it.Title, it.Year
				}
				if it.HasFile || it.Files > 0 {
					x.Path = libraryPath(it)
				}
			}
		}
		if x.Title == "" || x.Title == unnamed(r) {
			x.Title, x.Year = cmp.Or(r.Title, unnamed(r)), r.Year
		}
		out = append(out, b.settle(x, pl, p, had, r.App))
	}
	out = append(out, b.monitored()...)
	return out
}

// unnamed is what a request is called while no app says its title.
func unnamed(r Request) string { return fmt.Sprintf("%s request %d", r.Type, r.ID) }

// settle puts a request in its stage: blocked by a down app, held where it was while its app isn't read, since
// when, its steps, whether it is stuck, and the events that follow. home is the app it is at before anything is known.
func (b *builder) settle(x store.MediaRequest, pl placed, p store.MediaRequest, had bool, home string) store.MediaRequest {
	// An app it depends on being down holds it where it was: what that app
	// would say about it is unknown, so the stage isn't re-guessed.
	for _, n := range append([]string{pl.app}, pl.needs...) {
		if n != "" && b.down(n) {
			x.Blocked = n
			break
		}
	}
	// Not read this round (its app is down, or just failed once): keep
	// what was known rather than re-guess from a partial picture.
	unread := pl.stage == "" || !b.read(pl.app) || (had && !b.read(p.StageApp))
	switch {
	case had && (unread || x.Blocked != ""):
		x.Stage, x.StageApp, x.DownloadPath, x.Waits = p.Stage, p.StageApp, p.DownloadPath, p.Waits
	case x.Stage == "": // its app is down and nothing is known yet
		x.Stage, x.StageApp = StageSending, home
	}
	if x.Stage == StageAvailable || x.Stage == StageDeclined {
		x.Blocked = ""
	}
	switch {
	case had && p.Stage == x.Stage && !p.Since.IsZero():
		x.Since = p.Since
	case !had && !pl.since.IsZero() && !pl.since.After(b.now):
		x.Since = pl.since // first seen: the apps' own timestamp is better than "now"
	default:
		x.Since = b.now
	}
	if !had || p.Stage != x.Stage {
		x.Steps = append(slices.Clone(x.Steps), store.MediaStep{Stage: x.Stage, App: x.StageApp, At: x.Since})
	}
	if x.Stage == StageAvailable && x.AvailableAt.IsZero() {
		x.AvailableAt = b.now
	}
	x.Stuck, x.Reason = b.stuck(x, pl)
	if had && x.Stuck != p.Stuck && x.Stage != StageAvailable {
		b.requestEvent(x, p)
	}
	// Without a media server to ask, requests used to wait at "adding", at no app, for good (before decision 0089):
	// leaving that isn't news.
	waited := p.Stage == StageAdding && p.StageApp == ""
	if had && x.Stage == StageAvailable && p.Stage != StageAvailable && !waited {
		where := "playable in " + x.StageApp
		if a := b.s.app(x.StageApp); a != nil && !IsPlayer(a.Kind) {
			where = "ready to watch"
		}
		b.emit(model.Event{Kind: model.EventMediaRequestAvailable, Subject: "request:" + x.Key(),
			DeviceID: b.next[x.StageApp].DeviceID,
			Summary:  fmt.Sprintf("%s is %s (requested %s ago)", title(x), where, Human(b.now.Sub(x.RequestedAt))),
			Before:   map[string]any{"stage": p.Stage}, After: map[string]any{"stage": x.Stage}})
	}
	return x
}

// monitored lists the downloads the *arr apps found themselves: queue entries no request covers, one per download
// (a season pack is one), newest first and at most maxMonitored. They are followed like a request, from their queue
// stage on, with App the *arr app and ID the queue record's (decision 0086).
func (b *builder) monitored() []store.MediaRequest {
	covered := map[string]bool{}
	for _, r := range b.s.Requests {
		if arr := b.s.arrFor(r); arr != nil && r.HasServer {
			covered[fmt.Sprintf("%s/%d", arr.Name, r.ItemID)] = true
		}
	}
	type group struct {
		arr *AppState
		q   []QueueItem
	}
	var groups []*group
	for _, arr := range b.s.Apps {
		if !IsManager(arr.Kind) || !arr.Up {
			continue
		}
		byDL := map[string]*group{}
		for _, x := range b.s.Queue[arr.Name] {
			if covered[fmt.Sprintf("%s/%d", arr.Name, x.ItemID)] || x.ID == 0 {
				continue
			}
			k := x.DownloadID
			if k == "" {
				k = fmt.Sprintf("record-%d", x.ID)
			}
			g := byDL[k]
			if g == nil {
				g = &group{arr: arr}
				byDL[k] = g
				groups = append(groups, g)
			}
			g.q = append(g.q, x)
		}
	}
	added := func(g *group) time.Time {
		t := g.q[0].Added
		for _, x := range g.q {
			if !x.Added.IsZero() && (t.IsZero() || x.Added.Before(t)) {
				t = x.Added
			}
		}
		return t
	}
	sort.SliceStable(groups, func(i, j int) bool { return added(groups[i]).After(added(groups[j])) })
	if len(groups) > maxMonitored {
		groups = groups[:maxMonitored]
	}
	var out []store.MediaRequest
	for _, g := range groups {
		first := g.q[0]
		key := fmt.Sprintf("%s/%d", g.arr.Name, first.ID)
		p, had := b.prevReq[key]
		pl := b.inQueue(g.arr, g.q)
		typ := map[string]string{"radarr": "movie", "sonarr": "tv", "lidarr": "music", "chaptarr": "book"}[g.arr.Kind]
		x := store.MediaRequest{App: g.arr.Name, ID: first.ID, Type: typ, RequestedAt: added(g), UpdatedAt: b.now,
			Stage: pl.stage, StageApp: pl.app, Progress: pl.progress, Detail: pl.detail, Steps: p.Steps,
			AvailableAt: p.AvailableAt, DownloadPath: pl.downloadPath, Held: pl.why != "", Title: queueTitle(g.q, map[string]string{"lidarr": "albums", "chaptarr": "books"}[g.arr.Kind]), Year: first.Year,
			Manager: g.arr.Name, ManagerPath: pageIn(g.arr.Kind, first.Slug)}
		out = append(out, b.settle(x, pl, p, had, g.arr.Name))
	}
	return out
}

// maxMonitored caps the downloads no request covers, so a big queue doesn't bury the requests.
const maxMonitored = 60

// queueTitle names a download from its queue records: the movie, the series with its episode or how many, or the
// artist or author with the album or book, or how many (many: what they are called).
func queueTitle(q []QueueItem, many string) string {
	first := q[0]
	name := cmp.Or(first.Title, first.Release, fmt.Sprintf("download %d", first.ID))
	if first.By != "" {
		for _, x := range q {
			if x.ItemID != first.ItemID {
				return fmt.Sprintf("%s · %d %s", first.By, len(q), many)
			}
		}
		return first.By + " · " + name
	}
	if first.Season == 0 && first.Episode == 0 {
		return name
	}
	same := true
	for _, x := range q {
		if x.Season != first.Season || x.Episode != first.Episode {
			same = false
		}
	}
	if same {
		return fmt.Sprintf("%s · S%02dE%02d", name, first.Season, first.Episode)
	}
	return fmt.Sprintf("%s · %d episodes", name, len(q))
}

// pageIn is the path of a title's own page in Radarr / Sonarr / Lidarr / Chaptarr ("" when the app didn't say).
func pageIn(kind, slug string) string {
	if slug == "" {
		return ""
	}
	return "/" + map[string]string{"radarr": "movie", "sonarr": "series", "lidarr": "album", "chaptarr": "book"}[kind] + "/" + url.PathEscape(slug)
}

// libraryPath is where an item's file (a movie) or folder (a series) is, as its app names it.
func libraryPath(it ArrItem) string {
	rel := cmp.Or(it.File, it.Folder)
	if rel == "" || it.Root == "" {
		return ""
	}
	return path.Join(it.Root, rel)
}

func title(r store.MediaRequest) string {
	if r.Year > 0 {
		return fmt.Sprintf("%s (%d)", r.Title, r.Year)
	}
	return r.Title
}

func (b *builder) requestEvent(x, p store.MediaRequest) {
	e := model.Event{Subject: "request:" + x.Key(), DeviceID: b.next[x.StageApp].DeviceID,
		Before: map[string]any{"stage": p.Stage, "stuck": p.Stuck}, After: map[string]any{"stage": x.Stage, "stuck": x.Stuck,
			"app": x.StageApp, "reason": x.Reason}}
	if x.Stuck {
		e.Kind = model.EventMediaRequestStuck
		e.Summary = fmt.Sprintf("%s stuck at %s (%s): %s", title(x), x.Stage, x.StageApp, x.Reason)
	} else {
		e.Kind = model.EventMediaRequestUnstuck
		e.Summary = fmt.Sprintf("%s moving again: now %s", title(x), x.Stage)
	}
	b.emit(e)
}

// stuck: the request has an explicit problem, or has been at a stage longer
// than its threshold. A blocked request is held up by its app being down:
// that app's own alert covers it, so it's stuck only once the threshold passes.
func (b *builder) stuck(x store.MediaRequest, pl placed) (bool, string) {
	if pl.reason != "" && x.Blocked == "" {
		return true, pl.reason
	}
	if x.Blocked != "" {
		if limit := b.o.Stuck[Blocked]; limit > 0 {
			if d := b.now.Sub(b.next[x.Blocked].Since); d >= limit {
				return true, fmt.Sprintf("waiting on %s, down for %s", x.Blocked, Human(d))
			}
		}
	}
	limit, ok := b.o.Stuck[x.Stage]
	if !ok || limit <= 0 || x.Waits {
		return false, ""
	}
	if d := b.now.Sub(x.Since); d >= limit {
		why := fmt.Sprintf("%s for %s", x.Stage, Human(d))
		if x.Blocked != "" {
			why += " (" + x.Blocked + " is down)"
		} else if pl.why != "" {
			why += ": " + pl.why
		}
		return true, why
	}
	return false, ""
}

// place works out a request's stage from what every app reported.
func (b *builder) place(r Request) placed {
	s := b.s
	if r.Said != nil {
		return b.said(r)
	}
	switch r.Status {
	case 3:
		return placed{stage: StageDeclined, app: r.App, progress: -1}
	case 1:
		return placed{stage: StagePending, app: r.App, since: r.Created, progress: -1}
	}
	players := s.playersFor(r)
	if r.Own {
		if pl, all := b.ownStage(r); all {
			return pl
		}
	} else {
		if pi, ok := s.PlexItems[r.itemKey()]; ok && r.itemKey() != "" && pi.Playable &&
			(r.Type == "movie" || r.there()) {
			return placed{stage: StageAvailable, app: pi.App, progress: -1, detail: pi.Type}
		}
		if r.there() && len(players) == 0 { // no media server to ask: Seerr's word is all there is
			return placed{stage: StageAvailable, app: r.App, progress: -1}
		}
		if !r.HasServer {
			return placed{stage: StageSending, app: r.App, since: r.Updated, progress: -1, detail: "not sent to Sonarr/Radarr yet"}
		}
	}
	arr := s.arrFor(r)
	if arr == nil {
		return placed{stage: StageSending, app: r.App, since: r.Updated, progress: -1,
			reason: "Seerr sends it to a Sonarr/Radarr that isn't in media.apps"}
	}
	if !arr.Up {
		return placed{app: arr.Name, progress: -1} // stage unknown while it's down
	}
	it, ok := s.Items[arr.Name][r.ItemID]
	if !ok {
		return placed{stage: StageSending, app: arr.Name, since: r.Updated, progress: -1, detail: "not in " + arr.Name + " yet"}
	}
	indexers := b.indexerApps(arr.Name)
	// In the download queue?
	var q []QueueItem
	for _, x := range s.Queue[arr.Name] {
		if x.ItemID == it.ID {
			q = append(q, x)
		}
	}
	if len(q) > 0 {
		return b.inQueue(arr, q)
	}
	if !it.Available {
		what := "not released yet"
		if r.Type == "tv" {
			what = "no episodes aired yet"
		}
		return placed{stage: StageUnreleased, app: arr.Name, progress: -1, detail: what}
	}
	if !it.HasFile {
		pl := placed{stage: StageSearching, app: arr.Name, since: it.Added, progress: -1, needs: indexers}
		if r.Type == "tv" {
			pl.detail = fmt.Sprintf("%d of %d aired episodes downloaded", it.Files, it.Wanted)
		}
		return pl
	}
	// On disk: FileFlows next, if it has the file.
	for _, f := range s.FFFiles {
		match := f.Rel == it.File || (r.Type == "tv" && it.Folder != "" && strings.HasPrefix(f.Rel, it.Folder+"/"))
		if !match {
			continue
		}
		pl := placed{stage: StageProcessing, app: f.App, since: f.Since, progress: -1, detail: path.Base(f.Rel)}
		switch f.Status {
		case 0:
			pl.detail = "waiting in FileFlows"
		case 4:
			pl.reason = "FileFlows failed to process " + path.Base(f.Rel)
		}
		return pl
	}
	// Everything that aired is here and Seerr sees it in the media server; it calls a season done only after its last
	// episode (issue 39), also when that has no date yet (issue 95).
	// The media server's own list, where it was read, can say that some of them aren't there after all.
	pi, read := s.PlexItems[r.itemKey()]
	if r.Type == "tv" && r.MediaState == 4 && (it.Next.After(b.now) || it.ToCome) && (!read || pi.Playable && (pi.Episodes == 0 || pi.Episodes >= it.Files)) {
		what := "up to date, more episodes to come"
		if it.Next.After(b.now) {
			what = "up to date, next episode on " + it.Next.Local().Format("2 Jan")
		}
		return placed{stage: StageUnreleased, app: arr.Name, progress: -1, detail: what}
	}
	if len(players) == 0 {
		return placed{stage: StageAdding, app: r.App, progress: -1, detail: "waiting for Seerr to see it in the media server"}
	}
	return placed{stage: StageAdding, app: players[0].Name, progress: -1,
		detail: "waiting for " + playerName(players[0].Kind) + " to show it"}
}

// player is what the media server of that app is called.
func (b *builder) player(app string) string {
	if a := b.s.app(app); a != nil {
		return playerName(a.Kind)
	}
	return app
}

// inQueue places a request that has downloads in the *arr queue.
func (b *builder) inQueue(arr *AppState, q []QueueItem) placed {
	importing := false
	var size, left float64
	var first time.Time
	for _, x := range q {
		switch x.State {
		case "importPending", "importing", "importBlocked", "imported":
			importing = true
		}
		size += x.Size
		left += x.Left
		if first.IsZero() || x.Added.Before(first) {
			first = x.Added
		}
	}
	if importing {
		pl := placed{stage: StageImporting, app: arr.Name, progress: -1, detail: "waiting to be imported"}
		if len(q) > 1 {
			pl.detail = fmt.Sprintf("%d files waiting to be imported", len(q))
		}
		for _, x := range q {
			if x.TrackState == "warning" && x.Message != "" {
				pl.why = cmp.Or(pl.why, x.Message)
				pl.detail = pl.why
			}
		}
		for _, x := range q {
			if t, ok := b.s.Torrents[x.DownloadID]; ok && pl.downloadPath == "" {
				pl.downloadPath = t.Path
			}
			if x.TrackState == "error" || x.State == "importBlocked" {
				pl.reason = "import blocked"
				if x.Message != "" {
					pl.reason += ": " + x.Message
				}
			}
		}
		return pl
	}
	pl := placed{stage: StageDownloading, since: first, progress: -1}
	if size > 0 {
		pl.progress = 1 - left/size
	}
	for _, x := range q {
		t, ok := b.s.Torrents[x.DownloadID]
		if !ok {
			continue
		}
		pl.app = t.App
		pl.progress = t.Progress
		if pl.downloadPath == "" {
			pl.downloadPath = t.Path
		}
		switch t.State {
		case "error", "missingFiles":
			pl.reason = "the download client reports " + t.State
		case "stalledDL", "metaDL":
			pl.detail = "stalled: nobody is sending it"
			pl.why = pl.detail
		case "pausedDL", "stoppedDL":
			pl.detail = "paused"
		default:
			if t.Speed > 0 {
				pl.detail = speed(t.Speed)
			}
		}
		if t.Detail != "" {
			pl.detail = t.Detail
			if t.Held {
				pl.why = t.Detail
			}
		}
		if x.TrackState == "error" && pl.reason == "" {
			pl.reason = x.Message
		}
	}
	if pl.app == "" {
		// Not in any client's answer: the one that takes such a release, if it's set up.
		for _, d := range b.s.downloadersOf(arr.Name) {
			if p := q[0].Protocol; p == "" || (p == "usenet") == (d.Kind == "sabnzbd") {
				pl.app = d.Name
				break
			}
		}
	}
	return pl
}

// indexerApps: where an *arr's indexers come from (Prowlarr), for "blocked".
func (b *builder) indexerApps(arr string) []string {
	a := b.s.app(arr)
	if a == nil {
		return nil
	}
	var out []string
	for _, r := range a.Refs {
		if r.Role == "indexer" {
			if t := b.s.resolve(r); t != nil {
				out = append(out, t.Name)
			}
		}
	}
	return out
}

// Human is a short duration: "45 s", "12 min", "5 h", "3 days".
func Human(d time.Duration) string {
	switch {
	case d < 90*time.Second:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < 90*time.Minute:
		return fmt.Sprintf("%d min", int(d.Round(time.Minute).Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Round(time.Hour).Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}
