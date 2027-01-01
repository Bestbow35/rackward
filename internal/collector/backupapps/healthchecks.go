package backupapps

import (
	"context"
	"encoding/json"
	"errors"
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

// FileHealthchecks is Healthchecks' raw file.
const FileHealthchecks = "checks.json"

// maxFlips bounds how many checks that are down are asked when that began.
const maxFlips = 20

// HealthchecksList is the answer of /api/v3/checks/ with a read-only key. With
// a key that may write it also holds each check's ping address, which is a
// secret: such a key is refused.
type HealthchecksList struct {
	Checks []HealthchecksCheck `json:"checks"`
}

// HealthchecksCheck is one check. WentDown is Rackward's own: when it last
// went down, from the check's flips.
type HealthchecksCheck struct {
	Key      string `json:"unique_key"`
	Name     string `json:"name" scrub:"label"`
	Status   string `json:"status"` // new | up | grace | down | paused
	Started  bool   `json:"started"`
	LastPing string `json:"last_ping"`
	NextPing string `json:"next_ping"`
	Grace    int64  `json:"grace"`
	Timeout  int64  `json:"timeout,omitempty"`
	Schedule string `json:"schedule,omitempty"`
	WentDown string `json:"went_down,omitempty"`
}

var errWritingKey = errors.New("this key can change checks: make a read-only one under Project Settings → API Access")

// NewHealthchecks builds a collector for a Healthchecks project.
func NewHealthchecks(c config.Healthchecks, log *slog.Logger) (*Collector, error) {
	x, err := newCollector(KindHealthchecks, config.BackupApp{Common: c.Common}, log,
		httpx.Options{Auth: func(r *http.Request) { r.Header.Set("X-Api-Key", c.APIKey) }})
	if err != nil {
		return nil, err
	}
	x.parse = ParseHealthchecks
	x.fetch = func(ctx context.Context, x *Collector) (collector.Raw, error) {
		path := "/api/v3/checks/"
		if c.Tag != "" {
			path += "?tag=" + url.QueryEscape(c.Tag)
		}
		b, err := x.do(ctx, "GET", path, "", "", nil)
		if err != nil {
			return nil, err
		}
		var in HealthchecksList
		if err := json.Unmarshal(b, &in); err != nil {
			return nil, fmt.Errorf("not the answer expected; is this Healthchecks' address? (%w)", err)
		}
		if len(in.Checks) == 0 && c.Tag != "" {
			return nil, fmt.Errorf("no check in this project has the tag %q", c.Tag)
		}
		asked := 0
		for i := range in.Checks {
			k := &in.Checks[i]
			if k.Key == "" {
				return nil, errWritingKey
			}
			if k.Status != "down" || asked == maxFlips {
				continue
			}
			asked++
			if k.WentDown, err = x.wentDown(ctx, k.Key); err != nil {
				return nil, err
			}
		}
		b, err = json.Marshal(in)
		return collector.Raw{FileHealthchecks: b}, err
	}
	return x, nil
}

// wentDown reads when a check last went down, in the past year.
func (c *Collector) wentDown(ctx context.Context, key string) (string, error) {
	b, err := c.do(ctx, "GET", "/api/v3/checks/"+url.PathEscape(key)+"/flips/?seconds=31536000", "", "", nil)
	if err != nil {
		return "", err
	}
	var in struct {
		Flips []struct {
			Timestamp string `json:"timestamp"`
			Up        int    `json:"up"`
		} `json:"flips"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return "", fmt.Errorf("flips: %w", err)
	}
	var newest string
	var at time.Time
	for _, f := range in.Flips {
		if t := rfc(f.Timestamp); t != nil && f.Up == 0 && t.After(at) {
			newest, at = f.Timestamp, *t
		}
	}
	return newest, nil
}

// ParseHealthchecks turns the checks into a report. Healthchecks judges by
// each check's own schedule: what it calls down is a failed run here, either
// because the job said so or because it didn't call in time.
func ParseHealthchecks(name string, raw collector.Raw) (*collector.Snapshot, error) {
	return report(name, KindHealthchecks, raw, FileHealthchecks, func(info *model.BackupInfo, b []byte) error {
		var in HealthchecksList
		if err := json.Unmarshal(b, &in); err != nil {
			return err
		}
		for _, k := range in.Checks {
			j := model.BackupJob{ID: k.Key, Name: k.Name, Type: model.JobBackup, Enabled: k.Status != "paused", Schedule: k.Schedule}
			if j.Name == "" {
				j.Name = "unnamed check"
			}
			if k.Timeout > 0 {
				j.Schedule = everyWords(time.Duration(k.Timeout) * time.Second)
			}
			c := model.BackupCopy{Target: "path/" + k.Key, Name: j.Name}
			ping, next, down := rfc(k.LastPing), rfc(k.NextPing), rfc(k.WentDown)
			switch k.Status {
			case "up", "grace":
				j.LastRun, j.LastSuccess, j.LastStatus = ping, ping, model.BackupOK
				if !k.Started { // while it runs, this is the end of its grace time
					j.NextRun = next
				}
				c.MaxAgeMin = k.maxAge(ping, j.NextRun)
			case "down":
				j.LastRun, j.LastStatus = ping, model.BackupFailed
				switch {
				case down == nil:
					j.LastError = "down in Healthchecks: open the check there to see why"
				case ping != nil && down.After(ping.Add(5*time.Second)):
					// It was up until the time ran out, so its last call was a good one.
					j.LastRun, j.LastSuccess, j.LastError = down, ping, "it didn't call in time"
				default:
					j.LastError = "the job said it failed"
				}
			}
			add(info, j, c, j.Enabled)
		}
		return nil
	})
}

// maxAge is how old a good run may get, in minutes: as long as Healthchecks
// itself waits. A cron schedule without a next time (the job is running) has
// no known limit; Healthchecks says when it is too late.
func (k *HealthchecksCheck) maxAge(ping, next *time.Time) int {
	d := 366 * 24 * time.Hour
	switch {
	case k.Timeout > 0:
		d = time.Duration(k.Timeout+k.Grace) * time.Second
	case ping != nil && next != nil && next.After(*ping):
		d = next.Sub(*ping) + time.Duration(k.Grace)*time.Second
	}
	return int(d / time.Minute)
}
