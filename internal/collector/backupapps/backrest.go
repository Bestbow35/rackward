package backupapps

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// FileBackrest is Backrest's raw file.
const FileBackrest = "summary.json"

const backrestCall = "/v1.Backrest/GetSummaryDashboard"

// BackrestSummary is the answer of GetSummaryDashboard, as Connect writes it
// in JSON: 64-bit numbers are strings, and a zero is left out.
type BackrestSummary struct {
	PlanSummaries []struct {
		ID             string `json:"id" scrub:"label"`
		TotalSnapshots string `json:"totalSnapshots,omitempty"`
		ProtectedBytes string `json:"protectedBytes,omitempty"`
		NextBackup     string `json:"nextBackupTimeMs,omitempty"`
		RecentBackups  struct {
			TimestampMs []string `json:"timestampMs,omitempty"`
			DurationMs  []string `json:"durationMs,omitempty"`
			Status      []string `json:"status,omitempty"`
		} `json:"recentBackups"`
	} `json:"planSummaries"`
}

// NewBackrest builds a collector for Backrest. Its API reads with POST: only
// this one call, with an empty body, may leave.
func NewBackrest(c config.BackupApp, log *slog.Logger) (*Collector, error) {
	x, err := newCollector(KindBackrest, c, log, httpx.Options{Auth: basicAuth(c), AllowBody: []string{"POST " + backrestCall + " {}"}})
	if err != nil {
		return nil, err
	}
	x.parse = ParseBackrest
	x.fetch = func(ctx context.Context, c *Collector) (collector.Raw, error) {
		b, err := c.do(ctx, "POST", backrestCall, "application/json", "{}", nil)
		if err != nil {
			return nil, err
		}
		b, err = keep[BackrestSummary](FileBackrest, b, nil)
		return collector.Raw{FileBackrest: b}, err
	}
	return x, nil
}

func millis(s string) *time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || n > 4102444800000 { // 2100: "never" is a very large number
		return nil
	}
	return utc(time.UnixMilli(n))
}

// ParseBackrest turns the plans into a report. The summary has each plan's
// last runs (up to 60), in no promised order, and no reason for a failed one.
func ParseBackrest(name string, raw collector.Raw) (*collector.Snapshot, error) {
	return report(name, KindBackrest, raw, FileBackrest, func(info *model.BackupInfo, b []byte) error {
		var in BackrestSummary
		if err := json.Unmarshal(b, &in); err != nil {
			return err
		}
		for _, p := range in.PlanSummaries {
			j := model.BackupJob{ID: p.ID, Name: p.ID, Type: model.JobBackup, Enabled: true, NextRun: millis(p.NextBackup)}
			r := p.RecentBackups
			for i, ms := range r.TimestampMs {
				t := millis(ms)
				if t == nil || i >= len(r.Status) {
					continue
				}
				if i < len(r.DurationMs) {
					if d, err := strconv.ParseInt(r.DurationMs[i], 10, 64); err == nil && d > 0 && d < 30*24*3600*1000 {
						t = utc(t.Add(time.Duration(d) * time.Millisecond))
					}
				}
				st, why := "", ""
				switch r.Status[i] {
				case "STATUS_SUCCESS":
					st = model.BackupOK
				case "STATUS_WARNING":
					st, why = model.BackupWarning, "it had warnings: open the plan in Backrest to see which"
				case "STATUS_ERROR":
					st, why = model.BackupFailed, "open the plan in Backrest to see why"
				case "STATUS_SYSTEM_CANCELLED":
					st, why = model.BackupFailed, "it was cut off before the end"
				case "STATUS_INPROGRESS":
					st = model.BackupRunning
				default: // waiting, or stopped by somebody
					continue
				}
				if st != model.BackupFailed && st != model.BackupRunning && (j.LastSuccess == nil || t.After(*j.LastSuccess)) {
					j.LastSuccess = t
				}
				if j.LastRun == nil || t.After(*j.LastRun) {
					j.LastRun, j.LastStatus, j.LastError = t, st, why
				}
			}
			c := model.BackupCopy{Target: "path/" + p.ID, Name: p.ID}
			c.Size, _ = strconv.ParseInt(p.ProtectedBytes, 10, 64)
			c.Count, _ = strconv.Atoi(p.TotalSnapshots)
			add(info, j, c, j.NextRun != nil || j.LastRun != nil)
		}
		return nil
	})
}
