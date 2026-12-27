package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/fileflows"
	"github.com/Bestbow35/rackward/internal/safe"
)

// Source is a configured app with what Fetch needs to reach it.
type Source struct {
	App
	Key      string // API key / Plex token: sent as a header, never recorded
	Insecure bool
	client   *http.Client
	// slow reads whole libraries, which take longer than a status page.
	slow *http.Client
	// transport replaces the network (Catalog.Transport).
	transport http.RoundTripper
	// refusedUntil: FileFlows, SABnzbd or Navidrome refused the key; it isn't sent again before then.
	refusedUntil time.Time
	// noScanUntil: Tofa doesn't show this key a running scan; it isn't asked again before then.
	noScanUntil time.Time
}

// meta is the recording's "apps.json": the apps and when they were read.
type meta struct {
	At   time.Time `json:"at"`
	Apps []App     `json:"apps"`
}

// Fetcher reads every app. It only sends GET requests (httpx refuses the rest).
type Fetcher struct {
	Sources  []*Source
	Timeout  time.Duration // per request
	Requests int           // newest requests of each app to follow
	// Library names the apps whose whole library is read this round (decision
	// 0046): it is large, so it isn't read every round.
	Library map[string]bool
	Log     *slog.Logger
	Now     func() time.Time
}

// NewFetcher builds a client per app.
func NewFetcher(srcs []*Source, timeout time.Duration, requests int, log *slog.Logger) (*Fetcher, error) {
	if log == nil {
		log = slog.Default()
	}
	for _, s := range srcs {
		if s.client == nil {
			if err := s.build(timeout, log); err != nil {
				return nil, err
			}
		}
	}
	return &Fetcher{Sources: srcs, Timeout: timeout, Requests: requests, Log: log, Now: time.Now}, nil
}

// build makes the app's client: GET only, its key as a header, TLS verified
// unless Insecure.
func (s *Source) build(timeout time.Duration, log *slog.Logger) error {
	if s.Kind != "navidrome" { // a password, which no other app refers to: not even its hash is recorded
		s.KeyID = KeyID(s.Key)
	}
	key, kind := s.Key, s.Kind
	o := httpx.Options{Collector: s.Name, Insecure: s.Insecure, Timeout: timeout, Log: log, Transport: s.transport,
		Auth: func(r *http.Request) {
			r.Header.Set("Accept", "application/json")
			switch {
			case key == "":
			case kind == "plex":
				r.Header.Set("X-Plex-Token", key)
			case kind == "emby":
				r.Header.Set("X-Emby-Token", key)
			case kind == "jellyfin":
				r.Header.Set("Authorization", jellyfinAuth(key))
			case kind == "sabnzbd":
				sabAuth(r, key)
			case kind == "navidrome":
				naviAuth(r, key)
			case kind == "audiobookshelf", kind == "tofa":
				r.Header.Set("Authorization", "Bearer "+key)
			case kind == "fileflows": // only its Fenrus endpoint takes one (decision 0088)
				r.Header.Set("X-Webhook-Token", key)
			default:
				r.Header.Set("X-Api-Key", key)
			}
		}}
	c, err := httpx.New(o)
	if err != nil {
		return fmt.Errorf("media app %s: %w", s.Name, err)
	}
	o.Timeout, o.Log = max(timeout, libraryRequestTimeout), slog.New(slog.DiscardHandler) // warned once, above
	slow, err := httpx.New(o)
	if err != nil {
		return fmt.Errorf("media app %s: %w", s.Name, err)
	}
	switch kind {
	case "sabnzbd":
		c.Transport, slow.Transport = sabReads{c.Transport}, sabReads{slow.Transport}
	case "navidrome":
		c.Transport, slow.Transport = naviReads{c.Transport}, naviReads{slow.Transport}
	case "audiobookshelf":
		c.Transport, slow.Transport = absReads{c.Transport}, absReads{slow.Transport}
	case "tofa":
		c.Transport, slow.Transport = tofaReads{c.Transport}, tofaReads{slow.Transport}
	case "holyarrs":
		c.Transport, slow.Transport = holyReads{c.Transport}, holyReads{slow.Transport}
	}
	s.client, s.slow = c, slow
	return nil
}

// base is what every path is added to. Emby's API is under /emby, whether or not the address says so.
func (s *Source) base() string {
	u := strings.TrimSuffix(s.URL, "/")
	if s.Kind == "emby" {
		u = strings.TrimSuffix(u, "/emby") + "/emby"
	}
	return u
}

// raw collects one round's files, safely from several goroutines.
type raw struct {
	mu sync.Mutex
	r  collector.Raw
}

func (w *raw) put(name string, b []byte) {
	w.mu.Lock()
	w.r[name] = b
	w.mu.Unlock()
}

// get fetches one endpoint, prunes it through its wire type (or keeps text)
// and stores it as <app>/<file>.
func (f *Fetcher) get(ctx context.Context, s *Source, w *raw, file, path string) error {
	return f.getWith(ctx, s.client, s, w, file, path)
}

func (f *Fetcher) getWith(ctx context.Context, c *http.Client, s *Source, w *raw, file, path string) error {
	u := s.base() + path
	body, err := httpx.Get(ctx, c, u)
	if err != nil {
		return err
	}
	out, err := prune(s.Kind, file, body)
	if err != nil {
		return fmt.Errorf("GET %s: %w", strings.SplitN(path, "?", 2)[0], err)
	}
	w.put(s.Name+"/"+file, out)
	return nil
}

// prune decodes body into its wire type and re-encodes it: unread fields
// (and secrets) are gone. Seerr's copies of the arr API keys become KeyIDs.
func prune(kind, file string, body []byte) ([]byte, error) {
	if textFile(kind, file) {
		s := strings.TrimSpace(string(body))
		if len(s) > 64 {
			s = s[:64]
		}
		return []byte(s), nil
	}
	if kind == "sabnzbd" && sabRefused(body) {
		return nil, errSabKey
	}
	v := WireType(kind, file)
	if v == nil {
		return nil, fmt.Errorf("no wire type for %s %s", kind, file)
	}
	if err := json.Unmarshal(body, v); err != nil {
		return nil, fmt.Errorf("unexpected response: %w", err)
	}
	if a, ok := v.(*naviAnswer); ok {
		if err := a.failure(); err != nil {
			return nil, err
		}
	}
	if srv, ok := v.(*seerrServers); ok {
		for i := range *srv {
			(*srv)[i].APIKey = KeyID((*srv)[i].APIKey)
		}
	}
	if q, ok := v.(interface{ tidy() }); ok {
		q.tidy()
	}
	if q, ok := v.(*arrQueue); ok { // the download client reports hashes in lower case
		for i := range q.Records {
			q.Records[i].DownloadID = strings.ToLower(q.Records[i].DownloadID)
		}
	}
	return json.MarshalIndent(v, "", "  ")
}

type endpoint struct{ file, path string }

// seerrServerFile: which Emby or Jellyfin Seerr uses. Overseerr, which only knows Plex, has no such page.
const seerrServerFile = "settings/jellyfin.json"

// base lists each kind's phase-1 endpoints. The first one answers "is it up?".
func (f *Fetcher) base(kind string) []endpoint {
	switch kind {
	case "seerr":
		return []endpoint{{"status.json", "/api/v1/status"}, {"settings/sonarr.json", "/api/v1/settings/sonarr"},
			{"settings/radarr.json", "/api/v1/settings/radarr"}, {"settings/plex.json", "/api/v1/settings/plex"},
			{seerrServerFile, "/api/v1/settings/jellyfin"},
			{"request.json", "/api/v1/request?take=" + strconv.Itoa(f.Requests) + "&skip=0&sort=added&filter=all"}}
	case "sonarr", "radarr":
		return []endpoint{{"system/status.json", "/api/v3/system/status"}, {"health.json", "/api/v3/health"},
			{"queue.json", "/api/v3/queue?page=1&pageSize=200&includeMovie=true&includeSeries=true&includeEpisode=true"}, {"diskspace.json", "/api/v3/diskspace"},
			{"downloadclient.json", "/api/v3/downloadclient"}, {"indexer.json", "/api/v3/indexer"},
			{"rootfolder.json", "/api/v3/rootfolder"}}
	case "lidarr":
		return []endpoint{{"system/status.json", "/api/v1/system/status"}, {"health.json", "/api/v1/health"},
			{"queue.json", "/api/v1/queue?page=1&pageSize=200&includeArtist=true&includeAlbum=true"}, {"diskspace.json", "/api/v1/diskspace"},
			{"downloadclient.json", "/api/v1/downloadclient"}, {"indexer.json", "/api/v1/indexer"},
			{"rootfolder.json", "/api/v1/rootfolder"}}
	case "chaptarr":
		return []endpoint{{"system/status.json", "/api/v1/system/status"}, {"health.json", "/api/v1/health"},
			{"queue.json", "/api/v1/queue?page=1&pageSize=200&includeAuthor=true&includeBook=true"}, {"diskspace.json", "/api/v1/diskspace"},
			{"downloadclient.json", "/api/v1/downloadclient"}, {"indexer.json", "/api/v1/indexer"},
			{"rootfolder.json", "/api/v1/rootfolder"}}
	case "navidrome":
		return naviBase()
	case "audiobookshelf":
		return absBase()
	case "prowlarr":
		return []endpoint{{"system/status.json", "/api/v1/system/status"}, {"health.json", "/api/v1/health"},
			{"applications.json", "/api/v1/applications"}, {"indexerproxy.json", "/api/v1/indexerproxy"},
			{"indexerstatus.json", "/api/v1/indexerstatus"}, {"indexer.json", "/api/v1/indexer"}}
	case "qbittorrent":
		return []endpoint{{"app/version.txt", "/api/v2/app/version"}, {"transfer/info.json", "/api/v2/transfer/info"},
			{"torrents/info.json", "/api/v2/torrents/info"}}
	case "sabnzbd":
		return sabBase()
	case "bazarr":
		return bazBase()
	case "fileflows":
		return []endpoint{{"status.json", "/api/status"}, {"library.json", "/api/library"},
			{"library-file/status.json", "/api/library-file/status"},
			{"library-file/list-0.json", "/api/library-file/list-all?status=0"},
			{"library-file/list-2.json", "/api/library-file/list-all?status=2"},
			{"library-file/list-4.json", "/api/library-file/list-all?status=4"}}
	case "plex":
		return []endpoint{{"identity.json", "/identity"}, {"sections.json", "/library/sections"},
			{"sessions.json", "/status/sessions"}}
	case "emby", "jellyfin":
		return mbBase(kind)
	case "tofa":
		return tofaBase()
	case "holyarrs":
		return holyBase(f.Requests)
	}
	return nil
}

// optional: the app may not have this read, or not give it to this key. It is done without, and not worth a warning.
func optional(kind, file string, err error) bool {
	if kind == "tofa" {
		return (file == tofaPlayingFile || file == tofaUpdateFile) && mayRefuse(err)
	}
	if kind == "holyarrs" { // needs an account that may change its settings
		return file == holyServersFile && mayRefuse(err)
	}
	var se *httpx.StatusError
	return (file == seerrServerFile || file == mbTasksFile || file == absSessionsFile) && errors.As(err, &se) && se.Code == http.StatusNotFound
}

// phase1 reads an app's own state. If its first endpoint fails the app is
// down (error.txt); a later endpoint failing is a warning (warnings.txt).
func (f *Fetcher) phase1(ctx context.Context, s *Source, w *raw) {
	if s.Kind == "flaresolverr" {
		f.flare(ctx, s, w)
		return
	}
	if s.Kind == config.MediaCustom {
		f.custom(ctx, s, w)
		return
	}
	if s.Kind == "fileflows" && f.fileflowsNoAPI(ctx, s, w) {
		return
	}
	refused := map[string]error{"sabnzbd": errSabKey, "navidrome": errNaviLogin}[s.Kind]
	if refused != nil && time.Now().Before(s.refusedUntil) {
		w.put(s.Name+"/error.txt", []byte(refused.Error()))
		return
	}
	var warns []string
	for i, e := range f.base(s.Kind) {
		if err := f.get(ctx, s, w, e.file, e.path); err != nil {
			if s.Kind == "sabnzbd" {
				err = sabError(err)
			}
			if s.Kind == "tofa" && i == 0 {
				err = tofaError(err)
			}
			if s.Kind == "holyarrs" && i == 0 {
				err = holyError(err)
			}
			if refused != nil && errors.Is(err, refused) {
				err, s.refusedUntil = refused, time.Now().Add(refusedWait)
				w.put(s.Name+"/error.txt", []byte(err.Error()))
				return
			}
			if i == 0 {
				w.put(s.Name+"/error.txt", []byte(err.Error()))
				return
			}
			if optional(s.Kind, e.file, err) {
				continue
			}
			if s.Kind == "bazarr" && e.file == bazStatusFile {
				continue // only its version: it waits for Sonarr and Radarr, which say themselves that they are down
			}
			warns = append(warns, err.Error())
		}
	}
	if s.Kind == "tofa" {
		warns = append(warns, f.tofaScans(ctx, s, w)...)
		warns = append(warns, f.tofaRequests(ctx, s, w)...)
	}
	if len(warns) > 0 {
		w.put(s.Name+"/warnings.txt", []byte(strings.Join(warns, "\n")))
	}
}

// reFFVersion: FileFlows' web page names its version in a meta tag.
var reFFVersion = regexp.MustCompile(`<meta name="(?:app-)?version" content="([^"]+)"`)

// refusedWait: FileFlows and Navidrome block an address that keeps sending a wrong one and
// SABnzbd logs a warning for each wrong key, so a refused one isn't sent again for this long (a changed token is a new
// Source and is tried at once).
const refusedWait = 30 * time.Minute

// fileflowsNoAPI reads a FileFlows whose API doesn't answer (newer versions
// keep it behind a subscription): its version and counts from its public web
// page (decision 0121), and the counts and space saved from the Fenrus
// dashboard endpoint when a token is set (decision 0088). Reports true when it handled the app that way.
func (f *Fetcher) fileflowsNoAPI(ctx context.Context, s *Source, w *raw) bool {
	base := strings.TrimSuffix(s.URL, "/")
	if _, err := httpx.Get(ctx, s.client, base+"/api/status"); err == nil {
		return false // the API answers: read it the usual way
	}
	web := ffWeb{}
	if s.Key != "" {
		web.Fenrus = f.fenrus(ctx, s, w)
	}
	body, err := httpx.Get(ctx, s.client, base+"/")
	page := err == nil && strings.Contains(string(body), "<title>FileFlows</title>")
	if !page && web.Fenrus != ffOK {
		return false // nothing answers: phase 1 reports the API's error
	}
	if m := reFFVersion.FindSubmatch(body); page && m != nil {
		web.Version = string(m[1])
	}
	if page {
		web.Counts = fileflows.ParsePage(body)
	}
	b, _ := json.MarshalIndent(web, "", "  ")
	w.put(s.Name+"/web.json", b)
	return true
}

// fenrus reads FileFlows' Fenrus dashboard endpoint and says how that went.
func (f *Fetcher) fenrus(ctx context.Context, s *Source, w *raw) string {
	if time.Now().Before(s.refusedUntil) {
		return ffRefused
	}
	err := f.get(ctx, s, w, "fenrus.json", "/webhook/fenrus")
	var se *httpx.StatusError
	switch {
	case err == nil:
		return ffOK
	case errors.As(err, &se) && se.Code == http.StatusNotFound:
		return ffOff
	case errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden || se.Code == http.StatusTooManyRequests):
		s.refusedUntil = time.Now().Add(refusedWait)
		return ffRefused
	}
	return err.Error()
}

// flare: FlareSolverr answers GET / with a status; Byparr redirects / to its
// docs and has GET /health (slow: it starts a browser).
func (f *Fetcher) flare(ctx context.Context, s *Source, w *raw) {
	base := strings.TrimSuffix(s.URL, "/")
	body, err := httpx.Get(ctx, s.client, base+"/")
	if err == nil {
		var st flareStatus
		if json.Unmarshal(body, &st) == nil && (st.Msg != "" || st.Version != "") {
			b, _ := json.MarshalIndent(st, "", "  ")
			w.put(s.Name+"/status.json", b)
			return
		}
	}
	var se *httpx.StatusError
	if err != nil && !errors.As(err, &se) {
		w.put(s.Name+"/error.txt", []byte(err.Error()))
		return
	}
	hctx, cancel := context.WithTimeout(ctx, max(f.Timeout, 20*time.Second))
	defer cancel()
	body, err = httpx.Get(hctx, s.client, base+"/health")
	if err != nil {
		w.put(s.Name+"/error.txt", []byte(err.Error()))
		return
	}
	st := flareStatus{Status: "ok"}
	_ = json.Unmarshal(body, &st)
	b, _ := json.MarshalIndent(st, "", "  ")
	w.put(s.Name+"/status.json", b)
}

// Fetch reads every app: phase 1 (each app's own state, in parallel), then
// phase 2 (what the tracked requests need: their Sonarr/Radarr items, their
// torrents, their items in the media server).
func (f *Fetcher) Fetch(ctx context.Context) (collector.Raw, error) {
	w := &raw{r: collector.Raw{}}
	m := meta{At: f.Now().UTC()}
	for _, s := range f.Sources {
		m.Apps = append(m.Apps, s.App)
	}
	mb, _ := json.MarshalIndent(m, "", "  ")
	w.put("apps.json", mb)

	var wg safe.Group
	for _, s := range f.Sources {
		wg.Go(func() {
			// A bug met by one app's answer shows on that app; the others are read.
			if err := safe.Do(f.Log, "reading "+s.Name, func() error { f.phase1(ctx, s, w); return nil }); err != nil {
				w.put(s.Name+"/error.txt", []byte(err.Error()))
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	snap, err := Parse(w.r)
	if err != nil {
		return nil, err
	}
	needs := phase2Needs(snap)
	for _, s := range f.Sources {
		paths := needs[s.Name]
		if len(paths) == 0 {
			continue
		}
		wg.Go(func() {
			var warns []string
			for _, e := range paths {
				if err := f.get(ctx, s, w, e.file, e.path); err != nil {
					var se *httpx.StatusError
					if errors.As(err, &se) && se.Code == http.StatusNotFound {
						continue // removed from the app: the request shows that
					}
					warns = append(warns, err.Error())
				}
			}
			if len(warns) > 0 {
				w.mu.Lock()
				old := string(w.r[s.Name+"/warnings.txt"])
				w.mu.Unlock()
				w.put(s.Name+"/warnings.txt", []byte(strings.TrimSpace(old+"\n"+strings.Join(warns, "\n"))))
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.libraries(ctx, snap, w)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return w.r, nil
}

// phase2Needs lists the per-item lookups the tracked requests need, by app.
func phase2Needs(s *Snapshot) map[string][]endpoint {
	needs := map[string][]endpoint{}
	seen := map[string]bool{}
	add := func(app string, e endpoint) {
		if app == "" || seen[app+"|"+e.file] {
			return
		}
		seen[app+"|"+e.file] = true
		needs[app] = append(needs[app], e)
	}
	for _, r := range s.Requests {
		if r.Said != nil {
			continue
		}
		// Not in Sonarr / Radarr yet (waiting for approval, or not sent): only Seerr can say its title.
		if !r.Own && r.ItemID == 0 && r.TmdbID > 0 && (r.Status == 1 || r.Status == 2) && (r.Type == "movie" || r.Type == "tv") {
			add(r.App, endpoint{r.titleFile(), "/api/v1/" + r.Type + "/" + strconv.Itoa(r.TmdbID)})
		}
		if r.sought() {
			for _, a := range s.candidates(r) {
				if a.Up {
					add(a.Name, r.find())
				}
			}
			continue
		}
		arr := s.arrFor(r)
		if arr != nil && arr.Up && r.ItemID > 0 {
			id := strconv.Itoa(r.ItemID)
			if arr.Kind == "radarr" {
				add(arr.Name, endpoint{"movie/" + id + ".json", "/api/v3/movie/" + id})
			} else {
				add(arr.Name, endpoint{"series/" + id + ".json", "/api/v3/series/" + id})
			}
		}
		for _, p := range s.playersFor(r) {
			switch {
			case isMediaBrowser(p.Kind) && r.ServerItem != "":
				add(p.Name, mbLookup(r))
			case p.Kind == "plex" && r.RatingKey != "":
				add(p.Name, endpoint{"metadata/" + r.RatingKey + ".json", "/library/metadata/" + url.PathEscape(r.RatingKey)})
			}
		}
	}
	for _, a := range s.Apps {
		if a.Kind == "audiobookshelf" && a.Up {
			for _, sec := range a.Folders.Sections {
				add(a.Name, absIssues(sec.Key))
			}
		}
	}
	// Torrents of everything in the *arr queues, from each qBittorrent they use (SABnzbd's whole queue is read above).
	for arrName, q := range s.Queue {
		var hashes []string
		for _, x := range q {
			if x.DownloadID != "" && x.Protocol != "usenet" {
				hashes = append(hashes, strings.ToLower(x.DownloadID))
			}
		}
		if len(hashes) == 0 {
			continue
		}
		sort.Strings(hashes)
		for _, qb := range s.downloadersOf(arrName) {
			if qb.Kind != "qbittorrent" {
				continue
			}
			add(qb.Name, endpoint{"torrents/queue-" + arrName + ".json", "/api/v2/torrents/info?hashes=" + strings.Join(hashes, "|")})
		}
	}
	return needs
}

// ThresholdsFrom maps the config's stuck_after values to stages.
func ThresholdsFrom(sending, searching, downloading, importing, processing, adding time.Duration) Thresholds {
	return Thresholds{StageSending: sending, StageSearching: searching, StageDownloading: downloading,
		StageImporting: importing, StageProcessing: processing, StageAdding: adding}
}
