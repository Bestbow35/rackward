package media

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// Audiobookshelf (decision 0100): plays the books folder, and podcasts. Some
// of its GET addresses change things (restore a backup, match a whole
// library), so absReads lets nothing but the reads below leave.

const (
	absLibrariesFile = "libraries.json"
	absStatusFile    = "status.json"
	absTasksFile     = "tasks.json"
	absSessionsFile  = "sessions.json"
	absIssuesDir     = "issues/"
	// absListening: a session stays open for hours after its player stopped;
	// one that plays reports in at least once a minute.
	absListening = 3 * time.Minute
)

func absBase() []endpoint {
	return []endpoint{{absLibrariesFile, "/api/libraries?include=stats"}, // first: it needs the key, the status doesn't
		{absStatusFile, "/status"}, {absTasksFile, "/api/tasks"}, {absSessionsFile, "/api/sessions/open"}}
}

// absIssues asks how many items of a library lost their files: one item and the count.
func absIssues(library string) endpoint {
	return endpoint{absIssuesDir + library + ".json", "/api/libraries/" + url.PathEscape(library) + "/items?filter=issues&limit=1&minified=1"}
}

var reAbsRead = regexp.MustCompile(`/(status|api/(libraries(/[^/]+/items)?|tasks|sessions/open))$`)

// absReads refuses any request that isn't one of Audiobookshelf's reads.
type absReads struct{ next http.RoundTripper }

func (t absReads) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || !reAbsRead.MatchString(r.URL.EscapedPath()) {
		return nil, errors.New("refused: not one of the Audiobookshelf reads Rackward uses")
	}
	return t.next.RoundTrip(r)
}

// --- wire types: what is kept of its answers. Who listens to what is dropped. ---

type absLibraries struct {
	Libraries []struct {
		ID        string `json:"id" scrub:"guid"`
		Name      string `json:"name" scrub:"label"`
		MediaType string `json:"mediaType"` // book | podcast
		Folders   []struct {
			FullPath string `json:"fullPath" scrub:"root"`
		} `json:"folders"`
		LastScan int64 `json:"lastScan,omitempty"` // milliseconds
		Stats    *struct {
			TotalItems    int     `json:"totalItems"`
			TotalSize     int64   `json:"totalSize"`
			TotalDuration float64 `json:"totalDuration"` // seconds
		} `json:"stats,omitempty"`
	} `json:"libraries"`
}

type absStatus struct {
	App           string `json:"app"` // audiobookshelf
	ServerVersion string `json:"serverVersion"`
}

type absTasks struct {
	Tasks []struct {
		Action     string `json:"action"`
		IsFinished bool   `json:"isFinished"`
	} `json:"tasks"`
}

type absSession struct {
	UpdatedAt int64 `json:"updatedAt"` // milliseconds
}

type absSessions struct {
	Sessions      []absSession `json:"sessions"`
	ShareSessions []absSession `json:"shareSessions,omitempty"`
}

type absIssueCount struct {
	Total int `json:"total"`
}

func absWireType(file string) any {
	switch file {
	case absLibrariesFile:
		return &absLibraries{}
	case absStatusFile:
		return &absStatus{}
	case absTasksFile:
		return &absTasks{}
	case absSessionsFile:
		return &absSessions{}
	}
	if strings.HasPrefix(file, absIssuesDir) {
		return &absIssueCount{}
	}
	return nil
}

func (s *Snapshot) parseAudiobookshelf(st *AppState, f map[string][]byte) error {
	if err := decode(f, absStatusFile, &absStatus{}, func(v *absStatus) {
		st.Version = strings.TrimPrefix(v.ServerVersion, "v")
	}); err != nil {
		return err
	}
	warn := func(format string, a ...any) {
		st.Issues = append(st.Issues, Issue{Level: "warning", Source: "Audiobookshelf", Message: fmt.Sprintf(format, a...)})
	}
	stat := func(label string, n int) { st.Stats = append(st.Stats, Stat{Label: label, Value: strconv.Itoa(n)}) }

	running := false
	if err := decode(f, absTasksFile, &absTasks{}, func(v *absTasks) {
		for _, t := range v.Tasks {
			running = running || t.Action == "library-scan" && !t.IsFinished
		}
	}); err != nil {
		return err
	}
	if err := decode(f, absLibrariesFile, &absLibraries{}, func(v *absLibraries) {
		items, seconds, scanned := map[string]int{}, 0.0, map[string]bool{}
		var last int64
		for _, l := range v.Libraries {
			sec := store.MediaSection{Key: l.ID, Title: l.Name, Type: l.MediaType}
			for _, x := range l.Folders {
				sec.Roots = append(sec.Roots, strings.TrimSuffix(x.FullPath, "/"))
			}
			if l.Stats != nil {
				sec.Items, sec.Size = l.Stats.TotalItems, l.Stats.TotalSize
				seconds += l.Stats.TotalDuration
			}
			items[l.MediaType] += sec.Items
			scanned[l.MediaType] = scanned[l.MediaType] || l.LastScan > 0
			last = max(last, l.LastScan)
			st.Folders.Sections = append(st.Folders.Sections, sec)
			st.Roots = append(st.Roots, sec.Roots...)
		}
		if running || last > 0 {
			st.Scan = &store.MediaScan{Running: running}
			if last > 0 {
				at := time.UnixMilli(last).UTC()
				st.Scan.EndedAt, st.Scan.Result = &at, "ok"
			}
		}
		if len(v.Libraries) == 0 {
			warn("It shows no library: add one in Audiobookshelf, or let the key's user see the libraries there are.")
			return
		}
		_, books := items["book"]
		if books {
			stat("books", items["book"])
		}
		if n, ok := items["podcast"]; ok {
			stat("podcasts", n)
		}
		if h := int(seconds / 3600); h > 0 {
			stat("hours", h)
		}
		if books && items["book"] == 0 && scanned["book"] && !running {
			warn("It has scanned its folders and found no books: check that the library's folder is where your books are, and that Audiobookshelf may read it.")
		}
	}); err != nil {
		return err
	}
	if err := decode(f, absSessionsFile, &absSessions{}, func(v *absSessions) {
		n := 0
		for _, x := range append(v.Sessions, v.ShareSessions...) {
			if s.At.Sub(time.UnixMilli(x.UpdatedAt)) < absListening {
				n++
			}
		}
		stat("playing", n)
	}); err != nil {
		return err
	}
	gone := 0
	for name, b := range f {
		if !strings.HasPrefix(name, absIssuesDir) {
			continue
		}
		var v absIssueCount
		if err := json.Unmarshal(b, &v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		gone += v.Total
	}
	if gone > 0 {
		st.Stats = append(st.Stats, Stat{Label: "missing files", Value: strconv.Itoa(gone), Bad: true})
		what := "1 item has lost its files"
		if gone > 1 {
			what = strconv.Itoa(gone) + " items have lost their files"
		}
		warn("%s: open the library in Audiobookshelf and press Issues. If it is most of them, its folder isn't mounted.", what)
	}
	return nil
}

// identifyAudiobookshelf: its status page names it without a key.
func identifyAudiobookshelf(b []byte) (version string, ok bool) {
	var v absStatus
	if json.Unmarshal(b, &v) != nil || v.App != "audiobookshelf" {
		return "", false
	}
	return strings.TrimPrefix(v.ServerVersion, "v"), true
}
