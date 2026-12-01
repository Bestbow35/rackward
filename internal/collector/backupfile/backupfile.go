// Package backupfile reads a backup status file (M18, decision 0033): the
// JSON a backup script leaves behind, fetched over HTTP(S) or read from a
// local path. Three shapes are understood, told apart by their content:
//
//   - restic: `restic snapshots --json` (the newest snapshot per host and
//     set of paths is the copy);
//   - Borg: `borg list --json` or `borg info --json` (per host when the
//     archives name one, else per repository);
//   - Rackward's own: {"rackward_backup_status": 1, "jobs": [...]}, for a
//     script that wants to say a run failed (restic and Borg list only what
//     worked).
//
// Restic's REST server isn't read: everything in a repository is encrypted,
// so reading it needs the repository password, which is the backups' key.
package backupfile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Kind is the collector type name.
const Kind = "backup_status"

// FileStatus is the status file as read.
const FileStatus = "status.json"

// maxSize caps a status file (a restic repository with years of snapshots
// lists a few MB).
const maxSize = 32 << 20

const callTimeout = 20 * time.Second

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.BackupStatus {
			if !c.Enabled {
				continue
			}
			x, err := New(c, log)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.Name, err)
			}
			out = append(out, x)
		}
		return out, nil
	})
}

// Collector reads one status file.
type Collector struct {
	name string
	url  *url.URL
	hc   *http.Client
	log  *slog.Logger
}

// New builds a collector from its config entry.
func New(c config.BackupStatus, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	u, err := url.Parse(c.URL)
	if err != nil {
		return nil, err
	}
	x := &Collector{name: c.Name, url: u, log: log}
	if u.Scheme == "http" || u.Scheme == "https" {
		user, pass := c.Username, c.Password
		x.hc, err = httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, Log: log, Timeout: callTimeout,
			Auth: func(r *http.Request) {
				if user != "" {
					r.SetBasicAuth(user, pass)
				}
			}})
		if err != nil {
			return nil, err
		}
	}
	return x, nil
}

// Name implements collector.Collector.
func (c *Collector) Name() string { return c.name }

// Kind implements collector.Collector.
func (c *Collector) Kind() string { return Kind }

// Collect implements collector.Collector.
func (c *Collector) Collect(ctx context.Context) (*collector.Snapshot, error) {
	raw, err := c.Fetch(ctx)
	if err != nil {
		return nil, err
	}
	return c.Parse(raw)
}

// Parse implements collector.Fetcher.
func (c *Collector) Parse(raw collector.Raw) (*collector.Snapshot, error) { return Parse(c.name, raw) }

// Fetch reads the file.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	var b []byte
	var err error
	switch c.url.Scheme {
	case "file":
		b, err = readFile(c.url.Path)
	default:
		cctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		b, err = httpx.Get(cctx, c.hc, c.url.String())
	}
	if err != nil {
		return nil, err
	}
	if len(b) > maxSize {
		return nil, fmt.Errorf("status file is over %d MB", maxSize>>20)
	}
	return collector.Raw{FileStatus: b}, nil
}

func readFile(p string) ([]byte, error) {
	f, err := os.Open(filepath.Clean(p)) //nolint:gosec // the path is the admin's own config entry
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return nil, err
	}
	return b, nil
}

// --- wire types ---

// ResticSnapshot is one entry of `restic snapshots --json`.
type ResticSnapshot struct {
	Time     string   `json:"time"`
	Hostname string   `json:"hostname" scrub:"host"`
	Paths    []string `json:"paths,omitempty" scrub:"path"`
	ShortID  string   `json:"short_id,omitempty"`
	Summary  *struct {
		BackupEnd  string `json:"backup_end,omitempty"`
		TotalBytes int64  `json:"total_bytes_processed,omitempty"`
	} `json:"summary,omitempty"`
}

// Borg is `borg list --json` / `borg info --json`.
type Borg struct {
	Archives []struct {
		Name     string `json:"name" scrub:"label"`
		Start    string `json:"start,omitempty"`
		End      string `json:"end,omitempty"`
		Time     string `json:"time,omitempty"`
		Hostname string `json:"hostname,omitempty" scrub:"host"`
		Stats    *struct {
			OriginalSize int64 `json:"original_size,omitempty"`
		} `json:"stats,omitempty"`
	} `json:"archives"`
	Repository struct {
		Location     string `json:"location,omitempty" scrub:"label"`
		LastModified string `json:"last_modified,omitempty"`
	} `json:"repository"`
}

// Status is Rackward's own format.
type Status struct {
	Version int         `json:"rackward_backup_status,omitempty"`
	Jobs    []StatusJob `json:"jobs"`
}

// StatusJob is one job in a Rackward status file. Times are RFC 3339.
type StatusJob struct {
	Name        string   `json:"name" scrub:"label"`
	Host        string   `json:"host,omitempty" scrub:"host"`
	Paths       []string `json:"paths,omitempty" scrub:"path"`
	Tool        string   `json:"tool,omitempty"` // restic | borg | rsync | …
	Dest        string   `json:"dest,omitempty" scrub:"label"`
	Schedule    string   `json:"schedule,omitempty"`
	LastRun     string   `json:"last_run,omitempty"`
	Status      string   `json:"status,omitempty"` // ok | warning | failed
	Error       string   `json:"error,omitempty" scrub:"label"`
	LastSuccess string   `json:"last_success,omitempty"`
	NextRun     string   `json:"next_run,omitempty"`
	Size        int64    `json:"size,omitempty"`
}

// WireType returns a pointer to the wire type for the raw file, or nil. The
// file's shape decides; the scrubber passes the content.
func WireType(b []byte) any {
	switch shape(b) {
	case "restic":
		return &[]ResticSnapshot{}
	case "borg":
		return &Borg{}
	case "status":
		return &Status{}
	}
	return nil
}

func shape(b []byte) string {
	t := strings.TrimSpace(string(b))
	switch {
	case strings.HasPrefix(t, "["):
		return "restic"
	case strings.Contains(t, `"rackward_backup_status"`):
		return "status"
	case strings.Contains(t, `"repository"`) && strings.Contains(t, `"archives"`):
		return "borg"
	}
	return ""
}

// --- parse ---

// parseTime reads RFC 3339 (restic, Rackward) or Borg's zoneless
// "2026-11-22T01:00:03.000000", taken as the Rackward host's local time.
func parseTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		t = t.UTC()
		return &t
	}
	for _, f := range []string{"2006-01-02T15:04:05.999999", "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}

func status(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ok", "success", "succeeded", "done":
		return model.BackupOK
	case "warning", "warnings", "partial":
		return model.BackupWarning
	case "running":
		return model.BackupRunning
	case "":
		return ""
	}
	return model.BackupFailed
}

func hostTarget(host string) string { return "host/" + strings.ToLower(host) }

// Parse turns a status file into a snapshot with one BackupInfo.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	b, ok := raw[FileStatus]
	if !ok {
		return nil, fmt.Errorf("backup status: %s missing", FileStatus)
	}
	info := model.BackupInfo{Source: name, Name: name, Jobs: []model.BackupJob{}, Copies: []model.BackupCopy{}}
	var err error
	switch shape(b) {
	case "restic":
		info.Kind = "restic"
		err = parseRestic(&info, b)
	case "borg":
		info.Kind = "borg"
		err = parseBorg(&info, b)
	case "status":
		info.Kind = "status"
		err = parseStatus(&info, b)
	default:
		err = errors.New("not a restic, Borg or Rackward status file (see setup guide §14d)")
	}
	if err != nil {
		return nil, fmt.Errorf("backup status: %w", err)
	}
	snap.Backups = append(snap.Backups, info)
	return snap, nil
}

func parseRestic(info *model.BackupInfo, b []byte) error {
	var snaps []ResticSnapshot
	if err := json.Unmarshal(b, &snaps); err != nil {
		return err
	}
	type group struct {
		c     model.BackupCopy
		count int
	}
	groups := map[string]*group{}
	var order []string
	for _, s := range snaps {
		t := parseTime(s.Time)
		if s.Summary != nil {
			if e := parseTime(s.Summary.BackupEnd); e != nil {
				t = e
			}
		}
		if t == nil || s.Hostname == "" {
			continue
		}
		paths := slices.Clone(s.Paths)
		slices.Sort(paths)
		k := strings.ToLower(s.Hostname) + "|" + strings.Join(paths, ",")
		g := groups[k]
		if g == nil {
			g = &group{c: model.BackupCopy{Target: hostTarget(s.Hostname), Name: s.Hostname, Dest: info.Source}}
			if len(paths) > 0 {
				g.c.Name += ": " + strings.Join(paths, ", ")
			}
			groups[k] = g
			order = append(order, k)
		}
		g.count++
		if g.c.LastSuccess == nil || t.After(*g.c.LastSuccess) {
			g.c.LastSuccess, g.c.LastRun, g.c.LastStatus = t, t, model.BackupOK
			g.c.Size = 0
			if s.Summary != nil {
				g.c.Size = s.Summary.TotalBytes
			}
		}
	}
	slices.Sort(order)
	for _, k := range order {
		g := groups[k]
		g.c.Count = g.count
		info.Copies = append(info.Copies, g.c)
	}
	return nil
}

func parseBorg(info *model.BackupInfo, b []byte) error {
	var bg Borg
	if err := json.Unmarshal(b, &bg); err != nil {
		return err
	}
	repo := bg.Repository.Location
	groups := map[string]*model.BackupCopy{}
	var order []string
	for _, a := range bg.Archives {
		t := parseTime(a.End)
		if t == nil {
			t = parseTime(firstNonEmpty(a.Time, a.Start))
		}
		if t == nil {
			continue
		}
		tg, nm := "path/"+repo, firstNonEmpty(repo, info.Source)
		if a.Hostname != "" {
			tg, nm = hostTarget(a.Hostname), a.Hostname
		}
		c := groups[tg]
		if c == nil {
			c = &model.BackupCopy{Target: tg, Name: nm, Dest: firstNonEmpty(repo, info.Source)}
			groups[tg] = c
			order = append(order, tg)
		}
		c.Count++
		if c.LastSuccess == nil || t.After(*c.LastSuccess) {
			c.LastSuccess, c.LastRun, c.LastStatus = t, t, model.BackupOK
			c.Size = 0
			if a.Stats != nil {
				c.Size = a.Stats.OriginalSize
			}
		}
	}
	if len(order) == 0 && repo != "" {
		// `borg list --json` of an empty repository, or `borg info` without
		// archives: the repository's last change is all there is.
		if t := parseTime(bg.Repository.LastModified); t != nil {
			order = append(order, "path/"+repo)
			groups["path/"+repo] = &model.BackupCopy{Target: "path/" + repo, Name: repo, Dest: repo, LastRun: t}
		}
	}
	slices.Sort(order)
	for _, k := range order {
		info.Copies = append(info.Copies, *groups[k])
	}
	return nil
}

func parseStatus(info *model.BackupInfo, b []byte) error {
	var st Status
	if err := json.Unmarshal(b, &st); err != nil {
		return err
	}
	if st.Version != 1 {
		return fmt.Errorf("rackward_backup_status %d: only version 1 is understood", st.Version)
	}
	for i, j := range st.Jobs {
		id := firstNonEmpty(j.Name, fmt.Sprintf("job %d", i+1))
		bj := model.BackupJob{ID: id, Name: id, Type: model.JobBackup, Schedule: j.Schedule, Enabled: true,
			Dest: j.Dest, LastRun: parseTime(j.LastRun), LastStatus: status(j.Status), LastSuccess: parseTime(j.LastSuccess),
			NextRun: parseTime(j.NextRun)}
		if bj.LastStatus == model.BackupFailed || bj.LastStatus == model.BackupWarning {
			bj.LastError = firstNonEmpty(strings.TrimSpace(j.Error), "last run "+strings.ToLower(j.Status))
		}
		if bj.LastSuccess == nil && bj.LastStatus == model.BackupOK {
			bj.LastSuccess = bj.LastRun
		}
		if j.Tool != "" {
			bj.Name += " (" + j.Tool + ")"
		}
		info.Jobs = append(info.Jobs, bj)
		if j.Host == "" {
			continue
		}
		c := model.BackupCopy{Target: hostTarget(j.Host), Name: j.Host, Job: id, Dest: j.Dest, LastRun: bj.LastRun,
			LastStatus: bj.LastStatus, LastError: bj.LastError, LastSuccess: bj.LastSuccess, Size: j.Size}
		if len(j.Paths) > 0 {
			c.Name += ": " + strings.Join(j.Paths, ", ")
		}
		info.Copies = append(info.Copies, c)
	}
	return nil
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
