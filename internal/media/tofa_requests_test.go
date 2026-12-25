package media

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/store"
)

// asked is the Tofa stack with these requests in it, and these answers of the *arr apps.
func asked(t *testing.T, requests string, answers map[string]string) collector.Raw {
	t.Helper()
	raw := serverFixture(t, "tofa")
	raw["tofa-01/info.json"] = []byte(`{"version":"0.14.0","requests_available":true}`)
	raw["tofa-01/"+tofaRequestsFile] = []byte(`{"requests":[` + requests + `]}`)
	for name, body := range answers {
		if body == "" {
			delete(raw, name)
			continue
		}
		raw[name] = []byte(body)
	}
	return raw
}

func movieAsked(status, more string) string {
	return `{"id":"00000000-0000-4000-8000-000000000201","title":"Salt Road","media_type":"movie","tmdb_id":9100,"status":"` + status +
		`","created_at":"2026-12-20T12:00:00Z","updated_at":"2026-12-20T12:00:00Z"` + more + `}`
}

// The *arr's answer when it has Salt Road, without its file and with it.
const (
	saltWanted = `[{"id":7,"title":"Salt Road","year":2025,"isAvailable":true,"path":"/data/movies/Salt Road (2025)","titleSlug":"9100","added":"2026-12-23T11:00:00Z"}]`
	saltHere   = `[{"id":7,"title":"Salt Road","year":2025,"isAvailable":true,"hasFile":true,"path":"/data/movies/Salt Road (2025)","titleSlug":"9100","movieFile":{"relativePath":"Salt Road.mkv"}}]`
	saltQueue  = `{"totalRecords":1,"records":[{"id":70,"movieId":7,"downloadId":"abc","status":"downloading","trackedDownloadState":"downloading","trackedDownloadStatus":"ok","size":100,"sizeleft":25,"added":"2026-12-23T11:30:00Z"}]}`
	findSalt   = "radarr-01/" + findMovieDir + "9100.json"
)

func only(t *testing.T, st *store.MediaState) store.MediaRequest {
	t.Helper()
	if len(st.Requests) != 1 {
		t.Fatalf("%d requests: %+v", len(st.Requests), st.Requests)
	}
	return st.Requests[0]
}

// Every status Tofa gives, and what the Radarr that is asked says (decision 0127).
func TestTofaRequestStages(t *testing.T) {
	for _, x := range []struct {
		name, request string
		answers       map[string]string
		want, detail  string // stage@app; a piece of the detail or reason
		stuck, waits  bool
	}{
		{"pending", movieAsked("pending_approval", ""), nil, "pending@tofa-01", "", false, false},
		{"denied", movieAsked("denied", ""), nil, "declined@tofa-01", "", false, false},
		{"available", movieAsked("available", ""), nil, "available@tofa-01", "", false, false},
		{"failed", movieAsked("failed", `,"error_message":"no root folder"`), nil, "sending@tofa-01", "no root folder", true, false},
		{"failed, no reason", movieAsked("failed", ""), nil, "sending@tofa-01", "Tofa couldn't send it", true, false},
		{"retrying", movieAsked("retrying", `,"next_retry_at":"2026-12-23T12:10:00Z"`), map[string]string{findSalt: `[]`}, "sending@tofa-01", "tries again in 10 min", true, false},
		{"by hand", movieAsked("requested", ""), map[string]string{findSalt: `[]`}, "sending@tofa-01", "no Radarr has it", false, true},
		{"sent, not there", movieAsked("requested", `,"service_id":0`), map[string]string{findSalt: `[]`}, "sending@tofa-01", "not in Radarr yet", true, false},
		{"searching", movieAsked("requested", ""), map[string]string{findSalt: saltWanted}, "searching@radarr-01", "", false, false},
		{"downloading", movieAsked("downloading", ""), map[string]string{findSalt: saltWanted, "radarr-01/queue.json": saltQueue}, "downloading@", "", false, false},
		{"in the folder", movieAsked("downloading", ""), map[string]string{findSalt: saltHere}, "adding@tofa-01", "waiting for Tofa to show it", false, false},
		{"show without an ID", `{"id":"b","title":"Low Water","media_type":"tv","tmdb_id":1,"status":"requested","created_at":"2026-12-20T12:00:00Z","updated_at":"2026-12-20T12:00:00Z"}`,
			nil, "sending@tofa-01", "doesn't say which title", false, true},
	} {
		t.Run(x.name, func(t *testing.T) {
			s := parse(t, asked(t, x.request, x.answers))
			st, _ := Build(s, nil, Inventory{}, Options{Stuck: stuck})
			r := only(t, st)
			if r.Stage+"@"+r.StageApp != x.want || r.Stuck != x.stuck || r.Waits != x.waits || !strings.Contains(r.Detail+r.Reason, x.detail) {
				t.Errorf("%s@%s stuck %v waits %v, %q %q", r.Stage, r.StageApp, r.Stuck, r.Waits, r.Detail, r.Reason)
			}
			if r.App != "tofa-01" || r.Title == "" {
				t.Errorf("request %+v", r)
			}
			if a := s.app("tofa-01"); !a.TakesRequests || !slices.Contains(a.Stats, Stat{Label: "requests", Value: "1"}) {
				t.Errorf("app %+v", a)
			}
		})
	}
}

// From approval to the screen, with its Radarr's page kept once it is there.
func TestTofaRequestFollowed(t *testing.T) {
	var prev *store.MediaState
	var ready int
	for i, x := range []struct {
		status string
		find   string
		want   string
	}{{"pending_approval", "", StagePending}, {"requested", saltWanted, StageSearching}, {"downloading", saltHere, StageAdding}, {"available", "", StageAvailable}} {
		s := parse(t, asked(t, movieAsked(x.status, ""), map[string]string{findSalt: x.find}))
		s.At = s.At.Add(time.Duration(i) * time.Minute)
		next, events := Build(s, prev, Inventory{}, Options{Stuck: stuck})
		if r := only(t, next); r.Stage != x.want {
			t.Errorf("%s: %s, want %s", x.status, r.Stage, x.want)
		}
		for _, e := range events {
			if strings.Contains(e.Summary, "playable in tofa-01") {
				ready++
			}
		}
		prev = next
	}
	r := only(t, prev)
	if r.Manager != "radarr-01" || r.ManagerPath != "/movie/9100" || r.Path != "/data/movies/Salt Road (2025)/Salt Road.mkv" || r.Year != 2025 || len(r.Steps) != 4 || ready != 1 {
		t.Errorf("%+v, %d events", r, ready)
	}
}

// A Radarr that is down, or didn't answer this once, may have it: nothing is re-guessed.
func TestTofaRequestUnread(t *testing.T) {
	first, _ := Build(parse(t, asked(t, movieAsked("requested", ""), map[string]string{findSalt: saltWanted})), nil, Inventory{}, Options{Stuck: stuck})
	for name, answers := range map[string]map[string]string{
		"no answer": {findSalt: ""},
		"down":      {findSalt: "", "radarr-01/error.txt": "connection refused"},
	} {
		s := parse(t, asked(t, movieAsked("requested", ""), answers))
		next, _ := Build(s, first, Inventory{}, Options{Stuck: stuck, DownAfter: 1})
		r := only(t, next)
		if r.Stage != StageSearching || r.StageApp != "radarr-01" || (r.Blocked == "radarr-01") != (name == "down") {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func second(t *testing.T, raw collector.Raw, name, url string) {
	t.Helper()
	var m meta
	if err := json.Unmarshal(raw["apps.json"], &m); err != nil {
		t.Fatal(err)
	}
	m.Apps = append(m.Apps, App{Name: name, Kind: "radarr", URL: url})
	raw["apps.json"], _ = json.Marshal(m)
	raw[name+"/system/status.json"] = []byte(`{"version":"4.0"}`)
}

// Two Radarrs: the one downloading it, the first otherwise, and only the one Tofa points at when it does.
func TestTofaRequestTwoRadarrs(t *testing.T) {
	find := "radarr-02/" + findMovieDir + "9100.json"
	for _, x := range []struct{ name, more, first, second, queue, want string }{
		{"the second has it", "", `[]`, saltWanted, "", "radarr-02"},
		{"both have it", "", saltWanted, saltWanted, "", "radarr-01"},
		{"the second downloads it", "", saltWanted, saltWanted, saltQueue, "radarr-02"},
		{"it points at the first", `,"arr_url":"http://10.0.1.6:7878/movie/9100"`, saltWanted, saltWanted, saltQueue, "radarr-01"},
		{"it points at neither", `,"arr_url":"http://10.9.9.9:1"`, `[]`, saltWanted, "", "radarr-02"},
	} {
		raw := asked(t, movieAsked("requested", x.more), map[string]string{findSalt: x.first})
		second(t, raw, "radarr-02", "http://10.0.1.16:7878")
		raw[find] = []byte(x.second)
		if x.queue != "" {
			raw["radarr-02/queue.json"] = []byte(x.queue)
		}
		if got := parse(t, raw).Requests[0].Arr; got != x.want {
			t.Errorf("%s: %q, want %q", x.name, got, x.want)
		}
	}
}

// Without a Radarr there is nobody to ask: the request is in Tofa's list for as long as it takes.
func TestTofaRequestAlone(t *testing.T) {
	raw := asked(t, movieAsked("requested", ""), nil)
	var m meta
	if err := json.Unmarshal(raw["apps.json"], &m); err != nil {
		t.Fatal(err)
	}
	m.Apps = slices.DeleteFunc(m.Apps, func(a App) bool { return a.Kind != "tofa" })
	raw["apps.json"], _ = json.Marshal(m)
	st, _ := Build(parse(t, raw), nil, Inventory{}, Options{Stuck: stuck})
	if r := only(t, st); r.Stage != StageSending || r.Stuck || !r.Waits {
		t.Errorf("%+v", r)
	}
}

// A download a request covers isn't listed a second time as the Radarr's own.
func TestTofaRequestCoversDownload(t *testing.T) {
	st, _ := Build(parse(t, asked(t, movieAsked("downloading", ""), map[string]string{findSalt: saltWanted, "radarr-01/queue.json": saltQueue})), nil, Inventory{}, Options{Stuck: stuck})
	if r := only(t, st); r.App != "tofa-01" || r.Progress != 0.75 {
		t.Errorf("%+v", r)
	}
}

// While Tofa is down, its card stays where it was.
func TestTofaTakesRequestsWhileDown(t *testing.T) {
	first, _ := Build(parse(t, asked(t, movieAsked("requested", ""), nil)), nil, Inventory{}, Options{Stuck: stuck})
	s := parse(t, asked(t, "", map[string]string{"tofa-01/error.txt": "connection refused"}))
	next, _ := Build(s, first, Inventory{}, Options{Stuck: stuck, DownAfter: 1})
	i := slices.IndexFunc(next.Apps, func(a store.MediaApp) bool { return a.Kind == "tofa" })
	if a := next.Apps[i]; a.Status != "down" || !a.TakesRequests {
		t.Errorf("%+v", a)
	}
}

func TestTofaRequestID(t *testing.T) {
	a, b := tofaRequestID("00000000-0000-4000-8000-000000000201"), tofaRequestID("00000000-0000-4000-8000-000000000202")
	if a == b || a != tofaRequestID("00000000-0000-4000-8000-000000000201") || a <= 0 || a >= 1<<53 {
		t.Errorf("%d, %d", a, b)
	}
}

// Who asked, and why one was declined, never gets further than the read; of the Radarr's address only host and port.
func TestTofaRequestsPrune(t *testing.T) {
	b, err := prune("tofa", tofaRequestsFile, []byte(`{"requests":[
		{"id":"a","title":"Salt Road","media_type":"movie","tmdb_id":9100,"status":"denied","requested_by":"SECRET","requested_by_name":"SECRET",
		 "filed_by_name":"SECRET","denial_reason":"SECRET","arr_url":"http://radarr:7878/movie/SECRET?apikey=SECRET","created_at":"2026-12-20T12:00:00Z","updated_at":"2026-12-20T12:00:00Z"},
		{"id":"b","title":"SECRET","media_type":"other","status":"requested","created_at":"2026-12-20T12:00:00Z","updated_at":"2026-12-20T12:00:00Z"}]}`))
	if err != nil || strings.Contains(string(b), "SECRET") || !strings.Contains(string(b), `"http://radarr:7878"`) {
		t.Errorf("%s, %v", b, err)
	}
}

// What is asked, and of whom: the newest requests, nothing when Tofa takes none, and a note when the key may not see them.
func TestTofaRequestsRead(t *testing.T) {
	for _, x := range []struct {
		name         string
		takes        bool
		status       int
		requests     int
		note, looked bool
	}{{"read", true, 200, 2, false, true}, {"off", false, 200, 0, false, false}, {"not for this key", true, 403, 0, true, false}} {
		var seen []string
		tofa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v1/system/info":
				_, _ = fmt.Fprintf(w, `{"version":"0.14.0","requests_available":%v}`, x.takes)
			case "/api/v1/libraries":
				_, _ = w.Write([]byte(`[]`))
			case "/api/v1/requests":
				seen = append(seen, "requests")
				w.WriteHeader(x.status)
				var all []string
				for i := 1; i <= 3; i++ { // the oldest first
					all = append(all, fmt.Sprintf(`{"id":"%d","title":"T%d","media_type":"movie","tmdb_id":%d,"status":"requested","created_at":"2026-12-2%dT12:00:00Z","updated_at":"2026-12-2%dT12:00:00Z"}`, i, i, i, i, i))
				}
				_, _ = w.Write([]byte(`{"requests":[` + strings.Join(all, ",") + `]}`))
			default:
				w.WriteHeader(http.StatusForbidden)
			}
		}))
		var finds []string
		radarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v3/movie":
				finds = append(finds, r.URL.RawQuery)
				_, _ = w.Write([]byte(`[]`))
			case "/api/v3/system/status":
				_, _ = w.Write([]byte(`{"version":"5"}`))
			case "/api/v3/queue":
				_, _ = w.Write([]byte(`{"records":[]}`))
			default:
				_, _ = w.Write([]byte(`[]`))
			}
		}))
		f, err := NewFetcher([]*Source{{App: App{Name: "tofa", Kind: "tofa", URL: tofa.URL}, Key: "k"}, {App: App{Name: "radarr", Kind: "radarr", URL: radarr.URL}, Key: "r"}}, 2*time.Second, 2, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := f.Fetch(context.Background())
		tofa.Close()
		radarr.Close()
		if err != nil {
			t.Fatal(err)
		}
		s := parse(t, raw)
		a := s.app("tofa")
		slices.Sort(finds)
		if len(s.Requests) != x.requests || (len(a.Issues) == 1) != x.note || a.TakesRequests != x.looked || (len(seen) == 1) != x.takes {
			t.Errorf("%s: %d requests, app %+v", x.name, len(s.Requests), a)
		}
		if x.looked && (!slices.Equal(finds, []string{"tmdbId=2", "tmdbId=3"}) || !slices.Contains(a.Stats, Stat{Label: "requests", Value: "3"})) {
			t.Errorf("%s: asked Radarr %v, stats %+v", x.name, finds, a.Stats)
		}
		if !x.looked && len(finds) != 0 {
			t.Errorf("%s: asked Radarr %v", x.name, finds)
		}
	}
}
