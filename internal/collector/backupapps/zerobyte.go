package backupapps

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// FileZerobyte is Zerobyte's raw file.
const FileZerobyte = "zerobyte.json"

// zerobyteSnapshots bounds the time all lists of snapshots together may take:
// Zerobyte may have to ask a slow remote repository for them.
const zerobyteSnapshots = 15 * time.Second

// ZerobyteJob is a backup of GET /api/v1/backups. The answer also holds the
// settings of its volume and repository; they aren't kept. LastGood is
// Rackward's own: the newest snapshot of a job whose last run isn't a good one.
type ZerobyteJob struct {
	ID         string `json:"shortId"`
	Name       string `json:"name" scrub:"label"`
	Enabled    bool   `json:"enabled"`
	Cron       string `json:"cronExpression"`
	LastAt     int64  `json:"lastBackupAt"` // ms
	LastStatus string `json:"lastBackupStatus"`
	LastError  string `json:"lastBackupError"`
	NextAt     int64  `json:"nextBackupAt"` // ms
	LastGood   int64  `json:"lastGood,omitempty"`
	Repository struct {
		ID   string `json:"shortId"`
		Name string `json:"name" scrub:"label"`
	} `json:"repository"`
	Mirrors []ZerobyteMirror `json:"mirrors"`
}

// ZerobyteMirror is a second repository each copy is sent on to. All but its
// ID and name come from GET /api/v1/backups/<id>/mirrors.
type ZerobyteMirror struct {
	ID      string `json:"repositoryId"`
	Name    string `json:"name" scrub:"label"`
	Known   bool   `json:"known,omitempty"` // that call told how it goes
	Enabled bool   `json:"enabled,omitempty"`
	Status  string `json:"status,omitempty"` // succeeded | failed | cancelled | stale, "" = not sent yet
	Error   string `json:"error,omitempty"`
	At      int64  `json:"at,omitempty"` // ms
}

// NewZerobyte builds a collector for Zerobyte. Its keys may do what their
// user may; httpx lets only GET leave.
func NewZerobyte(c config.Zerobyte, log *slog.Logger) (*Collector, error) {
	x, err := newCollector(KindZerobyte, config.BackupApp{Common: c.Common}, log,
		httpx.Options{Auth: func(r *http.Request) { r.Header.Set("X-Api-Key", c.APIKey) }})
	if err != nil {
		return nil, err
	}
	x.parse = ParseZerobyte
	x.fetch = func(ctx context.Context, x *Collector) (collector.Raw, error) {
		b, err := x.do(ctx, "GET", "/api/v1/backups", "", "", nil)
		if err != nil {
			return nil, err
		}
		var jobs []ZerobyteJob
		if err := json.Unmarshal(b, &jobs); err != nil {
			return nil, fmt.Errorf("%s: not the answer expected; is this Zerobyte's address? (%w)", FileZerobyte, err)
		}
		slow, cancel := context.WithTimeout(ctx, zerobyteSnapshots)
		defer cancel()
		for i := range jobs {
			j := &jobs[i]
			j.LastError = tell(j.LastError)
			if len(j.Mirrors) > 0 {
				if err := x.zerobyteMirrors(ctx, j); err != nil {
					return nil, err
				}
			}
			if j.LastStatus == "error" || j.LastStatus == "in_progress" {
				j.LastGood = x.zerobyteLastGood(slow, j)
			}
		}
		b, err = json.Marshal(jobs)
		return collector.Raw{FileZerobyte: b}, err
	}
	return x, nil
}

func (c *Collector) zerobyteMirrors(ctx context.Context, j *ZerobyteJob) error {
	b, err := c.do(ctx, "GET", "/api/v1/backups/"+url.PathEscape(j.ID)+"/mirrors", "", "", nil)
	if err != nil {
		return err
	}
	var in []struct {
		ID      string          `json:"repositoryId"`
		Enabled bool            `json:"enabled"`
		Last    json.RawMessage `json:"lastSyncTask"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return fmt.Errorf("mirrors: %w", err)
	}
	for _, x := range in {
		for i := range j.Mirrors {
			m := &j.Mirrors[i]
			if m.ID != x.ID || x.Last == nil { // nil: a version that tells it otherwise
				continue
			}
			var last struct {
				Status string `json:"status"`
				Error  string `json:"error"`
				At     int64  `json:"finishedAt"`
			}
			if err := json.Unmarshal(x.Last, &last); err != nil {
				return fmt.Errorf("mirrors: %w", err)
			}
			m.Known, m.Enabled, m.Status, m.Error, m.At = true, x.Enabled, last.Status, tell(last.Error), last.At
		}
	}
	return nil
}

// zerobyteLastGood is when a job's newest snapshot was made; 0 when that
// can't be told (a repository that is away is why a backup fails).
func (c *Collector) zerobyteLastGood(ctx context.Context, j *ZerobyteJob) int64 {
	b, err := c.do(ctx, "GET", "/api/v1/repositories/"+url.PathEscape(j.Repository.ID)+"/snapshots?backupId="+url.QueryEscape(j.ID), "", "", nil)
	if err != nil {
		return 0
	}
	var in []struct {
		Time int64 `json:"time"`
	}
	if json.Unmarshal(b, &in) != nil {
		return 0
	}
	var newest int64
	for _, s := range in {
		newest = max(newest, s.Time)
	}
	return newest
}

func ms(n int64) *time.Time {
	if n <= 0 {
		return nil
	}
	return utc(time.UnixMilli(n))
}

// ParseZerobyte turns the backups into a report; each mirror is a job of its
// own, since it can fail while the backup itself is fine.
func ParseZerobyte(name string, raw collector.Raw) (*collector.Snapshot, error) {
	return report(name, KindZerobyte, raw, FileZerobyte, func(info *model.BackupInfo, b []byte) error {
		var in []ZerobyteJob
		if err := json.Unmarshal(b, &in); err != nil {
			return err
		}
		for _, z := range in {
			j := model.BackupJob{ID: z.ID, Name: z.Name, Type: model.JobBackup, Schedule: z.Cron, Enabled: z.Enabled, Dest: z.Repository.Name,
				LastRun: ms(z.LastAt)}
			if z.Enabled {
				j.NextRun = ms(z.NextAt)
			}
			switch z.LastStatus {
			case "success":
				j.LastStatus, j.LastSuccess = model.BackupOK, j.LastRun
			case "warning":
				j.LastStatus, j.LastSuccess, j.LastError = model.BackupWarning, j.LastRun, z.LastError
			case "error":
				j.LastStatus, j.LastSuccess, j.LastError = model.BackupFailed, ms(z.LastGood), z.LastError
			case "in_progress":
				if j.LastSuccess = ms(z.LastGood); j.LastSuccess == nil {
					j.LastSuccess = j.LastRun
				}
				j.LastStatus = model.BackupRunning
			}
			// A day more than until the next run: a monthly backup isn't too old after a week.
			maxAge := 0
			if j.LastRun != nil && j.NextRun != nil && j.NextRun.After(*j.LastRun) {
				maxAge = int((j.NextRun.Sub(*j.LastRun) + 24*time.Hour) / time.Minute)
			}
			expected := z.Enabled && z.Cron != ""
			add(info, j, model.BackupCopy{Target: "path/" + z.ID, Name: z.Name, MaxAgeMin: maxAge}, expected)
			for _, m := range z.Mirrors {
				if !m.Known {
					continue
				}
				what := z.Name + " → " + m.Name
				mj := model.BackupJob{ID: z.ID + "/" + m.ID, Name: what, Type: model.JobBackup, Schedule: "after each backup", Enabled: z.Enabled && m.Enabled, Dest: m.Name}
				switch m.Status {
				case "succeeded":
					mj.LastRun, mj.LastStatus, mj.LastSuccess = ms(m.At), model.BackupOK, ms(m.At)
				case "failed":
					mj.LastRun, mj.LastStatus, mj.LastError = ms(m.At), model.BackupFailed, m.Error
				case "stale":
					mj.LastRun, mj.LastStatus, mj.LastError = ms(m.At), model.BackupFailed, "it was cut off before the end"
				}
				add(info, mj, model.BackupCopy{Target: "path/" + mj.ID, Name: what, MaxAgeMin: maxAge}, expected && m.Enabled)
			}
		}
		return nil
	})
}
