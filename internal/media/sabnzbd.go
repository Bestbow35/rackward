package media

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/store"
)

// SABnzbd (decision 0092): the Usenet counterpart of qBittorrent. Its whole
// API is GET /api?mode=…, the ones that change something included, and its key
// goes in the address. So GET only isn't enough here: sabReads lets nothing
// but the reads below leave.

// downloaderKinds are the download clients, for one release or the other.
var downloaderKinds = []string{"qbittorrent", "sabnzbd"}

// IsDownloader: the kind is a download client.
func IsDownloader(kind string) bool { return slices.Contains(downloaderKinds, kind) }

const (
	sabQueueFile   = "queue.json"
	sabHistoryFile = "history.json"
	sabStatusFile  = "status.json"
	// sabHistory: how many finished downloads are read. What is being unpacked comes first, then the newest.
	sabHistory = 100
)

func sabBase() []endpoint {
	return []endpoint{{sabQueueFile, "/api?output=json&mode=queue"},
		{sabHistoryFile, "/api?output=json&mode=history&limit=" + strconv.Itoa(sabHistory)},
		// skip_dashboard: without it SABnzbd looks up its public address on the internet each time.
		{sabStatusFile, "/api?output=json&mode=fullstatus&skip_dashboard=1"}}
}

// sabParams: the only parameters sent, and for mode the only values. Every
// call that changes something needs another mode, or a name with one of these.
var sabParams = map[string][]string{"output": {"json"}, "mode": {"queue", "history", "fullstatus"},
	"limit": nil, "skip_dashboard": nil}

// sabReads refuses any request that isn't one of SABnzbd's reads.
type sabReads struct{ next http.RoundTripper }

func (t sabReads) RoundTrip(r *http.Request) (*http.Response, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	ok := err == nil && r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/api") && len(q["mode"]) == 1
	for k, v := range q {
		allowed, known := sabParams[k]
		ok = ok && known && len(v) == 1 && (allowed == nil || slices.Contains(allowed, v[0]))
	}
	if !ok {
		return nil, errors.New("refused: not one of the SABnzbd reads Rackward uses")
	}
	return t.next.RoundTrip(r)
}

// sabAuth adds the key to the address: SABnzbd reads it nowhere else. httpx keeps queries out of its errors.
func sabAuth(r *http.Request, key string) {
	q := r.URL.Query()
	q.Set("apikey", key)
	r.URL.RawQuery = q.Encode()
}

// errSabKey: the key isn't its API key.
var errSabKey = errors.New("it refused the key: copy the API Key from SABnzbd's Config → General (the NZB Key can't read the queue). Rackward waits 30 minutes between tries with the same key, because SABnzbd logs a warning for each one")

// sabRefused: SABnzbd before 4 says so with a normal answer.
func sabRefused(body []byte) bool { return len(body) < 300 && bytes.Contains(body, []byte("API Key")) }

// sabError says what a refusal means.
func sabError(err error) error {
	var se *httpx.StatusError
	if !errors.As(err, &se) || se.Code != http.StatusForbidden && se.Code != http.StatusUnauthorized {
		return err
	}
	switch {
	case strings.Contains(se.Body, "Hostname"):
		return errors.New("it doesn't accept the name in its address: use its IP address, or add the name to host_whitelist in SABnzbd's Config → Special")
	case strings.Contains(se.Body, "Access denied"), strings.Contains(se.Body, "access denied"):
		return errors.New("it refuses Rackward's network: allow it in SABnzbd's Config → General (External internet access, or List of local ranges)")
	}
	return errSabKey
}

// --- wire types: what is kept of its answers. The release names, passwords and logs they hold aren't. ---

type sabQueue struct {
	Queue *struct {
		Version string `json:"version"`
		Paused  bool   `json:"paused"`
		KBps    string `json:"kbpersec"`
		Total   int    `json:"noofslots_total"`
		Slots   []struct {
			ID     string `json:"nzo_id" scrub:"serial"`
			Status string `json:"status"`
			MB     string `json:"mb"`
			MBLeft string `json:"mbleft"`
		} `json:"slots"`
	} `json:"queue"`
}

type sabHistoryList struct {
	History struct {
		Slots []struct {
			ID          string `json:"nzo_id" scrub:"serial"`
			Status      string `json:"status"`
			Completed   int64  `json:"completed"`
			Storage     string `json:"storage,omitempty" scrub:"path"`
			FailMessage string `json:"fail_message,omitempty" scrub:"label"`
		} `json:"slots"`
	} `json:"history"`
}

type sabStatus struct {
	Status struct {
		CompleteDir string `json:"completedir,omitempty" scrub:"root"`
		Servers     []struct {
			Active bool   `json:"serveractive"`
			Error  string `json:"servererror,omitempty" scrub:"label"`
		} `json:"servers"`
	} `json:"status"`
}

func sabWireType(file string) any {
	switch file {
	case sabQueueFile:
		return &sabQueue{}
	case sabHistoryFile:
		return &sabHistoryList{}
	case sabStatusFile:
		return &sabStatus{}
	}
	return nil
}

// reSabOwn is the folder SABnzbd saves in until it's given another: in its
// user's home, on its own machine. "Downloads" in it says nothing about a NAS.
var reSabOwn = regexp.MustCompile(`^(/root|/home/[^/]+|/var/lib/[^/]+|/config)/Downloads/complete$`)

// sabWorking is what SABnzbd does with a finished download before it can be imported.
var sabWorking = map[string]string{"QuickCheck": "checking it", "Verifying": "checking it", "Repairing": "repairing it",
	"Extracting": "unpacking it", "Moving": "moving it", "Running": "running its script", "Queued": "waiting to be unpacked",
	"Fetching": "fetching repair files"}

func (s *Snapshot) parseSab(st *AppState, f map[string][]byte) error {
	t := &store.MediaTorrents{}
	speedNow, paused, queued := int64(0), false, 0
	if err := decode(f, sabQueueFile, &sabQueue{}, func(v *sabQueue) {
		if v.Queue == nil {
			return
		}
		st.Version, paused = v.Queue.Version, v.Queue.Paused
		kb, _ := strconv.ParseFloat(v.Queue.KBps, 64)
		speedNow, queued = int64(kb*1024), max(v.Queue.Total, len(v.Queue.Slots))
		for _, x := range v.Queue.Slots {
			mb, _ := strconv.ParseFloat(x.MB, 64)
			left, _ := strconv.ParseFloat(x.MBLeft, 64)
			d := Torrent{App: st.Name, Hash: strings.ToLower(x.ID)}
			if mb > 0 {
				d.Progress = min(1, max(0, 1-left/mb))
			}
			switch {
			case x.Status == "Paused" || paused:
				t.Stopped++
				d.Detail, d.Held = "paused in SABnzbd", true
			case x.Status == "Propagating":
				t.Queued++
				d.Detail = "waiting until its post is old enough (propagation delay)"
			case x.Status == "Checking":
				t.Checking++
				d.Detail = "checking that it's complete"
			case t.Downloading == 0 && speedNow > 0: // one at a time, from the top, whatever it calls the others
				t.Downloading++
				d.Speed = speedNow
			default:
				t.Queued++
				d.Detail = "waiting its turn in SABnzbd"
			}
			t.Size += int64(mb * (1 << 20))
			t.Done += int64((mb - left) * (1 << 20))
			s.Torrents[d.Hash] = d
		}
	}); err != nil {
		return err
	}
	unpacking, failed := 0, 0
	if err := decode(f, sabHistoryFile, &sabHistoryList{}, func(v *sabHistoryList) {
		for _, x := range v.History.Slots {
			d := Torrent{App: st.Name, Hash: strings.ToLower(x.ID), Progress: 1}
			switch {
			case x.Status == "Completed":
				d.Path = x.Storage
			case x.Status == "Failed":
				// Not stuck yet: Sonarr / Radarr usually drop it and look for another release.
				d.Detail, d.Held = "SABnzbd couldn't finish it", true
				if m := strings.TrimSpace(x.FailMessage); m != "" {
					d.Detail += ": " + m
				}
				if s.At.Sub(time.Unix(x.Completed, 0)) < 24*time.Hour {
					failed++
				}
			case sabWorking[x.Status] != "":
				unpacking++
				d.Detail = sabWorking[x.Status]
			default:
				continue
			}
			s.Torrents[d.Hash] = d
		}
	}); err != nil {
		return err
	}
	t.Checking += unpacking
	t.Total = queued + unpacking
	st.Torrents = t
	st.Stats = append(st.Stats, Stat{Label: "down", Value: speed(speedNow)}, Stat{Label: "queue", Value: strconv.Itoa(queued)},
		Stat{Label: "downloading", Value: strconv.Itoa(t.Downloading)})
	if unpacking > 0 {
		st.Stats = append(st.Stats, Stat{Label: "unpacking", Value: strconv.Itoa(unpacking)})
	}
	if failed > 0 {
		st.Stats = append(st.Stats, Stat{Label: "failed today", Value: strconv.Itoa(failed)})
	}
	if paused {
		st.Stats = append(st.Stats, Stat{Label: "state", Value: "paused"})
		st.Issues = append(st.Issues, Issue{Level: "info", Source: "SABnzbd", Message: "Its queue is paused."})
	}
	return decode(f, sabStatusFile, &sabStatus{}, func(v *sabStatus) {
		if d := strings.TrimRight(v.Status.CompleteDir, `/\`); path.IsAbs(d) && !reSabOwn.MatchString(d) {
			st.Folders.SavePaths = []string{d}
		}
		on := 0
		var errs []string
		for _, x := range v.Status.Servers {
			if e := strings.TrimSpace(x.Error); e != "" {
				errs = append(errs, e)
			} else if x.Active {
				on++
			}
		}
		for _, e := range errs {
			lvl := "warning"
			if on == 0 {
				lvl = "error" // none left to download from
			}
			st.Issues = append(st.Issues, Issue{Level: lvl, Source: "SABnzbd", Message: fmt.Sprintf("a news server fails: %s", e)})
		}
	})
}
