package media

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// The fixture is a scrubbed recording of a real stack: Seerr, Sonarr, Radarr,
// Prowlarr, FlareSolverr, Byparr, qBittorrent, FileFlows and Plex.
const fixture = "../../testdata/media/stack"

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(fixture)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func parse(t *testing.T, raw collector.Raw) *Snapshot {
	t.Helper()
	s, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func kindOf(s *Snapshot) map[string]string {
	out := map[string]string{}
	for _, a := range s.Apps {
		out[a.Name] = a.Kind
	}
	return out
}

func appOfKind(t *testing.T, s *Snapshot, kind string) string {
	t.Helper()
	for _, a := range s.Apps {
		if a.Kind == kind {
			return a.Name
		}
	}
	t.Fatalf("no %s app", kind)
	return ""
}

var stuck = Thresholds{StageSending: 30 * time.Minute, StageSearching: 24 * time.Hour, StageDownloading: 6 * time.Hour,
	StageImporting: time.Hour, StageProcessing: 2 * time.Hour, StageAdding: time.Hour, Blocked: 15 * time.Minute}

func TestParseFixture(t *testing.T) {
	s := parse(t, load(t))
	if len(s.Apps) != 9 {
		t.Fatalf("apps = %d", len(s.Apps))
	}
	for _, a := range s.Apps {
		if !a.Up {
			t.Errorf("%s (%s) down: %s", a.Name, a.Kind, a.Error)
		}
	}
	if len(s.Requests) != 50 {
		t.Errorf("requests = %d", len(s.Requests))
	}
	// Seerr's servers resolve by API key (it reaches them through a port forward,
	// so the address alone wouldn't match).
	for _, r := range s.Requests {
		if r.HasServer {
			if a := s.arrFor(r); a == nil || a.Kind != map[string]string{"movie": "radarr", "tv": "sonarr"}[r.Type] {
				t.Fatalf("request %d (%s): arr = %v", r.ID, r.Type, a)
			}
		}
	}
	if len(s.Items[appOfKind(t, s, "radarr")]) == 0 || len(s.Items[appOfKind(t, s, "sonarr")]) == 0 {
		t.Error("no Sonarr/Radarr items looked up")
	}
	if len(s.Torrents) == 0 || len(s.FFFiles) == 0 || len(s.PlexItems) == 0 {
		t.Errorf("torrents %d, FileFlows files %d, Plex items %d", len(s.Torrents), len(s.FFFiles), len(s.PlexItems))
	}
}

// Recordings never hold secrets: keys are KeyIDs, other settings fields are gone.
func TestFixtureHasNoSecrets(t *testing.T) {
	for name, b := range load(t) {
		for _, bad := range []string{`"password"`, `"username"`, "X-Api-Key", "X-Plex-Token"} {
			if bytes.Contains(b, []byte(bad)) {
				t.Errorf("%s contains %s", name, bad)
			}
		}
		if bytes.Contains(b, []byte(`"apiKey"`)) && !bytes.Contains(b, []byte(`"apiKey": "keyid:`)) {
			t.Errorf("%s has an API key that isn't a KeyID", name)
		}
	}
}

func TestPruneDropsSecrets(t *testing.T) {
	in := `[{"name":"qBit","implementation":"QBittorrent","enable":true,"fields":[
		{"name":"host","value":"10.0.0.5"},{"name":"port","value":8080},{"name":"username","value":"admin"},
		{"name":"password","value":"hunter2"},{"name":"apiKey","value":"abc"}]}]`
	out, err := prune("radarr", "downloadclient.json", []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"hunter2", "admin", "abc", "password"} {
		if bytes.Contains(out, []byte(s)) {
			t.Errorf("pruned output still has %q: %s", s, out)
		}
	}
	srv, err := prune("seerr", "settings/radarr.json", []byte(`[{"id":0,"hostname":"10.0.0.9","port":7878,"apiKey":"0123456789abcdef"}]`))
	if err != nil || bytes.Contains(srv, []byte("0123456789abcdef")) || !bytes.Contains(srv, []byte(KeyID("0123456789abcdef"))) {
		t.Fatalf("seerr key not replaced: %s (%v)", srv, err)
	}
}

func TestPipelineFromFixture(t *testing.T) {
	s := parse(t, load(t))
	st, evs := Build(s, nil, Inventory{}, Options{Stuck: stuck})
	if len(evs) != 0 {
		t.Fatalf("first round: %d events, want none (a baseline)", len(evs))
	}
	k := kindOf(s)
	edges := map[string]bool{}
	for _, e := range st.Edges {
		edges[k[e.From]+"→"+k[e.To]+" "+e.Role] = true
	}
	// Every edge comes from the apps' own settings or files they share.
	for _, want := range []string{"seerr→sonarr server", "seerr→radarr server", "seerr→plex library",
		"sonarr→qbittorrent download", "radarr→qbittorrent download", "sonarr→prowlarr indexer", "radarr→prowlarr indexer",
		"prowlarr→sonarr app", "prowlarr→radarr app", "prowlarr→flaresolverr proxy", "radarr→fileflows files", "radarr→plex files"} {
		if !edges[want] {
			t.Errorf("missing edge %s; have %v", want, edges)
		}
	}
	count := map[string]int{}
	for _, r := range st.Requests {
		if k[r.App] != "seerr" {
			continue // a download an *arr found itself (TestMonitoredDownloads)
		}
		count[r.Stage]++
		if r.Stage == StageAvailable && (r.Stuck || r.AvailableAt.IsZero()) {
			t.Errorf("available request %s: stuck %v, available_at %v", r.Key(), r.Stuck, r.AvailableAt)
		}
		if r.Stage == StageUnreleased && r.Stuck {
			t.Errorf("unreleased request %s is stuck", r.Key())
		}
		if len(r.Steps) != 1 || r.Title == "" {
			t.Errorf("request %s: steps %v title %q", r.Key(), r.Steps, r.Title)
		}
	}
	if count[StageAvailable] != 20 || count[StageSearching] != 26 || count[StageUnreleased] != 3 || count[StageDownloading] != 1 {
		t.Errorf("stages = %v", count)
	}
	for _, a := range st.Apps {
		if a.Status != "up" {
			t.Errorf("%s: %s", a.Name, a.Status)
		}
	}
}

// A download in an *arr's queue that no request covers is followed too: named from the queue, at its download
// stage, with the path the download client reports (decision 0086).
func TestMonitoredDownloads(t *testing.T) {
	s := parse(t, load(t))
	k := kindOf(s)
	sonarr := appOfKind(t, s, "sonarr")
	const itemID, recordID = 987654, 4242
	s.Queue[sonarr] = append(s.Queue[sonarr], QueueItem{ItemID: itemID, ID: recordID, DownloadID: "feedface", Status: "downloading",
		State: "downloading", TrackState: "ok", Size: 100, Left: 40, Added: s.At.Add(-time.Hour), Title: "Example Show", Year: 2024,
		Season: 2, Episode: 4})
	s.Torrents["feedface"] = Torrent{App: appOfKind(t, s, "qbittorrent"), Hash: "feedface", State: "downloading", Progress: 0.6,
		Path: "/downloads/Example.Show.S02E04"}
	st, evs := Build(s, nil, Inventory{}, Options{Stuck: stuck})
	if len(evs) != 0 {
		t.Fatalf("first round: %v", kinds(evs))
	}
	keys := map[string]bool{}
	monitored := 0
	for _, r := range st.Requests {
		if keys[r.Key()] {
			t.Errorf("two requests with the key %s", r.Key())
		}
		keys[r.Key()] = true
		if k[r.App] == "seerr" {
			continue
		}
		monitored++
		if r.Title == "" || (r.Stage != StageDownloading && r.Stage != StageImporting) {
			t.Errorf("monitored %s: title %q stage %s", r.Key(), r.Title, r.Stage)
		}
		if r.App == sonarr && r.ID == recordID {
			if r.Title != "Example Show · S02E04" || r.Year != 2024 || r.Type != "tv" || r.DownloadPath != "/downloads/Example.Show.S02E04" ||
				r.Stage != StageDownloading || r.Progress < 0.59 || r.Progress > 0.61 {
				t.Errorf("the added download = %+v", r)
			}
		}
	}
	if !keys[fmt.Sprintf("%s/%d", sonarr, recordID)] || monitored > maxMonitored {
		t.Errorf("monitored %d, has the added one: %v", monitored, keys[fmt.Sprintf("%s/%d", sonarr, recordID)])
	}
}

// A download waiting to be imported says why, in its app's words, and links to its page there (decision 0087). A
// warning holds it up at once but makes it stuck only after the threshold; a blocked import is stuck right away.
func TestWhyAnImportWaits(t *testing.T) {
	raw := load(t)
	sonarr := appOfKind(t, parse(t, raw), "sonarr")
	const rec = `{"id":%d,"seriesId":%d,"downloadId":"%s","status":"completed","trackedDownloadState":"%s",` +
		`"trackedDownloadStatus":"warning","size":100,"sizeleft":0,"statusMessages":[{"title":"x.mkv","messages":["%s"]}],` +
		`"series":{"title":"Example Show","year":2024,"titleSlug":"example-show"},"episode":{"seasonNumber":1,"episodeNumber":%d}}`
	raw[sonarr+"/queue.json"] = []byte(`{"totalRecords":2,"records":[` +
		fmt.Sprintf(rec, 9001, 990001, "aa01", "importPending", "Not an upgrade for existing episode file(s)", 1) + "," +
		fmt.Sprintf(rec, 9002, 990002, "aa02", "importBlocked", "Automatic import is not possible", 2) + `]}`)
	s := parse(t, raw)
	o := Options{Stuck: stuck}
	st, _ := Build(s, nil, Inventory{}, o)
	find := func(id int) store.MediaRequest {
		for _, r := range st.Requests {
			if r.App == sonarr && r.ID == id {
				return r
			}
		}
		t.Fatalf("download %d isn't followed", id)
		return store.MediaRequest{}
	}
	if r := find(9001); r.Stage != StageImporting || !r.Held || r.Stuck || r.Detail != "Not an upgrade for existing episode file(s)" ||
		r.Manager != sonarr || r.ManagerPath != "/series/example-show" {
		t.Errorf("warned import = %+v", r)
	}
	if r := find(9002); !r.Stuck || r.Reason != "import blocked: Automatic import is not possible" {
		t.Errorf("blocked import = %+v", r)
	}
	st, _ = Build(parse(t, at(t, raw, s.At.Add(2*time.Hour))), st, Inventory{}, o)
	if r := find(9001); !r.Stuck || !strings.HasSuffix(r.Reason, ": Not an upgrade for existing episode file(s)") {
		t.Errorf("warned import after the threshold = %+v", r)
	}
}

// A request neither Sonarr nor Radarr has yet takes its title from Seerr (decision 0087).
func TestRequestTitleFromSeerr(t *testing.T) {
	raw := load(t)
	seerr := appOfKind(t, parse(t, raw), "seerr")
	raw[seerr+"/request.json"] = []byte(`{"pageInfo":{"results":2},"results":[` +
		`{"id":7001,"type":"movie","status":1,"createdAt":"2026-11-20T10:00:00.000Z","media":{"tmdbId":990101,"status":2}},` +
		`{"id":7002,"type":"tv","status":1,"createdAt":"2026-11-20T10:00:00.000Z","media":{"tmdbId":990102,"status":2}}]}`)
	var asked []string
	for _, e := range phase2Needs(parse(t, raw))[seerr] {
		asked = append(asked, e.file)
	}
	if !slices.Contains(asked, "movie/990101.json") || !slices.Contains(asked, "tv/990102.json") {
		t.Errorf("asks Seerr for %v", asked)
	}
	raw[seerr+"/movie/990101.json"] = []byte(`{"title":"Example Movie","releaseDate":"2024-03-01"}`)
	st, _ := Build(parse(t, raw), nil, Inventory{}, Options{Stuck: stuck})
	got := map[int]string{}
	for _, r := range st.Requests {
		if r.App == seerr {
			got[r.ID] = title(r)
		}
	}
	if got[7001] != "Example Movie (2024)" || got[7002] != "tv request 7002" {
		t.Errorf("titles = %v", got)
	}
}

// down makes an app fail to answer in a recording.
func down(raw collector.Raw, app string) collector.Raw {
	out := collector.Raw{}
	for k, v := range raw {
		if !strings.HasPrefix(k, app+"/") {
			out[k] = v
		}
	}
	out[app+"/error.txt"] = []byte("GET /api/v3/system/status: dial tcp: connect: connection refused")
	return out
}

// at moves a recording's clock.
func at(t *testing.T, raw collector.Raw, when time.Time) collector.Raw {
	t.Helper()
	out := collector.Raw{}
	for k, v := range raw {
		out[k] = v
	}
	old := parse(t, raw).At.Format(time.RFC3339Nano)
	out["apps.json"] = bytes.Replace(raw["apps.json"], []byte(old), []byte(when.UTC().Format(time.RFC3339Nano)), 1)
	return out
}

func kinds(evs []model.Event) []string {
	var out []string
	for _, e := range evs {
		out = append(out, string(e.Kind))
	}
	return out
}

// A stage that stops answering: one blip is not an outage; two rounds are.
// Requests waiting on it are blocked (held at their stage), and stuck once it
// has been down for the blocked threshold. Back up: one up event, requests
// unstuck.
func TestStageDownBlocksItsRequests(t *testing.T) {
	raw := load(t)
	t0 := parse(t, raw).At
	radarr := appOfKind(t, parse(t, raw), "radarr")
	o := Options{Stuck: stuck}
	st, _ := Build(parse(t, raw), nil, Inventory{}, o)
	round := func(r collector.Raw, d time.Duration) []model.Event {
		var evs []model.Event
		st, evs = Build(parse(t, at(t, r, t0.Add(d))), st, Inventory{}, o)
		return evs
	}
	if evs := round(raw, time.Minute); len(evs) != 0 {
		t.Fatalf("no change → %v", kinds(evs))
	}
	if evs := round(down(raw, radarr), 2*time.Minute); len(evs) != 0 {
		t.Fatalf("one failed round → %v, want nothing yet", kinds(evs))
	}
	evs := round(down(raw, radarr), 3*time.Minute)
	if got := kinds(evs); fmt.Sprint(got) != "[media_stage_down]" || evs[0].Subject != "app:"+radarr {
		t.Fatalf("second failed round → %v", evs)
	}
	waiting, unreleased := 0, 0
	for _, r := range st.Requests {
		if r.StageApp == radarr {
			waiting++
			if r.Blocked != radarr {
				t.Errorf("%s at %s not blocked", r.Key(), r.Stage)
			}
			if r.Stage == StageUnreleased {
				unreleased++
			}
		}
	}
	if waiting != 22 || unreleased != 3 {
		t.Fatalf("waiting at radarr: %d (%d unreleased)", waiting, unreleased)
	}
	// 15 min after it went down, the requests that weren't stuck already are.
	evs = round(down(raw, radarr), 19*time.Minute)
	if len(evs) != unreleased {
		t.Fatalf("blocked threshold → %v, want %d media_request_stuck", kinds(evs), unreleased)
	}
	for _, e := range evs {
		if e.Kind != model.EventMediaRequestStuck || !strings.Contains(e.Summary, "waiting on "+radarr) {
			t.Errorf("event %s: %s", e.Kind, e.Summary)
		}
	}
	evs = round(raw, 20*time.Minute)
	c := map[string]int{}
	for _, k := range kinds(evs) {
		c[k]++
	}
	if c["media_stage_up"] != 1 || c["media_request_unstuck"] != unreleased || len(evs) != 1+unreleased {
		t.Fatalf("back up → %v", kinds(evs))
	}
}

// A request that reaches Plex gets an available notice, and its steps.
func TestRequestBecomesAvailable(t *testing.T) {
	raw := load(t)
	s := parse(t, raw)
	st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
	var r Request
	for _, x := range s.Requests {
		if x.Type == "movie" && x.Status == 2 && x.RatingKey == "" {
			r = x
			break
		}
	}
	if r.ID == 0 {
		t.Skip("no movie request in progress in the fixture")
	}
	plex := appOfKind(t, s, "plex")
	s2 := parse(t, at(t, raw, s.At.Add(time.Hour)))
	for i := range s2.Requests {
		if s2.Requests[i].ID == r.ID {
			s2.Requests[i].RatingKey, s2.Requests[i].MediaState = "999999", 5
		}
	}
	s2.PlexItems["999999"] = PlexItem{App: plex, Key: "999999", Type: "movie", Playable: true, Files: []string{"/x/y.mkv"}}
	next, evs := Build(s2, st, Inventory{}, Options{Stuck: stuck})
	if fmt.Sprint(kinds(evs)) != "[media_request_available]" {
		t.Fatalf("events %v", kinds(evs))
	}
	for _, x := range next.Requests {
		if x.ID == r.ID {
			if x.Stage != StageAvailable || len(x.Steps) != 2 || x.Steps[1].Stage != StageAvailable {
				t.Fatalf("request = %+v", x)
			}
		}
	}
}

// Some seasons of a series: Seerr calls the series partially available for good, and completes the request (issue 13).
func TestRequestForSomeSeasons(t *testing.T) {
	for _, x := range []struct {
		what          string
		status, media int
		playable      bool
		want          string
	}{
		{"its seasons are there", 5, 4, true, StageAvailable},
		{"the whole series is there", 5, 5, true, StageAvailable},
		{"not all of them yet", 2, 4, true, StageAdding},
		{"completed, but not in Plex", 5, 4, false, StageAdding},
		{"completed, and removed since", 5, 7, true, StageAdding},
	} {
		s := parse(t, load(t))
		plex, seerr, sonarr := appOfKind(t, s, "plex"), appOfKind(t, s, "seerr"), appOfKind(t, s, "sonarr")
		var r Request
		for _, q := range s.Requests {
			if q.App == seerr && q.Type == "tv" && q.HasServer {
				r = q
				break
			}
		}
		if r.ID == 0 {
			t.Fatal("no TV request in the fixture")
		}
		r.Status, r.MediaState, r.RatingKey, r.ItemID = x.status, x.media, "999999", 999999
		s.Requests, s.Queue, s.FFFiles = []Request{r}, nil, nil
		s.Items[sonarr][999999] = ArrItem{ID: 999999, Title: "Some Series", HasFile: true, Available: true, Files: 8, Wanted: 8}
		s.PlexItems["999999"] = PlexItem{App: plex, Key: "999999", Type: "show", Playable: x.playable}
		st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
		if got := st.Requests[0].Stage; got != x.want {
			t.Errorf("%s: %s, want %s", x.what, got, x.want)
		}
	}
}

// A season that is still airing, with every aired episode in: nothing is stuck, however long the rest takes (issue 39).
func TestSeasonStillAiring(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	next := time.Date(2027, 1, 3, 12, 0, 0, 0, time.UTC)
	for _, x := range []struct {
		what     string
		media    int
		files    int
		next     time.Time
		plex     *PlexItem
		want     string
		itsStuck bool
		toCome   bool
	}{
		{"all aired episodes are in", 4, 2, next, &PlexItem{Playable: true, Episodes: 2}, StageUnreleased, false, false},
		{"the media server didn't say how many", 4, 2, next, nil, StageUnreleased, false, false},
		{"one of them isn't in Plex", 4, 2, next, &PlexItem{Playable: true, Episodes: 1}, StageAdding, true, false},
		{"Plex has nothing of it", 4, 2, next, &PlexItem{}, StageAdding, true, false},
		{"Seerr sees none of it", 3, 2, next, nil, StageAdding, true, false},
		{"no more episodes to come", 4, 2, time.Time{}, &PlexItem{Playable: true, Episodes: 2}, StageAdding, true, false},
		{"a season is announced without a date", 4, 2, time.Time{}, &PlexItem{Playable: true, Episodes: 2}, StageUnreleased, false, true},
		{"announced, but one that aired isn't in Plex", 4, 2, time.Time{}, &PlexItem{Playable: true, Episodes: 1}, StageAdding, true, true},
		{"one that aired is missing", 4, 1, next, &PlexItem{Playable: true, Episodes: 1}, StageSearching, false, false},
	} {
		s := parse(t, load(t))
		plex, seerr, sonarr := appOfKind(t, s, "plex"), appOfKind(t, s, "seerr"), appOfKind(t, s, "sonarr")
		var r Request
		for _, q := range s.Requests {
			if q.App == seerr && q.Type == "tv" && q.HasServer {
				r = q
				break
			}
		}
		r.Status, r.MediaState, r.RatingKey, r.ItemID = 2, x.media, "999999", 999999
		s.Requests, s.Queue, s.FFFiles = []Request{r}, nil, nil
		s.Items[sonarr][999999] = ArrItem{ID: 999999, Title: "Some Series", HasFile: x.files == 2, Available: true, Files: x.files, Wanted: 2, Next: x.next, ToCome: x.toCome}
		if x.plex != nil {
			x.plex.App, x.plex.Key, x.plex.Type = plex, "999999", "show"
			s.PlexItems["999999"] = *x.plex
		}
		s.At = now
		st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
		s.At = now.Add(3 * time.Hour)
		st, _ = Build(s, st, Inventory{}, Options{Stuck: stuck})
		got := st.Requests[0]
		if got.Stage != x.want || got.Stuck != x.itsStuck {
			t.Errorf("%s: %s, stuck %v (%s), want %s, stuck %v", x.what, got.Stage, got.Stuck, got.Detail, x.want, x.itsStuck)
		}
		detail := "up to date, next episode on 3 Jan"
		if x.next.IsZero() {
			detail = "up to date, more episodes to come"
		}
		if x.want == StageUnreleased && got.Detail != detail {
			t.Errorf("%s: %q", x.what, got.Detail)
		}
	}
}

// A requested season that is only announced has no air date, so Sonarr names no next episode (issue 95).
func TestSeasonAnnounced(t *testing.T) {
	const aired = `{"seasonNumber": 1, "monitored": true, "statistics": {"previousAiring": "2026-05-01T00:00:00Z", "episodeCount": 8, "totalEpisodeCount": 8}}`
	for _, x := range []struct {
		what, season string
		toCome       bool
	}{
		{"announced", `{"seasonNumber": 2, "monitored": true, "statistics": {"episodeCount": 0, "totalEpisodeCount": 8}}`, true},
		{"not watched", `{"seasonNumber": 2, "monitored": false, "statistics": {"episodeCount": 0, "totalEpisodeCount": 8}}`, false},
		{"without episodes", `{"seasonNumber": 2, "monitored": true, "statistics": {"episodeCount": 0, "totalEpisodeCount": 0}}`, false},
		{"it aired", `{"seasonNumber": 2, "monitored": true, "statistics": {"previousAiring": "2026-06-01T00:00:00Z", "episodeCount": 0, "totalEpisodeCount": 8}}`, false},
		{"specials", `{"seasonNumber": 0, "monitored": true, "statistics": {"episodeCount": 0, "totalEpisodeCount": 3}}`, false},
	} {
		var v struct {
			Seasons []arrSeason `json:"seasons"`
		}
		if err := json.Unmarshal([]byte(`{"seasons": [`+aired+`, `+x.season+`]}`), &v); err != nil {
			t.Fatal(err)
		}
		if got := slices.ContainsFunc(v.Seasons, arrSeason.toCome); got != x.toCome {
			t.Errorf("%s: %v, want %v", x.what, got, x.toCome)
		}
	}
}

func TestDeviceMatch(t *testing.T) {
	inv := Inventory{
		State:    diffStateWith("dev_a", "10.0.3.18"),
		Services: []store.Service{{ID: 7, DeviceID: "dev_a", Port: 7878}, {ID: 8, DeviceID: "dev_a", Port: 22}},
	}
	if d, s := matchDevice("http://10.0.3.18:7878", inv); d != "dev_a" || s != 7 {
		t.Fatalf("got %s %d", d, s)
	}
	if d, _ := matchDevice("http://radarr.lab.example:7878", inv); d != "" {
		t.Fatal("matched a name without DNS")
	}
}

func TestHuman(t *testing.T) {
	for d, want := range map[time.Duration]string{30 * time.Second: "30 s", 12 * time.Minute: "12 min",
		5 * time.Hour: "5 h", 72 * time.Hour: "3 days"} {
		if got := Human(d); got != want {
			t.Errorf("Human(%s) = %q, want %q", d, got, want)
		}
	}
}

func diffStateWith(dev, ip string) *diff.State {
	return &diff.State{Devices: []diff.Device{{Device: model.Device{ID: dev}, Present: true}},
		Addresses: []model.Address{{DeviceID: dev, IP: ip}}}
}

// Seerr reaches Radarr/Sonarr through a port forward: that address becomes an
// alias of the app (by API key), and a checked service there an alias service.
func TestAliasesFromForward(t *testing.T) {
	s := parse(t, load(t))
	var seerrRef Ref
	for _, a := range s.Apps {
		if a.Kind == "seerr" {
			for _, r := range a.Refs {
				if r.Role == "server" && r.Port == 7878 {
					seerrRef = r
				}
			}
		}
	}
	if seerrRef.Host == "" {
		t.Fatal("no Seerr → Radarr reference in the fixture")
	}
	alias := seerrRef.Host + ":7878"
	inv := Inventory{State: diffStateWith("dev_router", seerrRef.Host),
		Services: []store.Service{{ID: 11, DeviceID: "dev_router", Port: 7878, Check: store.Check{Target: "http://" + alias + "/"}}}}
	st, _ := Build(s, nil, inv, Options{Stuck: stuck})
	for _, a := range st.Apps {
		if a.Kind == "radarr" {
			if !slices.Contains(a.Aliases, alias) || !slices.Contains(a.AliasServices, int64(11)) {
				t.Fatalf("radarr aliases %v services %v", a.Aliases, a.AliasServices)
			}
			return
		}
	}
	t.Fatal("no radarr")
}

// An app that reports another version than last round: one version_changed (M19).
func TestAppVersionChanged(t *testing.T) {
	raw := load(t)
	t0 := parse(t, raw).At
	radarr := appOfKind(t, parse(t, raw), "radarr")
	o := Options{Stuck: stuck}
	st, _ := Build(parse(t, raw), nil, Inventory{}, o)
	s := parse(t, at(t, raw, t0.Add(time.Minute)))
	var old string
	for i := range s.Apps {
		if s.Apps[i].Name == radarr {
			old, s.Apps[i].Version = s.Apps[i].Version, "9.9.9.9999"
		}
	}
	_, evs := Build(s, st, Inventory{}, o)
	if len(evs) != 1 || evs[0].Kind != model.EventVersionChanged || evs[0].Subject != "version:media:"+radarr ||
		evs[0].Summary != fmt.Sprintf("%s: radarr %s → 9.9.9.9999", radarr, old) {
		t.Fatalf("events = %+v", evs)
	}
}
