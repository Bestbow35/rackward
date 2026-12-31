package media

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/fileflows"
	"github.com/Bestbow35/rackward/internal/store"
)

// seerrServer is one Sonarr/Radarr server in Seerr's settings.
type seerrServer struct {
	ID   int
	Kind string // sonarr | radarr
	Ref  Ref
	Is4K bool
}

// parsed holds what references are resolved against.
type parsed struct {
	keyID    map[string]string // app → KeyID of its configured key
	machine  map[string]string // media server → its own ID
	servers  map[string][]seerrServer
	players  map[string][]playerRef          // seerr app → its media server
	sections map[string][]store.MediaSection // media server → its libraries
	found    map[string]map[string]int       // *arr app → findFile → the item it has under that ID, 0 for none
}

// playerRef is the media server a Seerr names in its settings: a Plex, or an
// Emby / Jellyfin (Seerr keeps those two in one place).
type playerRef struct {
	Ref   Ref
	Kinds []string
}

// Parse turns a recording into a Snapshot. Pure: no I/O, no clock (the
// recording's apps.json carries the time it was read).
func Parse(raw collector.Raw) (*Snapshot, error) {
	var m meta
	if err := json.Unmarshal(raw["apps.json"], &m); err != nil {
		return nil, fmt.Errorf("media: apps.json: %w", err)
	}
	s := &Snapshot{At: m.At, Items: map[string]map[int]ArrItem{}, Queue: map[string][]QueueItem{},
		Torrents: map[string]Torrent{}, PlexItems: map[string]PlexItem{},
		p: &parsed{keyID: map[string]string{}, machine: map[string]string{}, servers: map[string][]seerrServer{},
			players: map[string][]playerRef{}, sections: map[string][]store.MediaSection{},
			found: map[string]map[string]int{}}}
	for _, a := range m.Apps {
		st := &AppState{Name: a.Name, Kind: a.Kind, URL: a.URL, RunsOn: a.RunsOn, SendsTo: a.SendsTo}
		s.Apps = append(s.Apps, st)
		s.p.keyID[a.Name] = a.KeyID
		files := map[string][]byte{}
		prefix := a.Name + "/"
		for name, b := range raw {
			if strings.HasPrefix(name, prefix) {
				files[strings.TrimPrefix(name, prefix)] = b
			}
		}
		if e, ok := files["error.txt"]; ok {
			st.Error = string(e)
			continue
		}
		if len(files) == 0 {
			st.Error = "not read"
			continue
		}
		st.Up = true
		if w, ok := files["warnings.txt"]; ok {
			for _, line := range strings.Split(strings.TrimSpace(string(w)), "\n") {
				if line != "" {
					st.Issues = append(st.Issues, Issue{Level: "warning", Source: "rackward", Message: line})
				}
			}
		}
		var err error
		switch a.Kind {
		case "seerr":
			err = s.parseSeerr(st, files)
		case "sonarr", "radarr", "lidarr", "chaptarr":
			err = s.parseArr(st, files)
		case "prowlarr":
			err = s.parseProwlarr(st, files)
		case "qbittorrent":
			err = s.parseQbit(st, files)
		case "sabnzbd":
			err = s.parseSab(st, files)
		case "bazarr":
			err = s.parseBazarr(st, files)
		case "navidrome":
			err = s.parseNavidrome(st, files)
		case "audiobookshelf":
			err = s.parseAudiobookshelf(st, files)
		case "flaresolverr":
			err = decode(files, "status.json", &flareStatus{}, func(v *flareStatus) {
				if v.Version != "unknown" {
					st.Version = v.Version
				}
			})
		case "fileflows":
			err = s.parseFileFlows(st, files)
		case "plex":
			err = s.parsePlex(st, files)
		case "emby", "jellyfin":
			err = s.parseMediaBrowser(st, files)
		case "tofa":
			err = s.parseTofa(st, files)
		case "holyarrs":
			err = s.parseHolyArrs(st, files)
		case config.MediaCustom: // it answered, or has no address: Build knows the rest
		default:
			err = fmt.Errorf("unknown kind %q", a.Kind)
		}
		if err != nil {
			st.Up, st.Error = false, err.Error()
			continue
		}
		s.parseLibrary(st, files)
	}
	s.linkRequests()
	return s, nil
}

// decode unmarshals files[name] (if present) into v and calls use.
func decode[T any](files map[string][]byte, name string, v *T, use func(*T)) error {
	b, ok := files[name]
	if !ok {
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	use(v)
	return nil
}

func hostPort(raw string, defPort int) (string, int) {
	if raw == "" {
		return "", 0
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", 0
	}
	port := defPort
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	} else if defPort == 0 {
		port = map[string]int{"http": 80, "https": 443}[u.Scheme]
	}
	return strings.ToLower(u.Hostname()), port
}

// Size writes a number of bytes as the stages do.
func Size(n int64) string { return gib(n) }

func gib(n int64) string {
	if n >= 1<<40 {
		return fmt.Sprintf("%.1f TiB", float64(n)/(1<<40))
	}
	return fmt.Sprintf("%.0f GiB", float64(n)/(1<<30))
}

func healthIssues(st *AppState, h arrHealth) {
	for _, x := range h {
		lvl := x.Type
		if lvl == "notice" || lvl == "ok" {
			lvl = "info"
		}
		st.Issues = append(st.Issues, Issue{Level: lvl, Source: x.Source, Message: x.Message})
	}
}

// titleFile is the recording of a request's title, as Seerr names it.
func (r Request) titleFile() string { return fmt.Sprintf("%s/%d.json", r.Type, r.TmdbID) }

func (s *Snapshot) parseSeerr(st *AppState, f map[string][]byte) error {
	st.TakesRequests = true
	if err := decode(f, "status.json", &seerrStatus{}, func(v *seerrStatus) { st.Version = v.Version }); err != nil {
		return err
	}
	for _, kind := range []string{"sonarr", "radarr"} {
		err := decode(f, "settings/"+kind+".json", &seerrServers{}, func(v *seerrServers) {
			for _, x := range *v {
				port := x.Port
				ref := Ref{Role: "server", Host: strings.ToLower(x.Hostname), Port: port, KeyID: x.APIKey,
					Detail: "Seerr sends " + map[string]string{"sonarr": "series", "radarr": "movie"}[kind] + " requests to it"}
				s.p.servers[st.Name] = append(s.p.servers[st.Name], seerrServer{ID: x.ID, Kind: kind, Ref: ref, Is4K: x.Is4k})
				st.Refs = append(st.Refs, ref)
			}
		})
		if err != nil {
			return err
		}
	}
	if err := decode(f, "settings/plex.json", &seerrPlex{}, func(v *seerrPlex) {
		if v.MachineID == "" && v.IP == "" {
			return
		}
		s.addPlayer(st, v.IP, v.Port, v.MachineID, "plex")
	}); err != nil {
		return err
	}
	if err := decode(f, seerrServerFile, &seerrMediaBrowser{}, func(v *seerrMediaBrowser) {
		if v.ServerID == "" && v.IP == "" {
			return
		}
		s.addPlayer(st, v.IP, v.Port, v.ServerID, mediaBrowserKinds...)
	}); err != nil {
		return err
	}
	return decode(f, "request.json", &seerrRequests{}, func(v *seerrRequests) {
		pending := 0
		for _, x := range v.Results {
			r := Request{App: st.Name, ID: x.ID, Type: x.Type, Status: x.Status, Created: x.CreatedAt, Updated: x.UpdatedAt,
				Is4K: x.Is4k, MediaState: x.Media.Status, TmdbID: x.Media.TmdbID}
			srv, ext, rk, mb := x.Media.ServiceID, x.Media.ExternalServiceID, x.Media.RatingKey, x.Media.JellyfinMediaID
			if x.Is4k {
				srv, ext, rk, mb = x.Media.ServiceID4k, x.Media.ExternalServiceID4k, x.Media.RatingKey4k, x.Media.JellyfinMediaID4k
				r.MediaState = x.Media.Status4k
			}
			if srv == nil {
				srv = x.ServerID
			}
			if srv != nil {
				r.ServerID, r.HasServer = *srv, true
			}
			if ext != nil {
				r.ItemID = *ext
			}
			if rk != nil {
				r.RatingKey = *rk
			}
			if mb != nil {
				r.ServerItem = mbItemID(*mb)
			}
			if x.Status == 1 {
				pending++
			}
			_ = decode(f, r.titleFile(), &seerrTitle{}, func(v *seerrTitle) {
				r.Title = cmp.Or(v.Title, v.Name)
				if y, _, ok := strings.Cut(cmp.Or(v.ReleaseDate, v.FirstAirDate), "-"); ok {
					r.Year, _ = strconv.Atoi(y)
				}
			})
			s.Requests = append(s.Requests, r)
		}
		st.Stats = append(st.Stats, Stat{Label: "requests", Value: strconv.Itoa(v.PageInfo.Results)})
		if pending > 0 {
			st.Stats = append(st.Stats, Stat{Label: "waiting for approval", Value: strconv.Itoa(pending)})
		}
	})
}

// addPlayer notes the media server a Seerr checks availability in.
func (s *Snapshot) addPlayer(seerr *AppState, host string, port int, id string, kinds ...string) {
	ref := Ref{Role: "library", Host: strings.ToLower(host), Port: port, MachineID: id, Detail: "Seerr checks availability in it"}
	s.p.players[seerr.Name] = append(s.p.players[seerr.Name], playerRef{ref, kinds})
	seerr.Refs = append(seerr.Refs, ref)
}

func (s *Snapshot) parseArr(st *AppState, f map[string][]byte) error {
	if err := decode(f, "system/status.json", &arrStatus{}, func(v *arrStatus) { st.Version = v.Version }); err != nil {
		return err
	}
	if err := decode(f, "health.json", &arrHealth{}, func(v *arrHealth) { healthIssues(st, *v) }); err != nil {
		return err
	}
	if err := decode(f, "downloadclient.json", &arrConfigured{}, func(v *arrConfigured) {
		for _, x := range *v {
			if !x.Enable {
				continue
			}
			h, p := hostPort(x.Fields.str("host"), x.Fields.num("port"))
			st.Refs = append(st.Refs, Ref{Role: "download", Host: h, Port: p, Detail: "its download client (" + x.Implementation + ")"})
		}
	}); err != nil {
		return err
	}
	if err := decode(f, "indexer.json", &arrConfigured{}, func(v *arrConfigured) {
		seen := map[string]bool{}
		for _, x := range *v {
			if !x.Enable && !x.EnableRss && !x.EnableAutomaticSearch && !x.EnableInteractiveSearch {
				continue
			}
			h, p := hostPort(x.Fields.str("baseUrl"), 0)
			if h == "" || seen[h+":"+strconv.Itoa(p)] {
				continue
			}
			seen[h+":"+strconv.Itoa(p)] = true
			st.Refs = append(st.Refs, Ref{Role: "indexer", Host: h, Port: p, Detail: "its indexers come from it"})
		}
	}); err != nil {
		return err
	}
	if err := decode(f, "rootfolder.json", &arrRoots{}, func(v *arrRoots) {
		for _, x := range *v {
			st.Roots = append(st.Roots, strings.TrimSuffix(x.Path, "/"))
			st.Folders.Roots = append(st.Folders.Roots, strings.TrimSuffix(x.Path, "/"))
			if !x.Accessible {
				st.Issues = append(st.Issues, Issue{Level: "error", Source: "RootFolder", Message: "root folder not accessible: " + x.Path})
			}
		}
	}); err != nil {
		return err
	}
	if err := decode(f, "queue.json", &arrQueue{}, func(v *arrQueue) {
		warn := 0
		for _, x := range v.Records {
			id := x.MovieID
			if id == 0 {
				id = cmp.Or(x.SeriesID, x.AlbumID, x.BookID)
			}
			q := QueueItem{ItemID: id, DownloadID: strings.ToLower(x.DownloadID),
				Status: x.Status, State: x.TrackedDownloadState, TrackState: x.TrackedDownloadStatus, Size: x.Size,
				Left: x.Sizeleft, Added: x.Added, Message: x.ErrorMessage, Protocol: x.Protocol, ID: x.ID, Release: x.Title}
			for _, m := range x.StatusMessages { // the first reason says it; the rest are per file
				for _, text := range m.Messages {
					q.Message = cmp.Or(q.Message, strings.TrimSpace(text))
				}
			}
			switch {
			case x.Movie != nil:
				q.Title, q.Year, q.Slug = x.Movie.Title, x.Movie.Year, x.Movie.TitleSlug
			case x.Series != nil:
				q.Title, q.Year, q.Slug = x.Series.Title, x.Series.Year, x.Series.TitleSlug
			case x.Album != nil:
				q.Title, q.Slug = x.Album.Title, x.Album.ForeignID
				if y, _, ok := strings.Cut(x.Album.ReleaseDate, "-"); ok {
					q.Year, _ = strconv.Atoi(y)
				}
			case x.Book != nil:
				q.Title = x.Book.Title
				if x.BookID > 0 {
					q.Slug = strconv.Itoa(x.BookID)
				}
				if y, _, ok := strings.Cut(x.Book.ReleaseDate, "-"); ok {
					q.Year, _ = strconv.Atoi(y)
				}
			}
			if x.Artist != nil {
				q.By = x.Artist.Name
			}
			if x.Author != nil {
				q.By = x.Author.Name
			}
			if x.Episode != nil {
				q.Season, q.Episode = x.Episode.SeasonNumber, x.Episode.EpisodeNumber
			}
			s.Queue[st.Name] = append(s.Queue[st.Name], q)
			if x.TrackedDownloadStatus == "warning" || x.TrackedDownloadStatus == "error" {
				warn++
			}
		}
		st.Stats = append(st.Stats, Stat{Label: "queue", Value: strconv.Itoa(v.TotalRecords)})
		if warn > 0 {
			st.Stats = append(st.Stats, Stat{Label: "queue problems", Value: strconv.Itoa(warn), Bad: true})
		}
	}); err != nil {
		return err
	}
	if err := decode(f, "diskspace.json", &arrDisk{}, func(v *arrDisk) {
		for _, d := range *v {
			if d.Path != "/" {
				st.Folders.Disks = append(st.Folders.Disks, store.MediaDisk{Path: strings.TrimSuffix(d.Path, "/"),
					Free: d.FreeSpace, Total: d.TotalSpace})
			}
		}
		// A nearly full disk under a root folder (longest matching mount) is an
		// issue, said once per disk. Free space itself isn't a figure: beside the
		// library's size it read as one.
		seen := map[string]bool{}
		for _, root := range st.Roots {
			best := -1
			for i, d := range *v {
				if (root == d.Path || strings.HasPrefix(root+"/", strings.TrimSuffix(d.Path, "/")+"/")) &&
					(best < 0 || len(d.Path) > len((*v)[best].Path)) {
					best = i
				}
			}
			if best >= 0 && !seen[(*v)[best].Path] {
				d := (*v)[best]
				seen[d.Path] = true
				if d.TotalSpace > 0 && float64(d.FreeSpace)/float64(d.TotalSpace) < 0.05 {
					st.Issues = append(st.Issues, Issue{Level: "error", Source: "rackward",
						Message: "less than 5% free on " + d.Path + " (" + gib(d.FreeSpace) + " left)"})
				}
			}
		}
	}); err != nil {
		return err
	}
	items := map[int]ArrItem{}
	for name, b := range f {
		switch {
		case strings.HasPrefix(name, "movie/"):
			var v radarrMovie
			if err := json.Unmarshal(b, &v); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			items[v.ID] = movieItem(v, st.Roots)
		case strings.HasPrefix(name, "series/"):
			var v sonarrSeries
			if err := json.Unmarshal(b, &v); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			items[v.ID] = seriesItem(v, st.Roots)
		case strings.HasPrefix(name, findMovieDir):
			var v radarrMovies
			if err := json.Unmarshal(b, &v); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			s.found(st.Name, name, 0)
			for _, x := range v {
				items[x.ID] = movieItem(x, st.Roots)
				s.found(st.Name, name, x.ID)
			}
		case strings.HasPrefix(name, findSeriesDir):
			var v sonarrSeriesList
			if err := json.Unmarshal(b, &v); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			s.found(st.Name, name, 0)
			for _, x := range v {
				items[x.ID] = seriesItem(x, st.Roots)
				s.found(st.Name, name, x.ID)
			}
		}
	}
	if len(items) > 0 {
		s.Items[st.Name] = items
	}
	return nil
}

func movieItem(v radarrMovie, roots []string) ArrItem {
	it := ArrItem{ID: v.ID, Title: v.Title, Year: v.Year, HasFile: v.HasFile, Available: v.IsAvailable,
		Root: cmp.Or(strings.TrimSuffix(v.RootFolderPath, "/"), rootOf(v.Path, roots)), Added: v.Added, Slug: v.TitleSlug}
	it.Folder = relTo(v.Path, it.Root)
	if v.MovieFile != nil && v.MovieFile.RelativePath != "" {
		it.File = path.Join(it.Folder, v.MovieFile.RelativePath)
	}
	return it
}

func seriesItem(v sonarrSeries, roots []string) ArrItem {
	it := ArrItem{ID: v.ID, Title: v.Title, Year: v.Year, Root: cmp.Or(strings.TrimSuffix(v.RootFolderPath, "/"), rootOf(v.Path, roots)),
		Files: v.Statistics.EpisodeFileCount, Wanted: v.Statistics.EpisodeCount, Added: v.Added, Slug: v.TitleSlug}
	it.Folder = relTo(v.Path, it.Root)
	it.HasFile = it.Wanted > 0 && it.Files >= it.Wanted
	it.Available = it.Wanted > 0
	if v.NextAiring != nil {
		it.Next = *v.NextAiring
	}
	it.ToCome = slices.ContainsFunc(v.Seasons, arrSeason.toCome)
	return it
}

// rootOf is the deepest of the app's root folders that p is in, for an answer that doesn't name it.
func rootOf(p string, roots []string) string {
	best := ""
	for _, r := range roots {
		if r = strings.TrimSuffix(r, "/"); len(r) > len(best) && relTo(p, r) != "" {
			best = r
		}
	}
	return best
}

// relTo is p relative to root ("" if p isn't under it).
func relTo(p, root string) string {
	p = strings.TrimSuffix(p, "/")
	if root == "" || !strings.HasPrefix(p, root+"/") {
		return ""
	}
	return strings.TrimPrefix(p, root+"/")
}

func (s *Snapshot) parseProwlarr(st *AppState, f map[string][]byte) error {
	if err := decode(f, "system/status.json", &arrStatus{}, func(v *arrStatus) { st.Version = v.Version }); err != nil {
		return err
	}
	if err := decode(f, "health.json", &arrHealth{}, func(v *arrHealth) { healthIssues(st, *v) }); err != nil {
		return err
	}
	for _, x := range []struct{ file, field, role, detail string }{
		{"applications.json", "baseUrl", "app", "it syncs its indexers to it"},
		{"indexerproxy.json", "host", "proxy", "its indexers solve challenges through it"},
	} {
		err := decode(f, x.file, &arrConfigured{}, func(v *arrConfigured) {
			for _, a := range *v {
				h, p := hostPort(a.Fields.str(x.field), 0)
				if h != "" {
					st.Refs = append(st.Refs, Ref{Role: x.role, Host: h, Port: p, Detail: x.detail})
				}
			}
		})
		if err != nil {
			return err
		}
	}
	failing := map[int]bool{}
	if err := decode(f, "indexerstatus.json", &prowlarrIndexerStatus{}, func(v *prowlarrIndexerStatus) {
		for _, x := range *v {
			if x.DisabledTill != nil && x.DisabledTill.After(s.At) {
				failing[x.IndexerID] = true
			}
		}
	}); err != nil {
		return err
	}
	return decode(f, "indexer.json", &prowlarrIndexers{}, func(v *prowlarrIndexers) {
		on, bad := 0, 0
		for _, x := range *v {
			if x.Enable {
				on++
				if failing[x.ID] {
					bad++
				}
			}
		}
		st.Stats = append(st.Stats, Stat{Label: "indexers", Value: strconv.Itoa(on)})
		if bad > 0 {
			st.Stats = append(st.Stats, Stat{Label: "indexers failing", Value: strconv.Itoa(bad), Bad: true})
		}
		if on > 0 && bad == on {
			st.Issues = append(st.Issues, Issue{Level: "error", Source: "rackward", Message: "every enabled indexer is failing"})
		}
	})
}

func speed(b int64) string {
	switch {
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MiB/s", float64(b)/(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.0f KiB/s", float64(b)/(1<<10))
	}
	return fmt.Sprintf("%d B/s", b)
}

func (s *Snapshot) parseQbit(st *AppState, f map[string][]byte) error {
	st.Version = strings.TrimPrefix(string(f["app/version.txt"]), "v")
	if err := decode(f, "transfer/info.json", &qbitTransfer{}, func(v *qbitTransfer) {
		st.Stats = append(st.Stats, Stat{Label: "down", Value: speed(v.DlInfoSpeed)}, Stat{Label: "up", Value: speed(v.UpInfoSpeed)})
		switch v.ConnectionStatus {
		case "disconnected":
			st.Issues = append(st.Issues, Issue{Level: "error", Source: "connection", Message: "disconnected"})
		case "firewalled":
			st.Issues = append(st.Issues, Issue{Level: "info", Source: "connection", Message: "firewalled: incoming connections can't reach it"})
		}
	}); err != nil {
		return err
	}
	if err := decode(f, "torrents/info.json", &qbitTorrents{}, func(v *qbitTorrents) {
		t := countTorrents(*v)
		st.Torrents, st.Folders.SavePaths = t, savePaths(*v)
		st.Stats = append(st.Stats, Stat{Label: "downloading", Value: strconv.Itoa(t.Downloading)},
			Stat{Label: "stalled", Value: strconv.Itoa(t.Stalled), Bad: t.Stalled > 0},
			Stat{Label: "completed", Value: strconv.Itoa(t.Completed)})
		if t.Metadata > 0 {
			st.Stats = append(st.Stats, Stat{Label: "getting details", Value: strconv.Itoa(t.Metadata)})
		}
		if t.Errored > 0 {
			st.Stats = append(st.Stats, Stat{Label: "errored", Value: strconv.Itoa(t.Errored), Bad: true})
		}
	}); err != nil {
		return err
	}
	for name, b := range f {
		if !strings.HasPrefix(name, "torrents/queue-") {
			continue
		}
		var v qbitTorrents
		if err := json.Unmarshal(b, &v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		for _, x := range v {
			s.Torrents[strings.ToLower(x.Hash)] = Torrent{App: st.Name, Hash: strings.ToLower(x.Hash), State: x.State,
				Progress: x.Progress, Speed: x.Dlspeed, ETA: x.Eta, Path: x.ContentPath}
		}
	}
	return nil
}

// fileflowsStuck: a file processing longer than this is reported.
const fileflowsStuck = 6 * time.Hour

func (s *Snapshot) parseFileFlows(st *AppState, f map[string][]byte) error {
	if _, ok := f["web.json"]; ok {
		return parseFileFlowsNoAPI(st, f)
	}
	if err := decode(f, "status.json", &ffStatus{}, func(v *ffStatus) {
		st.Stats = append(st.Stats, Stat{Label: "queue", Value: strconv.Itoa(v.Queue)},
			Stat{Label: "processing", Value: strconv.Itoa(v.Processing)})
	}); err != nil {
		return err
	}
	libs := map[string]string{}
	if err := decode(f, "library.json", &ffLibraries{}, func(v *ffLibraries) {
		for _, x := range *v {
			p := strings.TrimSuffix(x.Path, "/")
			libs[x.UID] = p
			if x.Enabled {
				st.Roots = append(st.Roots, p)
			}
		}
	}); err != nil {
		return err
	}
	if err := decode(f, "library-file/status.json", &ffCounts{}, func(v *ffCounts) {
		for _, x := range *v {
			if x.Status == 4 && x.Count > 0 {
				st.Stats = append(st.Stats, Stat{Label: "failed", Value: strconv.Itoa(x.Count), Bad: true})
				st.Issues = append(st.Issues, Issue{Level: "warning", Source: "FileFlows",
					Message: fmt.Sprintf("%d files failed processing", x.Count)})
			}
		}
	}); err != nil {
		return err
	}
	for _, st0 := range []int{0, 2, 4} {
		name := "library-file/list-" + strconv.Itoa(st0) + ".json"
		err := decode(f, name, &ffFiles{}, func(v *ffFiles) {
			for _, x := range *v {
				s.FFFiles = append(s.FFFiles, FFFile{App: st.Name, Rel: x.Rel, Library: libs[x.Library], Status: x.Status, Since: x.Date})
				if x.Status == 2 && !x.Date.IsZero() && s.At.Sub(x.Date) > fileflowsStuck {
					st.Issues = append(st.Issues, Issue{Level: "warning", Source: "FileFlows",
						Message: "a file has been processing for " + Human(s.At.Sub(x.Date))})
				}
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// parseFileFlowsNoAPI: a FileFlows without its API: its counts from its page
// (decision 0121), else from the Fenrus dashboard endpoint (decision 0088), or
// why there are none.
func parseFileFlowsNoAPI(st *AppState, f map[string][]byte) error {
	var page *fileflows.Counts
	if err := decode(f, "web.json", &ffWeb{}, func(v *ffWeb) {
		st.Version, page = v.Version, v.Counts
		if page != nil {
			ffStats(st, page.Upcoming, page.Running, page.Finished, 0, page.Failed)
		}
		level, msg := "warning", ""
		switch v.Fenrus {
		case ffOK:
			return
		case "":
			if page != nil {
				return // the page has the counts; the token would add the space saved
			}
			level = "info"
			msg = "only its web page answers: its API needs a subscription. To see its queue and failed files, turn on the Fenrus Dashboard Endpoint in FileFlows (free) and enter its token in Rackward's media setup"
		case ffOff:
			msg = "its Fenrus Dashboard Endpoint is off: turn it on in FileFlows, or " + lost(page)
		case ffRefused:
			msg = "it refused the token of its Fenrus Dashboard Endpoint: copy the token again from FileFlows. Rackward waits 30 minutes between tries with the same token, because FileFlows blocks an address that keeps sending a wrong one"
		default:
			msg = "its Fenrus Dashboard Endpoint couldn't be read: " + v.Fenrus
		}
		st.Issues = append(st.Issues, Issue{Level: level, Source: "FileFlows", Message: msg})
	}); err != nil {
		return err
	}
	return decode(f, "fenrus.json", &ffFenrus{}, func(v *ffFenrus) {
		if v.Processed == nil {
			st.Issues = append(st.Issues, Issue{Level: "warning", Source: "FileFlows",
				Message: "its Fenrus Dashboard Endpoint gave an answer Rackward doesn't know"})
			return
		}
		if page == nil { // the page goes first: this endpoint can count a file as processing long after its run ended
			ffStats(st, v.Unprocessed, v.Processing, *v.Processed, v.OutOfSchedule, v.Failed)
		} else if v.OutOfSchedule > 0 {
			st.Stats = append(st.Stats, Stat{Label: "out of schedule", Value: strconv.Itoa(v.OutOfSchedule)})
		}
		var saved int64
		for _, l := range v.Libraries {
			saved += l.OriginalSize - l.FinalSize
		}
		if saved > 0 {
			st.Stats = append(st.Stats, Stat{Label: "saved", Value: Size(saved)})
		}
	})
}

func ffStats(st *AppState, queue, processing, processed, outOfSchedule, failed int) {
	st.Stats = append(st.Stats, Stat{Label: "queue", Value: strconv.Itoa(queue)},
		Stat{Label: "processing", Value: strconv.Itoa(processing)},
		Stat{Label: "processed", Value: strconv.Itoa(processed)})
	if outOfSchedule > 0 {
		st.Stats = append(st.Stats, Stat{Label: "out of schedule", Value: strconv.Itoa(outOfSchedule)})
	}
	if failed > 0 {
		st.Stats = append(st.Stats, Stat{Label: "failed", Value: strconv.Itoa(failed), Bad: true})
		st.Issues = append(st.Issues, Issue{Level: "warning", Source: "FileFlows",
			Message: fmt.Sprintf("%d files failed processing", failed)})
	}
}

// lost is what can't be shown without the Fenrus endpoint.
func lost(page *fileflows.Counts) string {
	if page != nil {
		return "the space it saved can't be read"
	}
	return "its queue and failed files can't be read"
}

// plexScan adds one library to what Plex says about scanning: each library is
// scanned on its own, and how far it is isn't in the list.
func plexScan(st *AppState, refreshing bool, scannedAt int64) {
	if !refreshing && scannedAt <= 0 {
		return
	}
	if st.Scan == nil {
		st.Scan = &store.MediaScan{}
	}
	st.Scan.Running = st.Scan.Running || refreshing
	if at := time.Unix(scannedAt, 0).UTC(); scannedAt > 0 && (st.Scan.EndedAt == nil || at.After(*st.Scan.EndedAt)) {
		st.Scan.EndedAt, st.Scan.Result = &at, "ok"
	}
}

func (s *Snapshot) parsePlex(st *AppState, f map[string][]byte) error {
	if err := decode(f, "identity.json", &plexIdentity{}, func(v *plexIdentity) {
		st.Version = v.MediaContainer.Version
		s.p.machine[st.Name] = v.MediaContainer.MachineIdentifier
	}); err != nil {
		return err
	}
	if err := decode(f, "sections.json", &plexSections{}, func(v *plexSections) {
		st.Stats = append(st.Stats, Stat{Label: "libraries", Value: strconv.Itoa(len(v.MediaContainer.Directory))})
		for _, d := range v.MediaContainer.Directory {
			sec := store.MediaSection{Key: d.Key, Title: d.Title, Type: d.Type}
			for _, l := range d.Location {
				st.Roots = append(st.Roots, strings.TrimSuffix(l.Path, "/"))
				sec.Roots = append(sec.Roots, strings.TrimSuffix(l.Path, "/"))
			}
			if d.Type == "movie" || d.Type == "show" {
				s.p.sections[st.Name] = append(s.p.sections[st.Name], sec)
				st.Folders.Sections = append(st.Folders.Sections, sec)
				plexScan(st, d.Refreshing, d.ScannedAt)
			}
			if d.Type == "artist" {
				st.Folders.Music = append(st.Folders.Music, sec.Roots...)
			}
		}
	}); err != nil {
		return err
	}
	if err := decode(f, "sessions.json", &plexSessions{}, func(v *plexSessions) {
		st.Stats = append(st.Stats, Stat{Label: "playing", Value: strconv.Itoa(v.MediaContainer.Size)})
	}); err != nil {
		return err
	}
	for name, b := range f {
		if !strings.HasPrefix(name, "metadata/") {
			continue
		}
		var v plexMetadata
		if err := json.Unmarshal(b, &v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		for _, x := range v.MediaContainer.Metadata {
			it := PlexItem{App: st.Name, Key: x.RatingKey, Type: x.Type, Episodes: x.LeafCount}
			for _, m := range x.Media {
				for _, p := range m.Part {
					it.Files = append(it.Files, p.File)
				}
			}
			it.Playable = len(it.Files) > 0 || (x.Type == "show" && x.LeafCount > 0)
			s.PlexItems[x.RatingKey] = it
		}
	}
	return nil
}

// --- resolving references ---

func appHostPort(a *AppState) (string, int) { return hostPort(a.URL, 0) }

// resolve finds the configured app a reference points at: by API key, by
// a media server's own ID, or by host and port. Never by name.
func (s *Snapshot) resolve(r Ref, kinds ...string) *AppState {
	ok := func(a *AppState) bool {
		if len(kinds) == 0 {
			return true
		}
		for _, k := range kinds {
			if a.Kind == k {
				return true
			}
		}
		return false
	}
	for _, a := range s.Apps {
		if !ok(a) {
			continue
		}
		if r.KeyID != "" && s.p.keyID[a.Name] == r.KeyID {
			return a
		}
		if r.MachineID != "" && s.p.machine[a.Name] == r.MachineID {
			return a
		}
	}
	for _, a := range s.Apps {
		if !ok(a) || r.Host == "" {
			continue
		}
		h, p := appHostPort(a)
		if h == r.Host && p == r.Port {
			return a
		}
		// Same port on a different spelling of the same address (an IP the
		// reference uses vs a name in the config) isn't resolved here: no guessing.
		if ip := net.ParseIP(h); ip != nil && ip.Equal(net.ParseIP(r.Host)) && p == r.Port {
			return a
		}
	}
	return nil
}

// arrFor is the Sonarr/Radarr a request was sent to.
func (s *Snapshot) arrFor(r Request) *AppState {
	if r.Arr != "" {
		return s.app(r.Arr)
	}
	if !r.HasServer {
		return nil
	}
	kind := map[string]string{"movie": "radarr", "tv": "sonarr"}[r.Type]
	for _, srv := range s.p.servers[r.App] {
		if srv.ID == r.ServerID && srv.Kind == kind && srv.Is4K == r.Is4K {
			return s.resolve(srv.Ref, kind)
		}
	}
	for _, srv := range s.p.servers[r.App] {
		if srv.ID == r.ServerID && srv.Kind == kind {
			return s.resolve(srv.Ref, kind)
		}
	}
	return nil
}

// playersFor lists the media servers that can play a request: the one its
// Seerr checks, of the kind Seerr has an item ID for; every one of that kind
// if it can't be resolved. None: no server Rackward reads can say.
func (s *Snapshot) playersFor(r Request) []*AppState {
	if r.Own {
		return []*AppState{s.app(r.App)}
	}
	var item []string // the kinds its item ID is for
	switch {
	case r.ServerItem != "":
		item = mediaBrowserKinds
	case r.RatingKey != "":
		item = []string{"plex"}
	}
	var kinds []string
	var out []*AppState
	for _, p := range s.p.players[r.App] {
		if item != nil && !slices.Contains(item, p.Kinds[0]) {
			continue
		}
		kinds = append(kinds, p.Kinds...)
		if a := s.resolve(p.Ref, p.Kinds...); a != nil {
			out = append(out, a)
		}
	}
	if len(out) > 0 {
		return out
	}
	if kinds == nil {
		kinds = item
	}
	if kinds == nil {
		kinds = seerrPlayerKinds
	}
	for _, k := range kinds {
		out = append(out, s.ofKind(k)...)
	}
	return out
}

// downloadersOf lists the download clients an *arr uses (every one if none of
// its references resolve).
func (s *Snapshot) downloadersOf(arr string) []*AppState {
	a := s.app(arr)
	var out []*AppState
	if a != nil {
		for _, r := range a.Refs {
			if r.Role == "download" {
				if d := s.resolve(r, downloaderKinds...); d != nil {
					out = append(out, d)
				}
			}
		}
	}
	if len(out) == 0 {
		for _, k := range downloaderKinds {
			out = append(out, s.ofKind(k)...)
		}
	}
	return out
}

func (s *Snapshot) ofKind(kind string) []*AppState {
	var out []*AppState
	for _, a := range s.Apps {
		if a.Kind == kind {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
