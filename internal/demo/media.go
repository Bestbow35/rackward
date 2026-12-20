package demo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The demo's media stack (decision 0087): Seerr, Sonarr, Radarr, Prowlarr, FlareSolverr, qBittorrent, FileFlows and
// Plex on the guests of those names. MediaTransport answers the requests internal/media sends, in process, so its
// real fetch, parse and stage code runs. Every title is invented. Two requests per Period travel from the search to
// Plex; the rest stand still and show one of each thing that can hold a request up.

const (
	movieRoot    = "/mnt/tank/media/movies"
	tvRoot       = "/mnt/tank/media/tv"
	downloadRoot = "/mnt/tank/downloads"
	plexMachine  = "demo000000000000000000000000plex"
	gib          = int64(1) << 30
)

// obj is a JSON object; list a JSON array.
type (
	obj  = map[string]any
	list = []any
)

// mediaItem is a movie or a series on its way.
type mediaItem struct {
	id     int // in Radarr / Sonarr, and in its queue
	req    int // the Seerr request; 0: the app found it itself
	series bool
	title  string
	year   int
	stage  string // pending | sending | unreleased | searching | downloading | importing | processing | adding | available
	ago    time.Duration
	// A series: the episode in the queue, and episodes with a file of those aired.
	season, episode int
	files, wanted   int
	progress        float64
	torrent         string // the torrent's state; "" = downloading
	state, warning  string // the queue's state and why it isn't imported
}

const day = 24 * time.Hour

// stillItems don't move: each is something that holds a request up, or is done.
var stillItems = []mediaItem{
	{id: 101, req: 301, title: "The Paper Lighthouse", year: 2025, stage: "pending", ago: 5 * time.Hour},
	{id: 102, req: 302, title: "A Quiet Signal", year: 2025, stage: "searching", ago: 3 * time.Hour},
	{id: 103, req: 303, title: "The Last Cartographer", year: 1974, stage: "searching", ago: 19 * day},
	{id: 104, req: 304, title: "Kettle Creek", year: 1988, stage: "searching", ago: 33 * day},
	{id: 105, req: 305, title: "Tin Rocket Summer", year: 2003, stage: "searching", ago: 41 * day},
	{id: 106, req: 306, title: "Ninth Floor Garden", year: 1996, stage: "searching", ago: 64 * day},
	{id: 107, req: 307, title: "Winter Arcade", year: 2027, stage: "unreleased", ago: 12 * day},
	{id: 108, req: 308, title: "The Borrowed Island", year: 2027, stage: "unreleased", ago: 26 * day},
	{id: 109, title: "Moonlit Depot", year: 2019, stage: "downloading", ago: 12 * day, progress: 0.41, torrent: "stalledDL"},
	{id: 201, req: 311, series: true, title: "Low Tide Detectives", year: 2022, stage: "searching", ago: 22 * day, files: 9, wanted: 13},
	{id: 202, req: 312, series: true, title: "Workshop Rules", year: 2018, stage: "sending", ago: 2 * day},
	{id: 203, series: true, title: "Greenhouse Five", year: 2021, stage: "downloading", ago: 9 * day, season: 3, episode: 2, torrent: "metaDL"},
	{id: 204, series: true, title: "Cobalt County", year: 2017, stage: "importing", ago: 8 * day, season: 4, episode: 11,
		state: "importBlocked", warning: "Found matching series via grab history, but release was matched to series by ID. Automatic import is not possible."},
	{id: 205, series: true, title: "Signal House", year: 2020, stage: "importing", ago: 6 * day, season: 2, episode: 7,
		warning: "Not an upgrade for existing episode file(s). Existing quality: WEBDL-1080p. New quality: HDTV-720p."},
	{id: 206, series: true, title: "Signal House", year: 2020, stage: "importing", ago: 5 * day, season: 2, episode: 8,
		warning: "Not an upgrade for existing episode file(s). Existing quality: WEBDL-1080p. New quality: HDTV-720p."},
	{id: 207, series: true, title: "The Night Shift Atlas", year: 2023, stage: "importing", ago: 3 * day, season: 1, episode: 5,
		warning: "No files found are eligible for import in " + downloadRoot + "/tv/The.Night.Shift.Atlas.S01E05"},
	{id: 121, req: 291, title: "Glass Orchard", year: 2024, stage: "available", ago: 4 * day},
	{id: 122, req: 290, title: "Copper Valley", year: 2023, stage: "available", ago: 9 * day},
	{id: 123, req: 287, title: "Salt and Static", year: 2025, stage: "available", ago: 13 * day},
	{id: 221, req: 289, series: true, title: "Harbor Lights", year: 2024, stage: "available", ago: 11 * day, files: 10, wanted: 10},
	{id: 222, req: 286, series: true, title: "Signal House", year: 2020, stage: "available", ago: 15 * day, files: 16, wanted: 16},
}

// moverTitles are the requests that travel, one movie and one series per Period, in turn.
var moverTitles = []struct {
	movie, series string
}{
	{"Night Ferry North", "The Long Antenna"},
	{"Half a Compass", "Postcards from Platform Nine"},
	{"The Velvet Meridian", "Borderline Botany"},
	{"Seven Small Engines", "The Lantern Bureau"},
}

// mediaItems is the stack's work at this moment.
func (l *Lab) mediaItems() []mediaItem {
	out := append([]mediaItem(nil), stillItems...)
	up := l.now().Sub(l.start)
	// travel is where a request is after some time under way.
	travel := func(off time.Duration) (stage string, progress float64) {
		m := off.Minutes()
		switch {
		case m < 1.5:
			return "searching", 0
		case m < 7:
			return "downloading", (m - 1.5) / 5.5
		case m < 8.5:
			return "importing", 1
		case m < 11:
			return "processing", 0
		case m < 12.5:
			return "adding", 0
		}
		return "available", 0
	}
	// The series is half a Period ahead, so both halves of the route have something on them. Earlier ones are done.
	for i, shift := range []time.Duration{0, Period / 2} {
		n := int((up + shift) / Period)
		for k := max(0, n-3); k <= n; k++ {
			t := moverTitles[k%len(moverTitles)]
			off := up + shift - time.Duration(k)*Period
			x := mediaItem{id: 1000 + 2*k + i, req: 400 + 2*k + i, series: i == 1, title: t.movie, year: 2026, ago: off}
			if x.series {
				x.title, x.season, x.episode, x.wanted = t.series, 1, 1, 1
			}
			if x.stage, x.progress = travel(off); x.stage == "processing" || x.stage == "adding" || x.stage == "available" {
				x.files = x.wanted
			}
			out = append(out, x)
		}
	}
	// An episode Sonarr fetches by itself: a new one each Period.
	n := int(up / Period)
	off := up - time.Duration(n)*Period
	return append(out, mediaItem{id: 3000 + n, series: true, title: "Harbor Lights", year: 2024, stage: "downloading", ago: off,
		season: 2, episode: n%10 + 1, progress: 0.05 + 0.9*float64(off)/float64(Period)})
}

func (x mediaItem) slug() string {
	if !x.series {
		return strconv.Itoa(x.id + 70000) // Radarr's is the movie's TMDB number
	}
	return strings.ReplaceAll(strings.ToLower(x.title), " ", "-")
}

func (x mediaItem) hash() string { return fmt.Sprintf("de%038x", x.id) }

// release is how the file is named.
func (x mediaItem) release() string {
	name := strings.ReplaceAll(x.title, " ", ".")
	if x.series {
		return fmt.Sprintf("%s.S%02dE%02d.1080p.WEB-DL", name, x.season, x.episode)
	}
	return fmt.Sprintf("%s.%d.2160p.WEB-DL", name, x.year)
}

func (x mediaItem) folder() string { return fmt.Sprintf("%s (%d)", x.title, x.year) }

// queued reports whether it is in Radarr's or Sonarr's queue.
func (x mediaItem) queued() bool { return x.stage == "downloading" || x.stage == "importing" }

// hasFile: imported, so it is in the library folder.
func (x mediaItem) hasFile() bool {
	return x.stage == "processing" || x.stage == "adding" || x.stage == "available"
}

func (x mediaItem) size() int64 {
	if x.series {
		return 3 * gib
	}
	return 22 * gib
}

// mediaRT answers the media apps' requests.
type mediaRT struct{ l *Lab }

// MediaTransport is the demo's network for the media apps: no request leaves the process.
func (l *Lab) MediaTransport() http.RoundTripper { return mediaRT{l} }

func (rt mediaRT) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		_ = r.Body.Close()
	}
	n, _ := strconv.Atoi(r.URL.Port())
	g, _, found := findPort(r.URL.Hostname(), n)
	if !found || !g.running(rt.l.state()) {
		return nil, fmt.Errorf("dial tcp %s: connection refused", net.JoinHostPort(r.URL.Hostname(), r.URL.Port()))
	}
	var v any
	if r.Method == http.MethodGet {
		v = rt.l.mediaAnswer(g.name, r.URL)
	}
	status, typ, body := http.StatusOK, "application/json", []byte(nil)
	switch x := v.(type) {
	case nil:
		status, body = http.StatusNotFound, []byte(`{"error":"not found"}`)
	case string:
		typ, body = "text/plain", []byte(x)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return nil, err
		}
		body = b
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": {typ}}, Body: io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)), Request: r}, nil
}

// mediaAnswer is what a guest's app answers to a path; nil: nothing there.
func (l *Lab) mediaAnswer(guest string, u *url.URL) any {
	switch guest {
	case "seerr":
		return l.seerrAnswer(u.Path)
	case "radarr", "sonarr":
		return l.arrAnswer(guest == "sonarr", strings.TrimPrefix(u.Path, "/api/v3/"))
	case "prowlarr":
		return l.prowlarrAnswer(strings.TrimPrefix(u.Path, "/api/v1/"))
	case "flaresolverr":
		if u.Path == "/" {
			return obj{"msg": "FlareSolverr is ready!", "version": "3.4.2"}
		}
	case "qbittorrent":
		return l.qbitAnswer(u)
	case "fileflows":
		return l.fileflowsAnswer(u)
	case "media-01":
		if u.Port() == "32400" { // its other port is Tautulli
			return l.plexAnswer(u)
		}
	}
	return nil
}

func (l *Lab) seerrAnswer(p string) any {
	server := func(ip string, port int, key, root string) list {
		return list{obj{"id": 0, "hostname": ip, "port": port, "apiKey": key, "activeDirectory": root}}
	}
	switch strings.TrimPrefix(p, "/api/v1/") {
	case "status":
		return obj{"version": "2.7.3", "commitTag": "demo"}
	case "settings/sonarr":
		return server("10.10.1.41", 8989, "demo-sonarr", tvRoot)
	case "settings/radarr":
		return server("10.10.1.40", 7878, "demo-radarr", movieRoot)
	case "settings/plex":
		return obj{"ip": "10.10.1.13", "port": 32400, "machineId": plexMachine}
	case "request":
		out := list{}
		for _, x := range l.mediaItems() {
			if x.req == 0 {
				continue
			}
			at := l.now().Add(-x.ago)
			typ, status, media := "movie", 2, obj{"status": 3, "serviceId": 0, "externalServiceId": x.id}
			if x.series {
				typ = "tv"
			}
			switch x.stage {
			case "pending":
				status, media = 1, obj{"status": 2, "tmdbId": x.id}
			case "sending":
				media = obj{"status": 3, "serviceId": 0, "tmdbId": x.id}
			case "available":
				status, media["status"], media["ratingKey"] = 5, 5, strconv.Itoa(x.id)
			}
			out = append(out, obj{"id": x.req, "status": status, "type": typ, "createdAt": at, "updatedAt": at, "media": media})
		}
		return obj{"pageInfo": obj{"results": len(out)}, "results": out}
	}
	for _, x := range stillItems {
		switch p {
		case fmt.Sprintf("/api/v1/movie/%d", x.id):
			return obj{"title": x.title, "releaseDate": fmt.Sprintf("%d-06-01", x.year)}
		case fmt.Sprintf("/api/v1/tv/%d", x.id):
			return obj{"name": x.title, "firstAirDate": fmt.Sprintf("%d-06-01", x.year)}
		}
	}
	return nil
}

func (l *Lab) arrAnswer(tv bool, p string) any {
	app, root := "Radarr", movieRoot
	if tv {
		app, root = "Sonarr", tvRoot
	}
	switch p {
	case "system/status":
		return obj{"version": map[bool]string{true: "4.0.15.2941", false: "5.26.2.10099"}[tv], "appName": app}
	case "health":
		return list{obj{"source": "IndexerLongTermStatusCheck", "type": "warning",
			"message": "Indexers unavailable due to failures for more than 6 hours: Open Reels"}}
	case "diskspace":
		return list{obj{"path": "/mnt/tank", "freeSpace": 48 << 10 * gib, "totalSpace": 146 << 10 * gib}}
	case "downloadclient":
		return list{obj{"name": "qBittorrent", "implementation": "QBittorrent", "enable": true,
			"fields": list{obj{"name": "host", "value": "10.10.1.39"}, obj{"name": "port", "value": 8080}}}}
	case "indexer":
		return list{obj{"name": "Prowlarr", "implementation": "Torznab", "enableRss": true, "enableAutomaticSearch": true,
			"fields": list{obj{"name": "baseUrl", "value": "http://10.10.1.37:9696/1/"}}}}
	case "rootfolder":
		return list{obj{"path": root, "accessible": true}}
	case "queue":
		recs := list{}
		for _, x := range l.mediaItems() {
			if x.series != tv || !x.queued() {
				continue
			}
			rec := obj{"id": x.id, "title": x.release(), "downloadId": strings.ToUpper(x.hash()), "status": "downloading",
				"trackedDownloadState": "downloading", "trackedDownloadStatus": "ok", "size": x.size(),
				"sizeleft": int64(float64(x.size()) * (1 - x.progress)), "added": l.now().Add(-x.ago)}
			title := obj{"title": x.title, "year": x.year, "titleSlug": x.slug()}
			if x.series {
				rec["seriesId"], rec["series"] = x.id, title
				rec["episode"] = obj{"seasonNumber": x.season, "episodeNumber": x.episode}
			} else {
				rec["movieId"], rec["movie"] = x.id, title
			}
			if x.stage == "importing" {
				rec["status"], rec["trackedDownloadState"], rec["sizeleft"] = "completed", "importPending", 0
				if x.state != "" {
					rec["trackedDownloadState"] = x.state
				}
				if x.warning != "" {
					rec["trackedDownloadStatus"] = "warning"
					rec["statusMessages"] = list{obj{"title": x.release(), "messages": list{x.warning}}}
				}
			}
			recs = append(recs, rec)
		}
		return obj{"totalRecords": len(recs), "records": recs}
	case "movie":
		return radarrList()
	case "series":
		return sonarrList()
	}
	_, id, ok := strings.Cut(p, "/")
	if !ok {
		return nil
	}
	for _, x := range l.mediaItems() {
		if x.series != tv || strconv.Itoa(x.id) != id || x.stage == "sending" {
			continue
		}
		v := obj{"id": x.id, "title": x.title, "year": x.year, "titleSlug": x.slug(), "path": root + "/" + x.folder(),
			"rootFolderPath": root, "added": l.now().Add(-x.ago)}
		if tv {
			v["statistics"] = obj{"episodeFileCount": x.files, "episodeCount": x.wanted}
			return v
		}
		v["hasFile"], v["isAvailable"] = x.hasFile(), x.stage != "unreleased"
		if x.hasFile() {
			v["movieFile"] = obj{"relativePath": x.release() + ".mkv"}
		}
		return v
	}
	return nil
}

func (l *Lab) prowlarrAnswer(p string) any {
	base := func(name, u string) obj {
		return obj{"name": name, "implementation": name, "enable": true, "fields": list{obj{"name": "baseUrl", "value": u}}}
	}
	switch p {
	case "system/status":
		return obj{"version": "2.0.5.5160", "appName": "Prowlarr"}
	case "health":
		return list{obj{"source": "IndexerLongTermStatusCheck", "type": "warning",
			"message": "Indexers unavailable due to failures for more than 6 hours: Open Reels"}}
	case "applications":
		return list{base("Sonarr", "http://10.10.1.41:8989"), base("Radarr", "http://10.10.1.40:7878")}
	case "indexerproxy":
		return list{obj{"name": "FlareSolverr", "implementation": "FlareSolverr", "enable": true,
			"fields": list{obj{"name": "host", "value": "http://10.10.1.38:8191/"}}}}
	case "indexerstatus":
		return list{obj{"indexerId": 4, "disabledTill": l.now().Add(2 * time.Hour)}}
	case "indexer":
		out := list{}
		for i, n := range []string{"Public Archive", "Cinema Commons", "Episode Exchange", "Open Reels", "Film Society"} {
			out = append(out, obj{"id": i + 1, "name": n, "enable": true})
		}
		return out
	}
	return nil
}

func (l *Lab) qbitAnswer(u *url.URL) any {
	switch u.Path {
	case "/api/v2/app/version":
		return "v5.1.2"
	case "/api/v2/transfer/info":
		down := int64(0)
		for _, x := range l.mediaItems() {
			if x.stage == "downloading" && x.torrent == "" {
				down += 14 << 20
			}
		}
		return obj{"connection_status": "connected", "dl_info_speed": down, "up_info_speed": 3 << 20}
	case "/api/v2/torrents/info":
		want := u.Query().Get("hashes")
		out := list{}
		for _, x := range l.mediaItems() {
			if !x.queued() || (want != "" && !strings.Contains(want, x.hash())) {
				continue
			}
			sub, state, speed := "movies", "downloading", int64(14<<20)
			if x.series {
				sub = "tv"
			}
			done := x.progress
			switch {
			case x.stage == "importing":
				state, speed, done = "stalledUP", 0, 1
			case x.torrent != "":
				state, speed = x.torrent, 0
			}
			out = append(out, obj{"hash": x.hash(), "state": state, "progress": done, "dlspeed": speed, "size": x.size(),
				"completed": int64(float64(x.size()) * done), "save_path": downloadRoot + "/" + sub,
				"content_path": downloadRoot + "/" + sub + "/" + x.release()})
		}
		if want == "" { // what still seeds
			for i := range 38 {
				out = append(out, obj{"hash": fmt.Sprintf("5e%038x", i), "state": "stalledUP", "progress": 1, "size": 45 * gib,
					"completed": 45 * gib, "save_path": downloadRoot + "/movies"})
			}
		}
		return out
	}
	return nil
}

func (l *Lab) fileflowsAnswer(u *url.URL) any {
	files := list{}
	for _, x := range l.mediaItems() {
		if x.stage != "processing" {
			continue
		}
		rel, lib := x.folder()+"/"+x.release()+".mkv", "movies"
		if x.series {
			rel, lib = x.folder()+"/Season 1/"+x.release()+".mkv", "tv"
		}
		files = append(files, obj{"dn": rel, "lu": lib, "s": 2, "dt": l.now().Add(-time.Minute)})
	}
	switch u.Path {
	case "/api/status":
		return obj{"queue": 0, "processing": len(files), "processed": 1184}
	case "/api/library":
		return list{obj{"Uid": "movies", "Name": "Movies", "Path": movieRoot, "Enabled": true},
			obj{"Uid": "tv", "Name": "TV", "Path": tvRoot, "Enabled": true}}
	case "/api/library-file/status":
		return list{obj{"Status": 1, "StatusCount": 1184}}
	case "/api/library-file/list-all":
		if u.Query().Get("status") == "2" {
			return files
		}
		return list{}
	}
	return nil
}

func (l *Lab) plexAnswer(u *url.URL) any {
	box := func(v obj) obj { return obj{"MediaContainer": v} }
	switch u.Path {
	case "/identity":
		return box(obj{"machineIdentifier": plexMachine, "version": "1.42.1.10060"})
	case "/library/sections":
		return box(obj{"Directory": list{
			obj{"key": "1", "type": "movie", "title": "Movies", "Location": list{obj{"path": movieRoot}}},
			obj{"key": "2", "type": "show", "title": "TV Shows", "Location": list{obj{"path": tvRoot}}}}})
	case "/status/sessions":
		return box(obj{"size": 2})
	}
	if key, ok := strings.CutPrefix(u.Path, "/library/metadata/"); ok {
		for _, x := range l.mediaItems() {
			if strconv.Itoa(x.id) != key || x.stage != "available" {
				continue
			}
			v := obj{"ratingKey": key, "type": "show", "title": x.title, "leafCount": x.files}
			if !x.series {
				v = obj{"ratingKey": key, "type": "movie", "title": x.title, "Media": list{obj{"Part": list{
					obj{"file": movieRoot + "/" + x.folder() + "/" + x.release() + ".mkv"}}}}}
			}
			return box(obj{"Metadata": list{v}})
		}
		return nil
	}
	if strings.HasSuffix(u.Path, "/all") {
		q := u.Query()
		from, _ := strconv.Atoi(q.Get("X-Plex-Container-Start"))
		size, _ := strconv.Atoi(q.Get("X-Plex-Container-Size"))
		all := plexList(q.Get("type"))
		from = min(max(from, 0), len(all))
		page := all[from:min(len(all), from+max(size, 1))]
		return box(obj{"size": len(page), "totalSize": len(all), "Metadata": page})
	}
	return nil
}

// --- the libraries ---

// held is one title of the libraries, made up from two words.
type held struct {
	id       int
	title    string
	year     int
	size     int64
	episodes int
}

func (h held) folder() string { return fmt.Sprintf("%s (%d)", h.title, h.year) }

func heldTitles(first, second []string, ids int, size int64, episodes int) []held {
	var out []held
	for i, a := range first {
		for j, b := range second {
			h := fnv.New32a()
			_, _ = h.Write([]byte(a + b))
			n := int64(h.Sum32())
			x := held{id: ids + i*len(second) + j, title: "The " + a + " " + b, year: 1960 + int(n%65)}
			x.size = size/2 + size*(n%1000)/1000
			if episodes > 0 {
				x.episodes = episodes/2 + int(n/7)%episodes
			}
			out = append(out, x)
		}
	}
	return out
}

func heldMovies() []held {
	return heldTitles([]string{"Amber", "Broken", "Crimson", "Distant", "Electric", "Forgotten", "Golden", "Hidden", "Iron", "Jade",
		"Kindly", "Lonely", "Marble", "Northern", "Open", "Painted", "Quiet", "Restless", "Silver", "Tidal", "Upper", "Velvet",
		"Wandering", "Yellow"}, []string{"Archive", "Bridge", "Carousel", "Dial", "Engine", "Ferry", "Garden", "Harvest", "Inlet",
		"Junction", "Kite", "Lantern", "Meridian", "Notebook", "Orchard", "Parade", "Quarry", "Railway", "Season", "Telescope",
		"Umbrella", "Voyage", "Workshop", "Zeppelin"}, 10000, 60*gib, 0)
}

func heldShows() []held {
	return heldTitles([]string{"Coastal", "Evening", "Garden", "Midnight", "Mountain", "Neighborhood", "Railway", "Sunday"},
		[]string{"Bureau", "Club", "Detectives", "Diaries", "Files", "Kitchen", "League", "Mysteries", "Patrol", "Repairs",
			"Stories", "Workshop"}, 20000, 280*gib, 60)
}

// What differs between the apps, so the comparison has something to say.
func notInPlex(i int) bool     { return i == 40 || i == 200 || i == 431 }
func notDownloaded(i int) bool { return i%41 == 7 }
func fewerInPlex(i int) bool   { return i == 12 || i == 55 }

func radarrList() list {
	out := list{}
	for i, h := range heldMovies() {
		v := obj{"title": h.title, "year": h.year, "tmdbId": h.id, "monitored": true, "isAvailable": true, "hasFile": !notDownloaded(i),
			"path": movieRoot + "/" + h.folder(), "rootFolderPath": movieRoot}
		if !notDownloaded(i) {
			v["sizeOnDisk"], v["movieFile"] = h.size, obj{"relativePath": h.title + ".mkv"}
		}
		out = append(out, v)
	}
	return out
}

func sonarrList() list {
	out := list{}
	for i, h := range heldShows() {
		aired := h.episodes
		if i%9 == 4 {
			aired += 3
		}
		out = append(out, obj{"title": h.title, "year": h.year, "tvdbId": h.id, "monitored": true, "path": tvRoot + "/" + h.folder(),
			"rootFolderPath": tvRoot, "statistics": obj{"episodeFileCount": h.episodes, "episodeCount": aired, "sizeOnDisk": h.size}})
	}
	return out
}

// plexList is one of Plex's lists: 1 the movies, 2 the shows, 4 every episode.
func plexList(typ string) list {
	out := list{}
	file := func(p string, size int64) list { return list{obj{"Part": list{obj{"file": p, "size": size}}}} }
	switch typ {
	case "1":
		for i, h := range heldMovies() {
			if notDownloaded(i) || notInPlex(i) {
				continue
			}
			out = append(out, obj{"ratingKey": strconv.Itoa(h.id), "title": h.title, "year": h.year,
				"Guid": list{obj{"id": fmt.Sprintf("tmdb://%d", h.id)}}, "Media": file(movieRoot+"/"+h.folder()+"/"+h.title+".mkv", h.size)})
		}
		out = append(out, obj{"ratingKey": "19999", "title": "Family Videos", "year": 2021, "Media": file(movieRoot+"/Family Videos/2021.mkv", 4*gib)})
	case "2", "4":
		for i, h := range heldShows() {
			key := strconv.Itoa(h.id)
			if typ == "2" {
				out = append(out, obj{"ratingKey": key, "title": h.title, "year": h.year, "Guid": list{obj{"id": "tvdb://" + key}}})
				continue
			}
			n := h.episodes
			if fewerInPlex(i) {
				n -= 2
			}
			for e := range n {
				out = append(out, obj{"ratingKey": fmt.Sprintf("%s%03d", key, e), "grandparentRatingKey": key, "title": fmt.Sprintf("Episode %d", e+1),
					"Media": file(fmt.Sprintf("%s/%s/Season 1/E%03d.mkv", tvRoot, h.folder(), e+1), h.size/int64(h.episodes))})
			}
		}
	}
	return out
}
