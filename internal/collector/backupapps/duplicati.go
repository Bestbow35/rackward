package backupapps

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Duplicati's raw files.
const (
	FileDuplicati      = "backups.json"
	FileDuplicatiNotes = "notifications.json"
)

// DuplicatiJob is one entry of GET /api/v1/backups. The answer also has each
// job's settings and the destination's address with its login: neither is read.
type DuplicatiJob struct {
	Backup struct {
		ID            string `json:"ID"`
		Name          string `json:"Name" scrub:"label"`
		TargetURL     string `json:"TargetURL,omitempty" scrub:"label"` // place() of it
		OperationType any    `json:"OperationType,omitempty"`           // "Backup" | "Sync"; since 2026
		Enabled       *bool  `json:"Enabled,omitempty"`                 // since 2026
		Metadata      struct {
			LastBackupStarted   string `json:"LastBackupStarted,omitempty"`
			LastBackupFinished  string `json:"LastBackupFinished,omitempty"`
			LastSyncFinished    string `json:"LastSyncFinished,omitempty"`
			LastErrorDate       string `json:"LastErrorDate,omitempty"`
			LastErrorMessage    string `json:"LastErrorMessage,omitempty" scrub:"label"`
			SourceFilesSize     string `json:"SourceFilesSize,omitempty"`
			TargetFilesetsCount string `json:"TargetFilesetsCount,omitempty"`
		} `json:"Metadata"`
	} `json:"Backup"`
	Schedule *struct {
		Time   string `json:"Time"`
		Repeat string `json:"Repeat"`
	} `json:"Schedule"`
}

// DuplicatiNote is one entry of GET /api/v1/notifications: what the last run
// of a job warned about.
type DuplicatiNote struct {
	Type      string `json:"Type"` // Information | Warning | Error
	Message   string `json:"Message" scrub:"label"`
	BackupID  any    `json:"BackupID"`
	Timestamp string `json:"Timestamp"`
}

// NewDuplicati builds a collector for a Duplicati server.
func NewDuplicati(c config.BackupApp, log *slog.Logger) (*Collector, error) {
	x, err := newCollector(KindDuplicati, c, log, httpx.Options{AllowWrite: []string{"POST /api/v1/auth/login"}})
	if err != nil {
		return nil, err
	}
	x.fetch, x.parse = fetchDuplicati, ParseDuplicati
	return x, nil
}

func fetchDuplicati(ctx context.Context, c *Collector) (collector.Raw, error) {
	body, _ := json.Marshal(map[string]any{"Password": c.pass, "RememberMe": false})
	b, err := c.do(ctx, "POST", "/api/v1/auth/login", "application/json", string(body), nil)
	if err != nil {
		return nil, err
	}
	var in struct{ AccessToken string }
	if json.Unmarshal(b, &in) != nil || in.AccessToken == "" {
		return nil, errLogin
	}
	auth := map[string]string{"Authorization": "Bearer " + in.AccessToken}
	if b, err = c.do(ctx, "GET", "/api/v1/backups", "", "", auth); err != nil {
		return nil, err
	}
	raw := collector.Raw{}
	raw[FileDuplicati], err = keep(FileDuplicati, b, func(js *[]DuplicatiJob) {
		for i := range *js {
			j := &(*js)[i].Backup
			j.TargetURL, j.Metadata.LastErrorMessage = place(j.TargetURL), tell(j.Metadata.LastErrorMessage)
		}
	})
	if err != nil {
		return nil, err
	}
	// Warnings are a plus: a job without them still says when it last ran.
	if b, err = c.do(ctx, "GET", "/api/v1/notifications", "", "", auth); err == nil {
		if b, err = keep(FileDuplicatiNotes, b, func(ns *[]DuplicatiNote) {
			for i := range *ns {
				(*ns)[i].Message = tell((*ns)[i].Message)
			}
		}); err == nil {
			raw[FileDuplicatiNotes] = b
		}
	}
	return raw, nil
}

// duplicatiTime reads Duplicati's own form, "20261209T030512Z".
func duplicatiTime(s string) *time.Time {
	t, err := time.Parse("20060102T150405Z", s)
	if err != nil {
		return nil
	}
	return utc(t)
}

// duplicatiEvery reads a repeat rule: "1D", "6h", "1W", "1M".
func duplicatiEvery(s string) string {
	if len(s) < 2 {
		return ""
	}
	n, err := strconv.Atoi(s[:len(s)-1])
	if err != nil || n < 1 {
		return s
	}
	switch s[len(s)-1] {
	case 'm':
		return everyWords(time.Duration(n) * time.Minute)
	case 'h':
		return everyWords(time.Duration(n) * time.Hour)
	case 'D':
		return everyWords(time.Duration(n) * 24 * time.Hour)
	case 'W':
		return everyWords(time.Duration(n) * 7 * 24 * time.Hour)
	case 'M', 'Y':
		unit := map[byte]string{'M': "month", 'Y': "year"}[s[len(s)-1]]
		if n == 1 {
			return "every " + unit
		}
		return "every " + strconv.Itoa(n) + " " + unit + "s"
	}
	return s
}

// ParseDuplicati turns the job list into a report. A job failed when its
// last error is newer than its last finished run.
func ParseDuplicati(name string, raw collector.Raw) (*collector.Snapshot, error) {
	return report(name, KindDuplicati, raw, FileDuplicati, func(info *model.BackupInfo, b []byte) error {
		var jobs []DuplicatiJob
		if err := json.Unmarshal(b, &jobs); err != nil {
			return err
		}
		var notes []DuplicatiNote
		if n, ok := raw[FileDuplicatiNotes]; ok {
			_ = json.Unmarshal(n, &notes)
		}
		for _, x := range jobs {
			d, m := x.Backup, x.Backup.Metadata
			j := model.BackupJob{ID: d.ID, Name: cmp.Or(d.Name, "job "+d.ID), Type: model.JobBackup, Enabled: d.Enabled == nil || *d.Enabled, Dest: d.TargetURL}
			done := duplicatiTime(m.LastBackupFinished)
			if d.OperationType == "Sync" || d.OperationType == 1.0 {
				j.Type, done = model.JobSync, duplicatiTime(m.LastSyncFinished)
			}
			scheduled := x.Schedule != nil && x.Schedule.Repeat != ""
			if scheduled {
				j.Schedule, j.NextRun = duplicatiEvery(x.Schedule.Repeat), rfc(x.Schedule.Time)
			}
			if done != nil {
				j.LastRun, j.LastSuccess, j.LastStatus = done, done, model.BackupOK
			}
			if bad := duplicatiTime(m.LastErrorDate); bad != nil && (done == nil || bad.After(*done)) {
				j.LastRun, j.LastStatus, j.LastError = bad, model.BackupFailed, cmp.Or(tell(m.LastErrorMessage), "Duplicati gave no reason")
			} else if done != nil {
				for _, n := range notes {
					if id, _ := n.BackupID.(string); id == d.ID && (n.Type == "Warning" || n.Type == "Error") {
						j.LastStatus, j.LastError = model.BackupWarning, tell(n.Message)
					}
				}
			}
			c := model.BackupCopy{Target: "path/" + j.Name, Name: j.Name}
			c.Size, _ = strconv.ParseInt(strings.TrimSpace(m.SourceFilesSize), 10, 64)
			c.Count, _ = strconv.Atoi(strings.TrimSpace(m.TargetFilesetsCount))
			// Without a schedule somebody starts it by hand, or another job does: expected once it has run.
			add(info, j, c, j.Enabled && j.Type == model.JobBackup && (scheduled || done != nil))
		}
		return nil
	})
}
