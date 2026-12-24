package media

// Tofa (decision 0126): a media server. It takes a read-only API key, and its
// documentation says of each admin read whether such a key may call it. What
// isn't promised is asked for and done without when refused. The requests
// people make in it are in tofa_requests.go (decision 0127).

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/store"
)

const (
	tofaInfoFile      = "info.json"
	tofaLibrariesFile = "libraries.json"
	tofaPlayingFile   = "playing.json"
	tofaUpdateFile    = "update.json"
	tofaStatusDir     = "scan/"
	tofaRunsDir       = "runs/"

	tofaPage     = 1000 // files per request
	tofaMaxPages = 400  // 400 000 files: beyond that something is wrong
	// tofaScanWait: a key that may not see a running scan isn't tried again before this.
	tofaScanWait = 30 * time.Minute
)

func tofaBase() []endpoint {
	return []endpoint{{tofaInfoFile, "/api/v1/system/info"}, {tofaLibrariesFile, "/api/v1/libraries?all=true&stats=true"},
		{tofaPlayingFile, "/api/v1/system/activity/now-playing"}, {tofaUpdateFile, "/api/v1/updates/status"}}
}

var reTofaRead = regexp.MustCompile(`/api/v1/(system/info|system/activity/now-playing|updates/status|libraries|libraries/[0-9A-Fa-f-]{36}/scan/(status|runs)|media/files|requests)$`)

// tofaReads refuses any request that isn't one of the reads used here.
type tofaReads struct{ next http.RoundTripper }

func (t tofaReads) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || !reTofaRead.MatchString(r.URL.EscapedPath()) {
		return nil, errors.New("refused: not one of the Tofa reads Rackward uses")
	}
	return t.next.RoundTrip(r)
}

// tofaError says what a failed first read means.
func tofaError(err error) error {
	var se *httpx.StatusError
	switch {
	case !errors.As(err, &se):
		return err
	case se.Code == http.StatusUnauthorized:
		return errors.New("Tofa refused the key: make a new one under Admin → Settings → API") //nolint:staticcheck // shown to the user
	case se.Code == http.StatusNotFound:
		return errors.New("that address doesn't answer as Tofa")
	}
	return err
}

// mayRefuse: Tofa may keep this from a read-only key, or an older one not have it.
func mayRefuse(err error) bool {
	var se *httpx.StatusError
	return errors.As(err, &se) && (se.Code == http.StatusForbidden || se.Code == http.StatusNotFound)
}

// --- wire types: what is kept of its answers. Who watches what, and where from, is dropped. ---

type tofaInfo struct {
	Version  string `json:"version"`
	ServerID string `json:"server_id,omitempty" scrub:"serial"`
	Requests bool   `json:"requests_available,omitempty"` // people can ask for titles in it
}

type tofaLibraries []struct {
	ID          string   `json:"id"`
	Name        string   `json:"name" scrub:"label"`
	MediaType   string   `json:"media_type"`             // movie | tv | other
	LibraryKind string   `json:"library_kind,omitempty"` // the same, or mixed
	Path        string   `json:"path,omitempty" scrub:"root"`
	Paths       []string `json:"paths,omitempty" scrub:"root"`
	Stats       *struct {
		TotalSize int64 `json:"total_size_bytes"`
	} `json:"stats,omitempty"`
	Watcher *struct {
		State string `json:"state"` // active | degraded | unavailable | disabled
	} `json:"watcher,omitempty"`
}

// tofaPlaying: only how many sessions there are.
type tofaPlaying struct {
	Sessions []struct{} `json:"sessions"`
}

type tofaUpdate struct {
	State   string `json:"state"`
	Version string `json:"version,omitempty"`
}

type tofaRun struct {
	Result  string `json:"result"` // completed | failed | cancelled
	EndedAt string `json:"ended_at,omitempty"`
}

type tofaRuns []tofaRun

type tofaScan struct {
	Phase     string   `json:"phase"`
	Processed int      `json:"processed"`
	Total     int      `json:"total"`
	LastScan  *tofaRun `json:"last_scan,omitempty"`
	Readiness struct {
		Problem string `json:"problem,omitempty"` // folder_unreachable | scan_failed
	} `json:"readiness"`
}

// running: the phases of a scan that hasn't ended.
func (x tofaScan) running() bool {
	return slices.Contains([]string{"discovering", "scanning", "fetching_metadata", "fetching_ratings"}, x.Phase)
}

// percent is how far it is. Only the scan itself says so.
func (x tofaScan) percent() *int {
	if x.Phase != "scanning" || x.Total <= 0 {
		return nil
	}
	return percent(100 * float64(x.Processed) / float64(x.Total))
}

type tofaFile struct {
	MediaFileID   string `json:"media_file_id"`
	MediaID       string `json:"media_id"`
	MediaType     string `json:"media_type"`
	Title         string `json:"title" scrub:"label"`
	Available     bool   `json:"available"`
	EpisodeID     string `json:"episode_id,omitempty"`
	SeasonNumber  *int   `json:"season_number,omitempty"`
	EpisodeNumber *int   `json:"episode_number,omitempty"`
	TmdbID        int    `json:"tmdb_id,omitempty" scrub:"id"`
	TvdbID        string `json:"tvdb_id,omitempty" scrub:"guid"`
	ImdbID        string `json:"imdb_id,omitempty" scrub:"guid"`
}

// is reports the type a file counts as in a library section of type typ. A mixed library is read as one of each.
func (x tofaFile) is(typ string) bool {
	switch x.MediaType {
	case "movie":
		return typ == "movie"
	case "other":
		return false
	}
	return typ == "show"
}

// episode names the episode a file holds, the same for two versions of it.
func (x tofaFile) episode() string {
	if x.SeasonNumber != nil && x.EpisodeNumber != nil {
		return fmt.Sprintf("%d/%d", *x.SeasonNumber, *x.EpisodeNumber)
	}
	return cmp.Or(x.EpisodeID, x.MediaFileID)
}

type tofaFiles struct {
	Items     []tofaFile `json:"items"`
	NextAfter string     `json:"next_after,omitempty"`
}

func tofaWireType(file string) any {
	switch file {
	case tofaInfoFile:
		return &tofaInfo{}
	case tofaLibrariesFile:
		return &tofaLibraries{}
	case tofaPlayingFile:
		return &tofaPlaying{}
	case tofaUpdateFile:
		return &tofaUpdate{}
	case tofaRequestsFile:
		return &tofaRequests{}
	}
	switch {
	case strings.HasPrefix(file, tofaStatusDir):
		return &tofaScan{}
	case strings.HasPrefix(file, tofaRunsDir):
		return &tofaRuns{}
	case strings.HasPrefix(file, "library/section-"):
		return &tofaFiles{}
	}
	return nil
}

// --- reading ---

// tofaScans reads each movie and TV library's scan: how it goes, or, when the
// key may not see that, how the last one ended.
func (f *Fetcher) tofaScans(ctx context.Context, s *Source, w *raw) (warns []string) {
	b, _ := f.fetched(w, s.Name+"/"+tofaLibrariesFile)
	var libs tofaLibraries
	if json.Unmarshal(b, &libs) != nil {
		return nil // not read: said already
	}
	for _, l := range libs {
		if len(tofaTypes(l.LibraryKind, l.MediaType)) == 0 {
			continue
		}
		base := "/api/v1/libraries/" + url.PathEscape(l.ID) + "/scan/"
		if !time.Now().Before(s.noScanUntil) {
			err := f.get(ctx, s, w, tofaStatusDir+l.ID+".json", base+"status")
			if err == nil {
				continue
			}
			if !mayRefuse(err) {
				return []string{err.Error()} // one is enough: the others would take as long to fail
			}
			s.noScanUntil = time.Now().Add(tofaScanWait)
		}
		if err := f.get(ctx, s, w, tofaRunsDir+l.ID+".json", base+"runs"); err != nil && !mayRefuse(err) {
			return []string{err.Error()}
		}
	}
	return nil
}

// tofaLibrary pages through the files of each movie and TV library.
func (f *Fetcher) tofaLibrary(ctx context.Context, s *Source, w *raw, sections []store.MediaSection) error {
	if _, ok := f.fetched(w, s.Name+"/"+tofaLibrariesFile); !ok {
		return errors.New("the list of libraries wasn't read")
	}
	read := map[string]bool{} // a mixed library is two sections
	for _, sec := range sections {
		if read[sec.Key] {
			continue
		}
		read[sec.Key] = true
		after := ""
		for page := 0; ; page++ {
			if page == tofaMaxPages {
				return fmt.Errorf("library %s has more than %d files", sec.Title, tofaPage*tofaMaxPages)
			}
			q := url.Values{"library_id": {sec.Key}, "limit": {strconv.Itoa(tofaPage)}}
			if after != "" {
				q.Set("after", after)
			}
			file := tofaPageFile(sec.Key, page)
			if err := f.getWith(ctx, s.slow, s, w, file, "/api/v1/media/files?"+q.Encode()); err != nil {
				return err
			}
			b, _ := f.fetched(w, s.Name+"/"+file)
			var v tofaFiles
			if err := json.Unmarshal(b, &v); err != nil {
				return err
			}
			if v.NextAfter == "" {
				break
			}
			if v.NextAfter == after {
				return fmt.Errorf("the list of library %s doesn't end", sec.Title)
			}
			after = v.NextAfter
		}
	}
	return nil
}

func tofaPageFile(library string, page int) string {
	return fmt.Sprintf("library/section-%s-%03d.json", library, page)
}

// --- parsing ---

// tofaTypes is what a library is read as: none for one of other videos.
func tofaTypes(kind, mediaType string) []string {
	switch cmp.Or(kind, mediaType) {
	case "movie":
		return []string{"movie"}
	case "tv":
		return []string{"show"}
	case "mixed":
		return []string{"movie", "show"}
	}
	return nil
}

func (s *Snapshot) parseTofa(st *AppState, f map[string][]byte) error {
	name := playerName(config.MediaTofa)
	if err := decode(f, tofaInfoFile, &tofaInfo{}, func(v *tofaInfo) {
		st.Version = strings.TrimPrefix(v.Version, "v")
		s.p.machine[st.Name] = v.ServerID
		st.TakesRequests = v.Requests
	}); err != nil {
		return err
	}
	if st.Version == "" { // another app's page, or a proxy's
		return fmt.Errorf("that address doesn't answer as %s", name)
	}
	issue := func(level, format string, a ...any) {
		st.Issues = append(st.Issues, Issue{Level: level, Source: name, Message: fmt.Sprintf(format, a...)})
	}
	titles := map[string]string{}
	if err := decode(f, tofaLibrariesFile, &tofaLibraries{}, func(v *tofaLibraries) {
		st.Stats = append(st.Stats, Stat{Label: "libraries", Value: strconv.Itoa(len(*v))})
		for _, l := range *v {
			titles[l.ID] = l.Name
			var roots []string
			for _, p := range append([]string{l.Path}, l.Paths...) {
				if p = strings.TrimSuffix(slashes(p), "/"); p != "" && !slices.Contains(roots, p) {
					roots = append(roots, p)
				}
			}
			st.Roots = append(st.Roots, roots...)
			if l.Watcher != nil && l.Watcher.State == "unavailable" {
				issue("warning", "it can't watch the folders of %s: new files show up only when it scans", l.Name)
			}
			types := tofaTypes(l.LibraryKind, l.MediaType)
			for _, t := range types {
				sec := store.MediaSection{Key: l.ID, Title: l.Name, Type: t, Roots: roots}
				if l.Stats != nil && len(types) == 1 { // of a mixed library nobody says how much is movies
					sec.Size = l.Stats.TotalSize
				}
				s.p.sections[st.Name] = append(s.p.sections[st.Name], sec)
				st.Folders.Sections = append(st.Folders.Sections, sec)
			}
		}
	}); err != nil {
		return err
	}
	if err := decode(f, tofaPlayingFile, &tofaPlaying{}, func(v *tofaPlaying) {
		st.Stats = append(st.Stats, Stat{Label: "playing", Value: strconv.Itoa(len(v.Sessions))})
	}); err != nil {
		return err
	}
	if err := decode(f, tofaUpdateFile, &tofaUpdate{}, func(v *tofaUpdate) {
		if v.Version != "" && (v.State == "update_available" || v.State == "ready_to_apply") {
			issue("info", "version %s is available", strings.TrimPrefix(v.Version, "v"))
		}
	}); err != nil {
		return err
	}
	if err := s.parseTofaRequests(st, f, issue); err != nil {
		return err
	}
	var scans []tofaScan
	var runs []tofaRun
	for _, file := range sortedKeys(f) {
		id := strings.TrimSuffix(file[strings.Index(file, "/")+1:], ".json")
		switch {
		case strings.HasPrefix(file, tofaStatusDir):
			if err := decode(f, file, &tofaScan{}, func(v *tofaScan) {
				scans = append(scans, *v)
				if v.Readiness.Problem == "folder_unreachable" {
					issue("error", "it can't reach the folder of %s", cmp.Or(titles[id], "a library"))
				}
			}); err != nil {
				return err
			}
		case strings.HasPrefix(file, tofaRunsDir):
			if err := decode(f, file, &tofaRuns{}, func(v *tofaRuns) { runs = append(runs, *v...) }); err != nil {
				return err
			}
		}
	}
	st.Scan = tofaScanOf(scans, runs)
	return nil
}

func sortedKeys(f map[string][]byte) []string {
	out := make([]string, 0, len(f))
	for k := range f {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// tofaScanOf is the scan over all libraries: running if any is, else how the
// newest one ended. nil when Tofa says neither.
func tofaScanOf(scans []tofaScan, runs []tofaRun) *store.MediaScan {
	out := &store.MediaScan{}
	for _, x := range scans {
		if x.LastScan != nil {
			runs = append(runs, *x.LastScan)
		}
		if !x.running() {
			continue
		}
		p := x.percent()
		switch {
		case !out.Running:
			out.Percent = p
		case p == nil || out.Percent == nil: // one of them doesn't say
			out.Percent = nil
		case *p < *out.Percent: // several at once: the one furthest behind
			out.Percent = p
		}
		out.Running = true
	}
	for _, r := range runs {
		at, err := time.Parse(time.RFC3339Nano, r.EndedAt)
		if err != nil || out.EndedAt != nil && !at.After(*out.EndedAt) {
			continue
		}
		at = at.UTC()
		out.EndedAt = &at
		out.Result = cmp.Or(map[string]string{"completed": "ok", "cancelled": "cancelled"}[r.Result], "failed")
	}
	if !out.Running && out.EndedAt == nil {
		return nil
	}
	return out
}

// tofaItems builds each library's movies and shows from its list of files.
// Only files that are there count. Tofa gives no size per title.
func tofaItems(f map[string][]byte, sections []store.MediaSection) (items []store.MediaItem, read bool, err error) {
	for _, sec := range sections {
		byMedia := map[string][]tofaFile{}
		var order []string
		for page := 0; ; page++ {
			name := tofaPageFile(sec.Key, page)
			b, ok := f[name]
			if !ok {
				break
			}
			read = true
			var v tofaFiles
			if err := json.Unmarshal(b, &v); err != nil {
				return nil, false, fmt.Errorf("%s: %w", name, err)
			}
			for _, x := range v.Items {
				if !x.Available || !x.is(sec.Type) {
					continue
				}
				if byMedia[x.MediaID] == nil {
					order = append(order, x.MediaID)
				}
				byMedia[x.MediaID] = append(byMedia[x.MediaID], x)
			}
		}
		for _, id := range order {
			files := byMedia[id]
			distinct := map[string]bool{} // the list may change between two pages
			for _, x := range files {
				if sec.Type == "show" {
					distinct[x.episode()] = true
				} else {
					distinct[x.MediaFileID] = true
				}
			}
			items = append(items, store.MediaItem{Section: sec.Key, Type: sec.Type, Title: files[0].Title, Root: sec.Title,
				Files: len(distinct), IDs: tofaIDs(sec.Type, files, len(distinct))})
		}
	}
	return items, read, nil
}

// tofaIDs are a title's catalogue IDs. Tofa doesn't say whether the TVDB and
// IMDb ID beside an episode are the episode's or its show's: they are taken for
// the show's only when several episodes carry the same one.
func tofaIDs(typ string, files []tofaFile, episodes int) []string {
	shared := func(of func(tofaFile) string) string {
		v := of(files[0])
		if typ != "show" {
			return v
		}
		if episodes < 2 || slices.ContainsFunc(files, func(x tofaFile) bool { return of(x) != v }) {
			return ""
		}
		return v
	}
	tvdb, _ := strconv.Atoi(shared(func(x tofaFile) string { return x.TvdbID }))
	return ids(files[0].TmdbID, tvdb, shared(func(x tofaFile) string { return x.ImdbID }))
}

// identifyTofa: whether it has an owner yet is told without a key, and nothing else answers like this.
func identifyTofa(b []byte) bool {
	var v struct {
		Claimed      *bool   `json:"claimed"`
		ClaimPending *bool   `json:"claim_pending"`
		ConnectURL   *string `json:"connect_url"`
	}
	return json.Unmarshal(b, &v) == nil && v.Claimed != nil && v.ClaimPending != nil && v.ConnectURL != nil
}
