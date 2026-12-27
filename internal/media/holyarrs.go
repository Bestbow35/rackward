package media

// HolyArrs (decision 0153): one app that does what Seerr, Radarr, Sonarr, and
// Lidarr do. People ask in it, and it searches, has things downloaded, and
// keeps the library. It says itself where each ask is, so nothing has to be
// pieced together from several apps. A read-only key is enough.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/store"
)

const (
	holyHealthFile    = "health.json"
	holyChecksFile    = "checks.json"
	holyDisksFile     = "disks.json"
	holyFoldersFile   = "folders.json"
	holyClientsFile   = "downloaders.json"
	holySourcesFile   = "sources.json"
	holyServersFile   = "servers.json"
	holyDownloadsFile = "downloads.json"
	holyDecisionsFile = "decisions.json"
	holyAsksFile      = "asks.json"
	holyTitlesFile    = "library/titles.json"

	holyMaxAsks = 500 // it answers with its default number when asked for more
)

func holyBase(requests int) []endpoint {
	return []endpoint{{holyHealthFile, "/api/v1/health"}, {holyChecksFile, "/api/v1/health/checks"}, {holyDisksFile, "/api/v1/health/disks"},
		{holyFoldersFile, "/api/v1/library-folders"}, {holyClientsFile, "/api/v1/downloaders"}, {holySourcesFile, "/api/v1/sources"},
		{holyServersFile, "/api/v1/media-servers"}, {holyDownloadsFile, "/api/v1/downloads/view?limit=200"},
		{holyDecisionsFile, "/api/v1/needs-decision"}, {holyAsksFile, "/api/v1/asks?limit=" + strconv.Itoa(min(requests, holyMaxAsks))}}
}

var reHolyRead = regexp.MustCompile(`/api/v1/(health|health/checks|health/disks|library-folders|downloaders|sources|media-servers|downloads/view|needs-decision|asks|titles)$`)

// holyReads refuses any request that isn't one of the reads used here: a key made in its web page can do everything.
type holyReads struct{ next http.RoundTripper }

func (t holyReads) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || !reHolyRead.MatchString(r.URL.EscapedPath()) {
		return nil, errors.New("refused: not one of the HolyArrs reads Rackward uses")
	}
	return t.next.RoundTrip(r)
}

// holyError says what a failed first read means.
func holyError(err error) error {
	var se *httpx.StatusError
	switch {
	case !errors.As(err, &se):
		return err
	case se.Code == http.StatusUnauthorized:
		return errors.New("HolyArrs refused the key: make a new one") //nolint:staticcheck // shown to the user
	case se.Code == http.StatusForbidden:
		return errors.New("the key may not see the library's health: make it with an account that manages the library")
	case se.Code == http.StatusNotFound:
		return errNotHoly
	}
	return err
}

var errNotHoly = errors.New("that address doesn't answer as HolyArrs")

// --- wire types: what is kept of its answers. Who asked, who decided and what they wrote is dropped. ---

type holyHealth struct {
	Version string `json:"version"`
}

type holyChecks struct {
	Checks []struct {
		Kind      string `json:"kind"` // library_folder | disk_space | source | downloader | backups | update | …
		Subject   string `json:"subject,omitempty" scrub:"label"`
		State     string `json:"state"`               // ok | warning | error
		Confirmed string `json:"confirmed,omitempty"` // the same, once it has lasted
		Message   string `json:"message,omitempty" scrub:"label"`
	} `json:"checks"`
}

type holyDisks struct {
	Disks []struct {
		Path  string `json:"path" scrub:"root"`
		Free  int64  `json:"free_bytes"` // -1: not known
		Total int64  `json:"total_bytes"`
	} `json:"disks"`
}

type holyFolders struct {
	Folders []struct {
		ID    int64  `json:"id"`
		Kind  string `json:"kind"` // movie | show | artist
		Label string `json:"label,omitempty" scrub:"label"`
		Path  string `json:"path" scrub:"root"`
	} `json:"library_folders"`
}

// holyService is another app it uses. Only the address of its URL is kept: the rest can hold a key.
type holyService struct {
	Name      string `json:"name" scrub:"label"`
	Kind      string `json:"kind,omitempty"`
	URL       string `json:"url,omitempty"`
	State     string `json:"state,omitempty"`   // a source: enabled | paused | disabled
	Enabled   *bool  `json:"enabled,omitempty"` // a media server
	LastError string `json:"last_error,omitempty"`
}

func tidyServices(l []holyService) {
	for i := range l {
		l[i].URL = bareURL(l[i].URL)
		if l[i].LastError != "" { // that there is one is enough
			l[i].LastError = "failed"
		}
	}
}

// bareURL is the host and port of an address, "" when it has none.
func bareURL(raw string) string {
	h, p := hostPort(raw, 0)
	if h == "" {
		return ""
	}
	return "http://" + net.JoinHostPort(h, strconv.Itoa(p))
}

type holyClients struct {
	Downloaders []holyService `json:"downloaders"`
}

func (x *holyClients) tidy() { tidyServices(x.Downloaders) }

type holySources struct {
	Sources []holyService `json:"sources"`
}

func (x *holySources) tidy() { tidyServices(x.Sources) }

type holyServers struct {
	Servers []holyService `json:"media_servers"`
}

func (x *holyServers) tidy() { tidyServices(x.Servers) }

type holyDownload struct {
	ID         int64      `json:"id"` // 0: the download client's own, which HolyArrs has nothing to do with
	Phase      string     `json:"phase"`
	Text       string     `json:"text,omitempty" scrub:"label"`
	Progress   float64    `json:"progress"`
	TitleID    int64      `json:"title_id,omitempty"`
	Title      string     `json:"title" scrub:"label"`
	Year       *int       `json:"year,omitempty"`
	Kind       string     `json:"kind,omitempty"` // movie | show | artist
	Covers     string     `json:"covers,omitempty"`
	Album      string     `json:"album,omitempty" scrub:"label"`
	Downloader string     `json:"downloader,omitempty" scrub:"label"`
	Path       string     `json:"path,omitempty" scrub:"path"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
}

type holyDownloads struct {
	Downloads []holyDownload `json:"downloads"`
}

// tidy keeps the downloads that are still on their way.
func (x *holyDownloads) tidy() {
	x.Downloads = slices.DeleteFunc(x.Downloads, func(d holyDownload) bool { return d.ID == 0 || !holyActive(d.Phase) })
	for i := range x.Downloads {
		x.Downloads[i].Text = holyNameless(x.Downloads[i].Text)
	}
}

// holyActive: a refused import isn't, as a download keeps that for good, also once another copy has arrived. One that
// waits for a person needs a decision.
func holyActive(phase string) bool {
	return slices.Contains([]string{"waiting", "downloading", "stalled", "paused", "waiting_to_import", "importing", "needs_a_decision"}, phase)
}

// What it writes when a person ends something names that person.
var (
	reHolyBy      = regexp.MustCompile(`(?is)\b(turned down) by .* (on Needs a decision)`)
	reHolyByEnd   = regexp.MustCompile(`(?is)\b(marked failed|removed) by .*`)
	reHolyStopped = regexp.MustCompile(`(?is)\b(stopped looking) \(.*\)`)
)

// holyNameless is a reason of HolyArrs without the name of who decided.
func holyNameless(s string) string {
	s = reHolyBy.ReplaceAllString(s, "$1 $2")
	return reHolyStopped.ReplaceAllString(reHolyByEnd.ReplaceAllString(s, "$1"), "$1")
}

// holyDecisions has an item for each movie, episode, and track that waits for a person.
type holyDecisions struct {
	Items []holyDecision `json:"items"`
}

type holyDecision struct {
	Kind    string `json:"kind"`
	TitleID int64  `json:"title_id"`
	Album   string `json:"album,omitempty" scrub:"label"`
	Reason  string `json:"reason,omitempty" scrub:"label"`
}

func (x *holyDecisions) tidy() {
	for i := range x.Items {
		x.Items[i].Reason = holyNameless(x.Items[i].Reason)
	}
}

type holyAlbum struct {
	Name string `json:"name" scrub:"label"`
}

type holyAsk struct {
	ID          int64       `json:"id"`
	Kind        string      `json:"kind"` // movie | show | artist
	TmdbID      string      `json:"tmdb_id,omitempty" scrub:"guid"`
	Name        string      `json:"name" scrub:"label"`
	Albums      []holyAlbum `json:"albums,omitempty"`                    // of an artist, the ones asked for; none: all of them
	AlbumWords  string      `json:"album_words,omitempty" scrub:"label"` // those, in words
	Year        *int        `json:"year,omitempty"`
	State       string      `json:"state"` // asked | approved | turned_down | available
	TitleID     *int64      `json:"title_id,omitempty"`
	AskedAt     time.Time   `json:"asked_at"`
	DecidedAt   *time.Time  `json:"decided_at,omitempty"`
	AvailableAt *time.Time  `json:"available_at,omitempty"`
	FourK       bool        `json:"four_k,omitempty"`
	Problem     string      `json:"problem,omitempty" scrub:"label"` // why an approved one won't come: its title was deleted since
	Adding      bool        `json:"adding,omitempty"`
	Step        *struct {
		// searching | downloading | importing | waiting_on_admin | waiting (nothing found yet) | not_out | not_kept
		Kind   string     `json:"kind"`
		Text   string     `json:"text,omitempty" scrub:"label"`
		Failed bool       `json:"failed,omitempty"` // waiting: what was downloaded failed, all of it
		OutAt  *time.Time `json:"out_at,omitempty"`
	} `json:"step,omitempty"`
	Download *struct {
		Phase    string  `json:"phase"`
		Progress float64 `json:"progress"`
	} `json:"download,omitempty"`
}

// covers tells if something of a title is part of what was asked for: an artist can have an ask for each album, and
// downloads nobody asked for. One that doesn't say its album could be any.
func (x holyAsk) covers(title int64, album string) bool {
	if x.TitleID == nil || *x.TitleID != title {
		return false
	}
	return album == "" || len(x.Albums) == 0 || slices.Contains(x.Albums, holyAlbum{album})
}

func (x *holyAsks) tidy() {
	for i := range x.Asks {
		if st := x.Asks[i].Step; st != nil {
			st.Text = holyNameless(st.Text)
		}
	}
}

type holyAsks struct {
	Asks   []holyAsk `json:"asks"`
	Counts struct {
		Pending int `json:"pending"`
	} `json:"counts"`
	Total int `json:"total"`
}

type holyTitles struct {
	Titles []holyTitle `json:"titles"`
}

type holyTitle struct {
	Kind string `json:"kind"`
	Name string `json:"name" scrub:"label"`
	Year *int   `json:"year,omitempty"`
	IDs  struct {
		TMDB        string `json:"tmdb,omitempty" scrub:"guid"`
		TVDB        string `json:"tvdb,omitempty" scrub:"guid"`
		TVmaze      string `json:"tvmaze,omitempty" scrub:"guid"`
		IMDb        string `json:"imdb,omitempty" scrub:"guid"`
		MusicBrainz string `json:"musicbrainz,omitempty" scrub:"guid"`
	} `json:"ids"`
	Kept     bool   `json:"keep_up_to_date"`
	Out      bool   `json:"gate_open"` // it may be looked for
	FolderID int64  `json:"library_folder_id,omitempty"`
	Folder   string `json:"folder_path,omitempty" scrub:"path"`
	Size     int64  `json:"size_bytes"`
	Slots    []struct {
		State string `json:"state"`
		File  *struct {
			RelativePath string `json:"RelativePath" scrub:"path"`
			State        string `json:"State"` // present | missing | gone | replaced
		} `json:"file,omitempty"`
	} `json:"slots,omitempty"` // a movie's
	Show   *holyParts `json:"show,omitempty"`
	Artist *holyParts `json:"artist,omitempty"`
}

// holyParts counts a show's episodes, or an artist's tracks.
type holyParts struct {
	InLibrary int `json:"in_library"`
	Missing   int `json:"missing"` // out, kept up to date, no file yet
}

func holyWireType(file string) any {
	switch file {
	case holyHealthFile:
		return &holyHealth{}
	case holyChecksFile:
		return &holyChecks{}
	case holyDisksFile:
		return &holyDisks{}
	case holyFoldersFile:
		return &holyFolders{}
	case holyClientsFile:
		return &holyClients{}
	case holySourcesFile:
		return &holySources{}
	case holyServersFile:
		return &holyServers{}
	case holyDownloadsFile:
		return &holyDownloads{}
	case holyDecisionsFile:
		return &holyDecisions{}
	case holyAsksFile:
		return &holyAsks{}
	case holyTitlesFile:
		return &holyTitles{}
	}
	return nil
}

// --- parsing ---

// holyKinds: the kinds of title HolyArrs has (a library item's type is the same word), what a request for one is
// called, and the word for several.
var holyKinds = map[string]struct{ request, label string }{
	"movie":  {"movie", "movies"},
	"show":   {"tv", "shows"},
	"artist": {"music", "music"},
}

func (s *Snapshot) parseHolyArrs(st *AppState, f map[string][]byte) error {
	st.TakesRequests = true
	if err := decode(f, holyHealthFile, &holyHealth{}, func(v *holyHealth) { st.Version = strings.TrimPrefix(v.Version, "v") }); err != nil {
		return err
	}
	if st.Version == "" { // another app's page, or a proxy's
		return errNotHoly
	}
	if err := decode(f, holyChecksFile, &holyChecks{}, func(v *holyChecks) {
		for _, x := range v.Checks {
			level := cmp.Or(x.Confirmed, x.State)
			if level != "warning" && level != "error" {
				continue
			}
			if x.Kind == "update" {
				level = "info"
			}
			st.Issues = append(st.Issues, Issue{Level: level, Source: x.Subject, Message: x.Message})
		}
	}); err != nil {
		return err
	}
	if err := decode(f, holyFoldersFile, &holyFolders{}, func(v *holyFolders) {
		for _, x := range v.Folders {
			root := strings.TrimSuffix(slashes(x.Path), "/")
			if _, ok := holyKinds[x.Kind]; root == "" || !ok {
				continue
			}
			st.Folders.Roots = append(st.Folders.Roots, root)
			if x.Kind == "artist" {
				st.Folders.Music = append(st.Folders.Music, root)
				continue
			}
			st.Folders.Sections = append(st.Folders.Sections, store.MediaSection{Key: strconv.FormatInt(x.ID, 10), Title: cmp.Or(x.Label, root),
				Type: x.Kind, Roots: []string{root}})
		}
	}); err != nil {
		return err
	}
	if err := decode(f, holyDisksFile, &holyDisks{}, func(v *holyDisks) {
		for _, x := range v.Disks {
			if x.Free >= 0 && x.Total > 0 {
				st.Folders.Disks = append(st.Folders.Disks, store.MediaDisk{Path: strings.TrimSuffix(slashes(x.Path), "/"), Free: x.Free, Total: x.Total})
			}
		}
	}); err != nil {
		return err
	}
	clients, err := holyRefs(st, f)
	if err != nil {
		return err
	}
	decide, decisions := map[string]int{}, []holyDecision{} // one for each title and album: a pack has an item for each episode
	if err := decode(f, holyDecisionsFile, &holyDecisions{}, func(v *holyDecisions) {
		for _, x := range v.Items {
			if !slices.ContainsFunc(decisions, func(d holyDecision) bool { return d.TitleID == x.TitleID && d.Album == x.Album }) {
				decisions = append(decisions, x)
				decide[x.Kind]++
			}
		}
	}); err != nil {
		return err
	}
	if err := s.parseHolyRequests(st, f, clients, decisions); err != nil {
		return err
	}
	holyCounts(st, decide, "needing a decision")
	return nil
}

// holyCounts adds a figure for each kind of title there is one of.
func holyCounts(st *AppState, n map[string]int, what string) {
	for _, kind := range []string{"movie", "show", "artist"} {
		if n[kind] > 0 {
			st.Stats = append(st.Stats, Stat{Label: holyKinds[kind].label + " " + what, Value: strconv.Itoa(n[kind])})
		}
	}
}

// holyRefs notes the apps it uses, and returns its download clients by the name it has for them.
func holyRefs(st *AppState, f map[string][]byte) (map[string]Ref, error) {
	clients := map[string]Ref{}
	seen := map[string]bool{}
	add := func(role, detail string, x holyService) Ref {
		h, p := hostPort(x.URL, 0)
		r := Ref{Role: role, Host: h, Port: p, Detail: detail}
		if k := role + " " + net.JoinHostPort(h, strconv.Itoa(p)); h != "" && !seen[k] { // one Prowlarr has many indexers
			seen[k] = true
			st.Refs = append(st.Refs, r)
		}
		return r
	}
	if err := decode(f, holyClientsFile, &holyClients{}, func(v *holyClients) {
		for _, x := range v.Downloaders {
			clients[x.Name] = add("download", "its download client", x)
		}
	}); err != nil {
		return nil, err
	}
	if err := decode(f, holySourcesFile, &holySources{}, func(v *holySources) {
		for _, x := range v.Sources {
			if x.State != "disabled" {
				add("indexer", "it searches the indexers through it", x)
			}
		}
	}); err != nil {
		return nil, err
	}
	err := decode(f, holyServersFile, &holyServers{}, func(v *holyServers) {
		for _, x := range v.Servers {
			if x.Enabled != nil && !*x.Enabled {
				continue
			}
			add("library", "its media server", x)
			if x.LastError != "" {
				st.Issues = append(st.Issues, Issue{Level: "warning", Source: x.Name, Message: "it couldn't reach this media server the last time it tried"})
			}
		}
	})
	return clients, err
}

// parseHolyRequests: what people asked for, then the downloads nobody asked for. Those have their number as a negative
// one, which no ask has. decisions says why a title, or an album of it, needs one.
func (s *Snapshot) parseHolyRequests(st *AppState, f map[string][]byte, clients map[string]Ref, decisions []holyDecision) error {
	var downloads []holyDownload
	if err := decode(f, holyDownloadsFile, &holyDownloads{}, func(v *holyDownloads) { downloads = v.Downloads }); err != nil {
		return err
	}
	queue := map[string]int{}
	for _, d := range downloads {
		queue[d.Kind]++
	}
	var asked []holyAsk // the approved ones
	if err := decode(f, holyAsksFile, &holyAsks{}, func(v *holyAsks) {
		for _, x := range v.Asks {
			k, ok := holyKinds[x.Kind]
			if !ok {
				continue
			}
			tmdb, _ := strconv.Atoi(x.TmdbID)
			var reason string
			if i := slices.IndexFunc(decisions, func(d holyDecision) bool { return x.covers(d.TitleID, d.Album) }); i >= 0 {
				reason = decisions[i].Reason
			}
			at := x.place(reason)
			r := Request{App: st.Name, ID: int(x.ID), Type: k.request, Title: x.Name, Year: deref(x.Year), Status: 2, Created: x.AskedAt,
				Updated: x.AskedAt, TmdbID: tmdb, Is4K: x.FourK, Said: &at}
			if len(x.Albums) > 0 {
				r.Title += " · " + cmp.Or(x.AlbumWords, x.Albums[0].Name)
			}
			if x.DecidedAt != nil {
				r.Updated = *x.DecidedAt
			}
			switch x.State {
			case "asked":
				r.Status = 1
			case "turned_down":
				r.Status = 3
			case "approved":
				asked = append(asked, x)
				// the newest that is on its way
				if i := slices.IndexFunc(downloads, func(d holyDownload) bool { return x.covers(d.TitleID, d.Album) }); i >= 0 {
					r.Client = clients[downloads[i].Downloader]
					at.downloadPath = holyDownloadPath(at.stage, downloads[i])
				}
			}
			s.Requests = append(s.Requests, r)
		}
		st.Stats = append(st.Stats, Stat{Label: "requests", Value: strconv.Itoa(max(v.Total, len(v.Asks)))})
		if v.Counts.Pending > 0 {
			st.Stats = append(st.Stats, Stat{Label: "waiting for approval", Value: strconv.Itoa(v.Counts.Pending)})
		}
	}); err != nil {
		return err
	}
	holyCounts(st, queue, "in queue")
	n := 0
	for _, d := range downloads { // newest first
		k, ok := holyKinds[d.Kind]
		if !ok || n == maxMonitored || slices.ContainsFunc(asked, func(x holyAsk) bool { return x.covers(d.TitleID, d.Album) }) {
			continue
		}
		n++
		why := d.Text
		if i := slices.IndexFunc(decisions, func(x holyDecision) bool { return x.TitleID == d.TitleID && x.Album == d.Album }); i >= 0 {
			why = cmp.Or(decisions[i].Reason, why)
		}
		at := holyPhase(placed{progress: -1}, d.Phase, d.Progress, why)
		at.downloadPath = holyDownloadPath(at.stage, d)
		r := Request{App: st.Name, ID: -int(d.ID), Type: k.request, Title: d.Title, Year: deref(d.Year), Status: 2, Client: clients[d.Downloader], Said: &at}
		if part := cmp.Or(d.Album, d.Covers); part != "" {
			r.Title += " · " + part
		}
		if d.StartedAt != nil {
			r.Created, r.Updated, at.since = *d.StartedAt, *d.StartedAt, *d.StartedAt
		}
		s.Requests = append(s.Requests, r)
	}
	return nil
}

func deref(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}

// holyDownloadPath: where the files are, while they download or wait to be moved.
func holyDownloadPath(stage string, d holyDownload) string {
	if stage == StageDownloading || stage == StageImporting {
		return d.Path
	}
	return ""
}

// place is where an ask is, in HolyArrs' own words; decide is why its title needs a decision, "" when it doesn't. The app
// is filled in by said.
func (x holyAsk) place(decide string) placed {
	at := placed{stage: StageSending, since: x.AskedAt, progress: -1}
	if x.DecidedAt != nil {
		at.since = *x.DecidedAt
	}
	switch x.State {
	case "asked":
		return placed{stage: StagePending, since: x.AskedAt, progress: -1}
	case "turned_down":
		return placed{stage: StageDeclined, progress: -1}
	case "available":
		return placed{stage: StageAvailable, progress: -1}
	}
	refused := x.Download != nil && x.Download.Phase == "import_refused" // an older download's, unless the step waits for a person
	switch {
	case x.Problem != "":
		at.reason = x.Problem
		return at
	case x.Adding:
		at.detail = "being added to its library"
		return at
	case x.TitleID == nil:
		at.reason = "it was approved, but never added to its library"
		return at
	case x.Step == nil && (x.Download == nil || refused): // nothing left to get: it is about to be ready
		return at
	case x.Step == nil:
		return holyPhase(placed{progress: -1}, x.Download.Phase, x.Download.Progress, "")
	}
	switch x.Step.Kind {
	case "searching":
		at.stage, at.detail = StageSearching, x.Step.Text
	case "waiting":
		none := "nothing found yet"
		if x.Step.Failed {
			none = "the download failed, so it is looked for again"
		}
		at.stage, at.detail = StageSearching, cmp.Or(x.Step.Text, none)
		at.why = at.detail
	case "not_out":
		at.stage, at.detail = StageUnreleased, "not released yet"
		if x.Step.OutAt != nil {
			at.detail = "out on " + x.Step.OutAt.Format(time.DateOnly)
		}
	case "not_kept":
		at.waits, at.detail = true, "it isn't kept up to date in HolyArrs, so nothing looks for it"
	case "waiting_on_admin":
		if refused || x.Download != nil && x.Download.Phase == "needs_a_decision" {
			return holyPhase(placed{progress: -1}, x.Download.Phase, 0, decide)
		}
		at.stage, at.reason = StageSearching, cmp.Or(decide, holyDecide)
	case "downloading", "importing":
		if x.Download != nil && !refused {
			return holyPhase(placed{progress: -1}, x.Download.Phase, x.Download.Progress, x.Step.Text)
		}
		return placed{stage: map[string]string{"downloading": StageDownloading, "importing": StageImporting}[x.Step.Kind], progress: -1}
	default: // a step this version doesn't know
		at.detail = x.Step.Text
	}
	return at
}

const holyDecide = "it needs a decision in HolyArrs"

// holyPhase puts a download in its stage. why is what HolyArrs says about it.
func holyPhase(at placed, phase string, progress float64, why string) placed {
	at.stage = StageDownloading
	switch phase {
	case "waiting":
		at.progress, at.detail = 0, "waiting in the download client"
	case "downloading":
		at.progress = min(max(progress, 0), 1)
	case "stalled", "paused":
		at.progress = min(max(progress, 0), 1)
		at.detail = cmp.Or(why, fmt.Sprintf("the download is %s", phase))
		at.why = at.detail
	case "waiting_to_import":
		at.stage, at.detail = StageImporting, "waiting to be imported"
	case "importing":
		at.stage = StageImporting
	case "needs_a_decision", "import_refused":
		at.stage, at.reason = StageImporting, cmp.Or(why, holyDecide)
	}
	return at
}

// said places a request whose app says itself where it is. A download is at its download client, when that is on the page.
func (b *builder) said(r Request) placed {
	at := *r.Said
	at.app = r.App
	if at.stage == StageDownloading {
		if c := b.s.resolve(r.Client, downloaderKinds...); c != nil {
			at.app = c.Name
		}
	}
	return at
}

// saidPage is the page of its title in HolyArrs, "" when it can't be told.
func (r Request) saidPage() string {
	kind := map[string]string{"movie": "movie", "tv": "show"}[r.Type]
	if kind == "" || r.TmdbID <= 0 {
		return ""
	}
	return "/title/" + kind + "/" + strconv.Itoa(r.TmdbID)
}

// holyItems are the titles in its library.
func holyItems(f map[string][]byte) (items []store.MediaItem, read bool, err error) {
	roots := map[int64]string{}
	if err := decode(f, holyFoldersFile, &holyFolders{}, func(v *holyFolders) {
		for _, x := range v.Folders {
			roots[x.ID] = strings.TrimSuffix(slashes(x.Path), "/")
		}
	}); err != nil {
		return nil, false, err
	}
	err = decode(f, holyTitlesFile, &holyTitles{}, func(v *holyTitles) {
		read = true
		items = make([]store.MediaItem, 0, len(v.Titles))
		for _, x := range v.Titles {
			if _, ok := holyKinds[x.Kind]; ok {
				items = append(items, x.item(roots[x.FolderID]))
			}
		}
	})
	return items, read, err
}

func (x holyTitle) item(root string) store.MediaItem {
	it := store.MediaItem{Type: x.Kind, Title: x.Name, Year: deref(x.Year), Root: root, Size: x.Size, Monitor: x.Kept}
	if x.Kind == "movie" {
		it.IDs, it.Released = x.catalogIDs(), x.Out
		held := false
		for _, s := range x.Slots {
			held = held || s.State == "in_library" || s.State == "better_wanted"
			if s.File != nil && s.File.State == "present" && s.File.RelativePath != "" {
				if p := slashes(s.File.RelativePath); !slices.Contains(it.Paths, p) {
					it.Paths = append(it.Paths, p)
				}
			}
		}
		if it.Files = len(it.Paths); it.Files == 0 && held {
			it.Files = 1
		}
		return it
	}
	parts := x.Show
	if x.Kind == "artist" {
		parts = x.Artist
		if x.IDs.MusicBrainz != "" {
			it.IDs = []string{"mbid:" + x.IDs.MusicBrainz}
		}
	} else {
		it.IDs = x.catalogIDs()
	}
	if parts != nil {
		it.Files, it.Episodes = parts.InLibrary, parts.InLibrary+parts.Missing
	}
	it.Released = it.Episodes > 0
	folder := slashes(x.Folder)
	if strings.HasPrefix(folder, "/") {
		folder = relTo(folder, root)
	}
	if folder != "" {
		it.Paths = []string{folder}
	}
	return it
}

// catalogIDs are a movie's or show's. HolyArrs itself doesn't trust a show's TMDB ID that is the same number as its TVDB
// or TVmaze ID: that is one copied into the wrong field.
func (x holyTitle) catalogIDs() []string {
	tmdb, _ := strconv.Atoi(x.IDs.TMDB)
	tvdb, _ := strconv.Atoi(x.IDs.TVDB)
	if x.Kind == "show" && (x.IDs.TMDB == x.IDs.TVDB || x.IDs.TMDB == x.IDs.TVmaze) {
		tmdb = 0
	}
	return ids(tmdb, tvdb, x.IDs.IMDb)
}

// identifyHolyArrs: its sign-in page asks this before anyone is signed in, and nothing else answers like it.
func identifyHolyArrs(state, login []byte) bool {
	var v struct {
		NeedsSetup  *bool    `json:"needs_setup"`
		MinPassword *int     `json:"min_password_length"`
		Ways        []string `json:"ways"`
	}
	m := reTitle.FindSubmatch(login)
	return json.Unmarshal(state, &v) == nil && v.NeedsSetup != nil && v.MinPassword != nil && v.Ways != nil &&
		m != nil && strings.TrimSpace(string(m[1])) == "HolyArrs"
}
