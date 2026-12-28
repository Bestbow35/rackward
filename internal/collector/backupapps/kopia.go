package backupapps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// FileKopia is Kopia's raw file.
const FileKopia = "sources.json"

// KopiaSources is GET /api/v1/sources of `kopia server`.
type KopiaSources struct {
	Sources []struct {
		Source struct {
			Host     string `json:"host" scrub:"host"`
			UserName string `json:"userName" scrub:"label"`
			Path     string `json:"path" scrub:"path"`
		} `json:"source"`
		Status   string `json:"status"` // IDLE | PENDING | UPLOADING | PAUSED | REMOTE | FAILED…
		Schedule struct {
			IntervalSeconds int64 `json:"intervalSeconds,omitempty"`
			TimeOfDay       []struct {
				Hour int `json:"hour"`
				Min  int `json:"min"`
			} `json:"timeOfDay,omitempty"`
			Manual bool     `json:"manual,omitempty"`
			Cron   []string `json:"cron,omitempty"`
		} `json:"schedule"`
		LastSnapshot *struct {
			StartTime  string `json:"startTime"`
			EndTime    string `json:"endTime"`
			Incomplete string `json:"incomplete,omitempty"`
			Stats      struct {
				TotalSize  int64 `json:"totalSize"`
				ErrorCount int   `json:"errorCount"`
			} `json:"stats"`
		} `json:"lastSnapshot,omitempty"`
		NextSnapshotTime string `json:"nextSnapshotTime,omitempty"`
	} `json:"sources"`
}

var kopiaToken = regexp.MustCompile(`<meta name="kopia-csrf-token" content="([^"]+)"`)

// kopiaHeaders are what Kopia's API wants next to the login: the token in its web page, which belongs to the cookie that came
// with the page. Without them it answers 401, whatever the login. A server started with --disable-csrf-token-checks takes them too.
func kopiaHeaders(page []byte) map[string]string {
	m := kopiaToken.FindSubmatch(page)
	if m == nil {
		return nil
	}
	return map[string]string{"X-Kopia-Csrf-Token": string(m[1])}
}

// NewKopia builds a collector for a Kopia server.
func NewKopia(c config.BackupApp, log *slog.Logger) (*Collector, error) {
	x, err := newCollector(KindKopia, c, log, httpx.Options{Auth: basicAuth(c), Cookies: true})
	if err != nil {
		return nil, err
	}
	x.parse = ParseKopia
	x.fetch = func(ctx context.Context, c *Collector) (collector.Raw, error) {
		page, err := c.do(ctx, "GET", "/", "", "", nil)
		var se *httpx.StatusError
		if err != nil && (!errors.As(err, &se) || se.Code != http.StatusNotFound) { // 404: a server without its web page
			return nil, err
		}
		b, err := c.do(ctx, "GET", "/api/v1/sources", "", "", kopiaHeaders(page))
		if err != nil {
			return nil, err
		}
		b, err = keep[KopiaSources](FileKopia, b, nil)
		return collector.Raw{FileKopia: b}, err
	}
	return x, nil
}

// ParseKopia turns the sources into a report. A run that fails altogether
// leaves no snapshot, so Kopia tells it only by the last one getting old.
func ParseKopia(name string, raw collector.Raw) (*collector.Snapshot, error) {
	return report(name, KindKopia, raw, FileKopia, func(info *model.BackupInfo, b []byte) error {
		var in KopiaSources
		if err := json.Unmarshal(b, &in); err != nil {
			return err
		}
		for _, s := range in.Sources {
			what := s.Source.Host + ": " + s.Source.Path
			j := model.BackupJob{ID: s.Source.UserName + "@" + s.Source.Host + ":" + s.Source.Path, Name: what, Type: model.JobBackup, Enabled: true,
				NextRun: rfc(s.NextSnapshotTime)}
			var when []string
			if e := everyWords(time.Duration(s.Schedule.IntervalSeconds) * time.Second); e != "" {
				when = append(when, e)
			}
			for _, t := range s.Schedule.TimeOfDay {
				when = append(when, fmt.Sprintf("%02d:%02d", t.Hour, t.Min))
			}
			when = append(when, s.Schedule.Cron...)
			switch {
			case s.Schedule.Manual:
				j.Schedule = "by hand"
			case s.Status == "REMOTE":
				j.Schedule = "from its own machine"
			default:
				j.Schedule = strings.Join(when, ", ")
			}
			c := model.BackupCopy{Target: "path/" + s.Source.Host + ":" + s.Source.Path, Name: what}
			if l := s.LastSnapshot; l != nil {
				t := rfc(l.EndTime)
				if t == nil {
					t = rfc(l.StartTime)
				}
				j.LastRun, j.LastSuccess, j.LastStatus, c.Size = t, t, model.BackupOK, l.Stats.TotalSize
				switch {
				case l.Incomplete != "":
					j.LastSuccess, j.LastStatus, j.LastError = nil, model.BackupFailed, "stopped before the end: "+tell(l.Incomplete)
				case l.Stats.ErrorCount == 1:
					j.LastStatus, j.LastError = model.BackupWarning, "1 file could not be read"
				case l.Stats.ErrorCount > 1:
					j.LastStatus, j.LastError = model.BackupWarning, fmt.Sprintf("%d files could not be read", l.Stats.ErrorCount)
				}
			}
			add(info, j, c, s.LastSnapshot != nil || (len(when) > 0 && !s.Schedule.Manual))
		}
		return nil
	})
}
