package media

// Requests made in Tofa itself (decision 0127). It hands them to a Sonarr or
// Radarr of its own choice, or keeps them in a list for someone to add by
// hand, and doesn't tell a read-only key which. So the Sonarr and Radarr on
// the Media page are asked whether they have the title.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
)

const (
	tofaRequestsFile = "requests.json"
	// Where an *arr's answers to "do you have this title" are kept. Not under
	// movie/ and series/, which are single items.
	findMovieDir  = "find-movie/"
	findSeriesDir = "find-series/"
)

// tofaRequests keeps what a request is about and how far it is. Who asked,
// for whom, and why one was declined are dropped.
type tofaRequests struct {
	Requests []tofaRequest `json:"requests"`
	// Rackward's own notes: how many there were before only the newest were
	// kept, and that Tofa doesn't show them to this key.
	Total   int  `json:"total,omitempty"`
	Refused bool `json:"refused,omitempty"`
}

type tofaRequest struct {
	ID        string     `json:"id" scrub:"guid"`
	Title     string     `json:"title" scrub:"label"`
	MediaType string     `json:"media_type"` // movie | tv | other
	TmdbID    int        `json:"tmdb_id" scrub:"id"`
	TvdbID    int        `json:"tvdb_id,omitempty" scrub:"id"`
	Status    string     `json:"status"` // pending_approval | requested | downloading | available | denied | failed | retrying
	Is4k      bool       `json:"is4k,omitempty"`
	Created   time.Time  `json:"created_at"`
	Updated   time.Time  `json:"updated_at"`
	Error     string     `json:"error_message,omitempty" scrub:"label"`
	NextRetry *time.Time `json:"next_retry_at,omitempty"`
	ServiceID *int       `json:"service_id,omitempty"`
	ArrURL    string     `json:"arr_url,omitempty"` // only the address: its page there names the title
}

// tidy leaves out what isn't a movie or a show, and of the address it was sent to all but host and port.
func (q *tofaRequests) tidy() {
	q.Requests = slices.DeleteFunc(q.Requests, func(x tofaRequest) bool { return x.MediaType != "movie" && x.MediaType != "tv" })
	for i := range q.Requests {
		if h, p := hostPort(q.Requests[i].ArrURL, 0); h != "" {
			q.Requests[i].ArrURL = "http://" + net.JoinHostPort(h, strconv.Itoa(p))
		} else {
			q.Requests[i].ArrURL = ""
		}
	}
}

// tofaRequests reads the requests made in it. The answer is the whole list: only the newest are kept.
func (f *Fetcher) tofaRequests(ctx context.Context, s *Source, w *raw) (warns []string) {
	b, _ := f.fetched(w, s.Name+"/"+tofaInfoFile)
	var info tofaInfo
	if json.Unmarshal(b, &info) != nil || !info.Requests {
		return nil
	}
	var v tofaRequests
	err := f.get(ctx, s, w, tofaRequestsFile, "/api/v1/requests")
	switch {
	case err != nil && mayRefuse(err):
		v.Refused = true
	case err != nil:
		return []string{err.Error()}
	default:
		b, _ := f.fetched(w, s.Name+"/"+tofaRequestsFile)
		if err := json.Unmarshal(b, &v); err != nil {
			return []string{err.Error()}
		}
	}
	v.Total = len(v.Requests)
	slices.SortStableFunc(v.Requests, func(a, b tofaRequest) int { return b.Created.Compare(a.Created) })
	v.Requests = v.Requests[:min(len(v.Requests), f.Requests)]
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return []string{err.Error()}
	}
	w.put(s.Name+"/"+tofaRequestsFile, out)
	return nil
}

// tofaRequestID is a number for a request, whose ID in Tofa is a UUID: always the same one, and small enough to stay
// exact as a number in the browser.
func tofaRequestID(id string) int {
	h := sha256.Sum256([]byte(id))
	return int(binary.BigEndian.Uint64(h[:8]) >> 12) //nolint:gosec // 52 bits fit
}

func (s *Snapshot) parseTofaRequests(st *AppState, f map[string][]byte, issue func(level, format string, a ...any)) error {
	return decode(f, tofaRequestsFile, &tofaRequests{}, func(v *tofaRequests) {
		if v.Refused {
			st.TakesRequests = false // none to show, and no saying whether there are any
			issue("info", "it doesn't show the requests made in it to this key")
			return
		}
		name, pending := playerName(config.MediaTofa), 0
		for _, x := range v.Requests {
			r := Request{App: st.Name, ID: tofaRequestID(x.ID), Type: x.MediaType, Title: x.Title, Status: 2, Created: x.Created,
				Updated: x.Updated, TmdbID: x.TmdbID, TvdbID: x.TvdbID, Is4K: x.Is4k, Own: true, Sent: x.ServiceID != nil}
			r.ArrHost, r.ArrPort = hostPort(x.ArrURL, 0)
			switch x.Status {
			case "pending_approval":
				r.Status = 1
				pending++
			case "denied":
				r.Status = 3
			case "available":
				r.Ready = true
			case "failed":
				r.Failed = cmp.Or(x.Error, name+" couldn't send it")
			case "retrying":
				r.Failed, r.Retry = cmp.Or(x.Error, name+" couldn't send it"), true
				if x.NextRetry != nil {
					r.Next = *x.NextRetry
				}
			}
			s.Requests = append(s.Requests, r)
		}
		st.Stats = append(st.Stats, Stat{Label: "requests", Value: strconv.Itoa(max(v.Total, len(v.Requests)))})
		if pending > 0 {
			st.Stats = append(st.Stats, Stat{Label: "waiting for approval", Value: strconv.Itoa(pending)})
		}
	})
}

// --- which Sonarr or Radarr has it ---

// managerOf is the kind of app that looks after what a request is for.
func (r Request) managerOf() string {
	return map[string]string{"movie": config.MediaRadarr, "tv": config.MediaSonarr}[r.Type]
}

// sought: Sonarr or Radarr may have it, and have to be asked.
func (r Request) sought() bool {
	return r.Own && r.Status == 2 && !r.Ready && (r.Failed == "" || r.Retry) && r.find().path != ""
}

// find is how its Sonarr or Radarr is asked for it. No path: it has no ID they know.
func (r Request) find() endpoint {
	switch {
	case r.Type == "movie" && r.TmdbID > 0:
		id := strconv.Itoa(r.TmdbID)
		return endpoint{findMovieDir + id + ".json", "/api/v3/movie?tmdbId=" + id}
	case r.Type == "tv" && r.TvdbID > 0:
		id := strconv.Itoa(r.TvdbID)
		return endpoint{findSeriesDir + id + ".json", "/api/v3/series?tvdbId=" + id}
	}
	return endpoint{}
}

// candidates are the apps that may have it: the one it points at, else every one of that kind.
func (s *Snapshot) candidates(r Request) []*AppState {
	kind := r.managerOf()
	if a := s.resolve(Ref{Host: r.ArrHost, Port: r.ArrPort}, kind); a != nil {
		return []*AppState{a}
	}
	var out []*AppState
	for _, a := range s.Apps { // in the order they are set up
		if a.Kind == kind {
			out = append(out, a)
		}
	}
	return out
}

// found records that an app answered whether it has a title, and which item that is.
func (s *Snapshot) found(app, file string, id int) {
	if s.p.found[app] == nil {
		s.p.found[app] = map[string]int{}
	}
	s.p.found[app][file] = id
}

// linkRequests finds the Sonarr or Radarr entry of each request whose app doesn't say it. In several: the one that is
// downloading it, else the first.
func (s *Snapshot) linkRequests() {
	for i := range s.Requests {
		r := &s.Requests[i]
		if !r.sought() {
			continue
		}
		file, queued := r.find().file, false
		for _, a := range s.candidates(*r) {
			id, answered := s.p.found[a.Name][file]
			if !a.Up || !answered {
				r.Unread = cmp.Or(r.Unread, a.Name)
				continue
			}
			if id == 0 {
				continue
			}
			inQueue := slices.ContainsFunc(s.Queue[a.Name], func(q QueueItem) bool { return q.ItemID == id })
			if r.Arr == "" || inQueue && !queued {
				r.Arr, r.ItemID, r.HasServer, queued = a.Name, id, true, inQueue
			}
		}
	}
}

// ownStage places a request its app says all there is to say about; false when it is followed through the Sonarr or
// Radarr that has it.
func (b *builder) ownStage(r Request) (placed, bool) {
	asked := b.player(r.App)
	at := placed{stage: StageSending, app: r.App, since: r.Updated, progress: -1}
	kind := map[string]string{"movie": "Radarr", "tv": "Sonarr"}[r.Type]
	switch {
	case r.Ready:
		return placed{stage: StageAvailable, app: r.App, progress: -1}, true
	case r.Failed != "" && !r.Retry:
		at.reason = r.Failed
	case r.Arr != "":
		return placed{}, false
	case r.Unread != "": // it may be there
		return placed{app: r.Unread, progress: -1}, true
	case r.Retry:
		again := "again by itself"
		if d := r.Next.Sub(b.now); d > 0 {
			again = "again in " + Human(d)
		}
		at.detail = fmt.Sprintf("%s. %s tries %s", strings.TrimSuffix(r.Failed, "."), asked, again)
		at.why = at.detail
	case r.find().path == "":
		at.waits, at.detail = true, fmt.Sprintf("%s doesn't say which title this is in %s", asked, kind)
	case len(b.s.candidates(r)) == 0 && r.Sent:
		at.waits, at.detail = true, fmt.Sprintf("%s sent it to a %s that isn't on this page", asked, kind)
	case len(b.s.candidates(r)) == 0:
		at.waits, at.detail = true, fmt.Sprintf("it is in %s's list, for someone to add", asked)
	case r.Sent:
		at.detail = "not in " + kind + " yet"
	default:
		at.waits, at.detail = true, fmt.Sprintf("it is in %s's list: no %s has it", asked, kind)
	}
	return at, true
}
