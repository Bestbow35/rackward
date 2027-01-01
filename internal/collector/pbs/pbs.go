// Package pbs reads a Proxmox Backup Server (M18, decision 0033) with an API
// token that has the Audit role (read-only): its datastores and their usage,
// the newest backup of every guest and host in them, verify / prune / sync /
// garbage-collection jobs, and failed backup tasks. GET only.
//
// PBS doesn't know which guests should be backed up: that comes from the
// Proxmox VE source. A PBS copy of "ct/101" counts for Proxmox's guest 101
// when the names agree (internal/backup).
package pbs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
)

// Kind is the collector type name.
const Kind = "pbs"

func init() {
	collector.RegisterParser(Kind, Parse)
	collector.Register(Kind, func(cfg *config.Config, log *slog.Logger) ([]collector.Collector, error) {
		var out []collector.Collector
		for _, c := range cfg.Collectors.PBS {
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

// Raw files.
const (
	FileVersion    = "version.json"
	FileDatastores = "admin/datastore.json"
	FileUsage      = "status/datastore-usage.json"
	FileVerify     = "admin/verify.json"
	FilePrune      = "admin/prune.json"
	FileSync       = "admin/sync.json"
	FileGC         = "admin/gc.json"
	FileTasks      = "tasks-backup.json"
	FileMissing    = "_missing.txt"
)

// NamespacesFile is a store's namespace list.
func NamespacesFile(store string) string { return path.Join("stores", store, "namespaces.json") }

// GroupsFile is a store's (namespace's) backup groups.
func GroupsFile(store, ns string) string {
	return path.Join("stores", store, "groups"+nsSuffix(ns)+".json")
}

// SnapshotsFile is a store's (namespace's) newest snapshot per group.
func SnapshotsFile(store, ns string) string {
	return path.Join("stores", store, "snapshots"+nsSuffix(ns)+".json")
}

func nsSuffix(ns string) string {
	if ns == "" {
		return ""
	}
	return "@" + strings.ReplaceAll(ns, "/", "~")
}

const callTimeout = 20 * time.Second

// Collector reads one Proxmox Backup Server.
type Collector struct {
	name string
	base string
	hc   *http.Client
	log  *slog.Logger
}

// New builds a collector from its config entry.
func New(c config.PBS, log *slog.Logger) (*Collector, error) {
	if log == nil {
		log = slog.Default()
	}
	auth := "PBSAPIToken=" + c.TokenID + ":" + c.TokenSecret
	hc, err := httpx.New(httpx.Options{Collector: c.Name, Insecure: c.Insecure, CAFile: c.CAFile, CertSHA256: c.CertSHA256, Log: log, Timeout: callTimeout,
		Auth: func(r *http.Request) { r.Header.Set("Authorization", auth) }})
	if err != nil {
		return nil, err
	}
	return &Collector{name: c.Name, base: strings.TrimRight(c.URL, "/") + "/api2/json", hc: hc, log: log}, nil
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

func (c *Collector) get(ctx context.Context, p string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return httpx.Get(ctx, c.hc, c.base+p)
}

// allSyncJobs asks for the push jobs too: without the parameter PBS lists only
// the pull jobs.
const allSyncJobs = "/admin/sync?sync-direction=all"

// Fetch reads the datastores and, per store and namespace, its groups and
// newest snapshots; then the jobs and recent backup tasks. The store list and
// every store's groups must answer; the rest only lose their part.
func (c *Collector) Fetch(ctx context.Context) (collector.Raw, error) {
	raw := collector.Raw{}
	var missing []string
	for _, e := range []struct{ file, path string }{{FileVersion, "/version"}, {FileDatastores, "/admin/datastore"}} {
		b, err := c.get(ctx, e.path)
		if err != nil {
			return nil, err
		}
		raw[e.file] = b
	}
	var ds Datastores
	if err := json.Unmarshal(raw[FileDatastores], &ds); err != nil {
		return nil, fmt.Errorf("pbs %s: %w", FileDatastores, err)
	}
	type call struct {
		file, path string
		required   bool
		conv       func([]byte) ([]byte, error)
	}
	calls := []call{
		{FileUsage, "/status/datastore-usage", false, nil},
		{FileVerify, "/admin/verify", false, nil},
		{FilePrune, "/admin/prune", false, nil},
		{FileSync, allSyncJobs, false, nil},
		{FileGC, "/admin/gc", false, nil},
		{FileTasks, "/nodes/localhost/tasks?typefilter=backup&limit=500", false, nil},
	}
	for _, d := range ds.Data {
		st := "/admin/datastore/" + url.PathEscape(d.Store)
		nss := []string{""}
		if b, err := c.get(ctx, st+"/namespace"); err == nil {
			raw[NamespacesFile(d.Store)] = b
			var n Namespaces
			if json.Unmarshal(b, &n) == nil {
				for _, x := range n.Data {
					if x.NS != "" {
						nss = append(nss, x.NS)
					}
				}
			}
		}
		for _, ns := range nss {
			q := ""
			if ns != "" {
				q = "?ns=" + url.QueryEscape(ns)
			}
			calls = append(calls, call{GroupsFile(d.Store, ns), st + "/groups" + q, true, nil},
				call{SnapshotsFile(d.Store, ns), st + "/snapshots" + q, false, newestSnapshots})
		}
	}
	var mu sync.Mutex
	var wg safe.Group
	var firstErr error
	sem := make(chan struct{}, 4)
	for _, x := range calls {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			b, err := c.get(ctx, x.path)
			if se := (*httpx.StatusError)(nil); x.path == allSyncJobs && errors.As(err, &se) && se.Code == http.StatusBadRequest {
				b, err = c.get(ctx, "/admin/sync") // before 3.3: no such parameter, and only pull jobs
			}
			if err == nil && x.conv != nil {
				b, err = x.conv(b)
			}
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				raw[x.file] = b
			case x.required:
				if firstErr == nil {
					firstErr = err
				}
			default:
				missing = append(missing, x.file+": "+err.Error())
			}
		})
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		raw[FileMissing] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

func decode(raw collector.Raw, file string, v any) (bool, error) {
	b, ok := raw[file]
	if !ok {
		return false, nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return false, fmt.Errorf("pbs %s: %w", file, err)
	}
	return true, nil
}

func unix(n int64) *time.Time {
	if n <= 0 {
		return nil
	}
	t := time.Unix(n, 0).UTC()
	return &t
}

// jobStatus reads last-run-state: "ok", an error, or "" (never ran).
func jobStatus(s string) (status, errText string) {
	switch {
	case s == "":
		return "", ""
	case strings.EqualFold(s, "ok"):
		return model.BackupOK, ""
	case strings.HasPrefix(strings.ToUpper(s), "WARNINGS"):
		return model.BackupWarning, s
	}
	return model.BackupFailed, firstLine(s)
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 160 {
		s = strings.TrimSpace(s[:157]) + "…"
	}
	return s
}

// taskKey reads a backup task's worker ID, "store:ct/101" or
// "store:ns:ct/101", as "store|ns|ct/101" ("" when it isn't one).
func taskKey(id string) string {
	parts := strings.Split(id, ":")
	if len(parts) < 2 || !strings.Contains(parts[len(parts)-1], "/") {
		return ""
	}
	return groupKey(parts[0], strings.Join(parts[1:len(parts)-1], ":"), parts[len(parts)-1])
}

func groupKey(store, ns, target string) string { return store + "|" + ns + "|" + target }

// Parse turns PBS answers into a snapshot with one BackupInfo.
func Parse(name string, raw collector.Raw) (*collector.Snapshot, error) {
	snap := collector.NewSnapshot(name, Kind)
	var ver Version // read first as a login check; not used further
	if _, err := decode(raw, FileVersion, &ver); err != nil {
		return nil, err
	}
	var ds Datastores
	if ok, err := decode(raw, FileDatastores, &ds); err != nil {
		return nil, err
	} else if !ok {
		return nil, fmt.Errorf("pbs: %s missing", FileDatastores)
	}
	info := model.BackupInfo{Kind: Kind, Source: name, Name: name, Jobs: []model.BackupJob{}, Copies: []model.BackupCopy{}}
	if info.Source == "" {
		info.Source, info.Name = Kind, Kind
	}
	var usage Usage
	if _, err := decode(raw, FileUsage, &usage); err != nil {
		return nil, err
	}
	use := map[string]int{}
	for i, u := range usage.Data {
		use[u.Store] = i
	}

	// The newest failed backup task per store + group, newer than its last good one.
	var tasks Tasks
	if _, err := decode(raw, FileTasks, &tasks); err != nil {
		return nil, err
	}
	type attempt struct {
		end    int64
		status string
	}
	lastTry := map[string]attempt{}
	for _, t := range tasks.Data {
		k := taskKey(t.WorkerID)
		if k == "" || t.EndTime == 0 || t.Status == "" {
			continue
		}
		if p, ok := lastTry[k]; !ok || t.EndTime > p.end {
			lastTry[k] = attempt{t.EndTime, t.Status}
		}
	}

	for _, d := range ds.Data {
		bs := model.BackupStore{Name: d.Store}
		if i, ok := use[d.Store]; ok {
			bs.Total, bs.Used = usage.Data[i].Total, usage.Data[i].Used
			bs.FullAt = unix(usage.Data[i].Full)
		}
		nss := []string{""}
		var n Namespaces
		if ok, err := decode(raw, NamespacesFile(d.Store), &n); err != nil {
			return nil, err
		} else if ok {
			for _, x := range n.Data {
				if x.NS != "" {
					nss = append(nss, x.NS)
				}
			}
		}
		for _, ns := range nss {
			var groups Groups
			ok, err := decode(raw, GroupsFile(d.Store, ns), &groups)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, fmt.Errorf("pbs: %s missing", GroupsFile(d.Store, ns))
			}
			var snaps Snapshots
			if _, err := decode(raw, SnapshotsFile(d.Store, ns), &snaps); err != nil {
				return nil, err
			}
			newest := map[string]wireSnapshot{}
			for _, s := range snaps.Data {
				newest[s.Type+"/"+s.ID] = s
			}
			dest := name + ":" + d.Store
			if ns != "" {
				dest += " (" + ns + ")"
			}
			for _, g := range groups.Data {
				tg := g.Type + "/" + g.ID
				c := model.BackupCopy{Target: tg, Name: strings.TrimSpace(g.Comment), Dest: dest, Count: g.Count,
					LastSuccess: unix(g.LastBackup), LastRun: unix(g.LastBackup)}
				if c.LastSuccess != nil {
					c.LastStatus = model.BackupOK
				}
				bs.Groups++
				bs.Snapshots += g.Count
				if s, ok := newest[tg]; ok {
					c.Size = s.Size
					switch {
					case s.Verification == nil || s.Verification.State == "":
						bs.Unverified++
					case strings.EqualFold(s.Verification.State, "ok"):
						c.Verified = "ok"
					default:
						c.Verified = "failed"
						bs.VerifyFails++
					}
				}
				if a, ok := lastTry[groupKey(d.Store, ns, tg)]; ok && a.end > g.LastBackup {
					if st, why := jobStatus(a.status); st == model.BackupFailed {
						c.LastRun, c.LastStatus, c.LastError = unix(a.end), st, why
					}
				}
				info.Copies = append(info.Copies, c)
			}
		}
		info.Stores = append(info.Stores, bs)
	}

	for _, x := range []struct {
		file, typ string
	}{{FileVerify, model.JobVerify}, {FilePrune, model.JobPrune}, {FileSync, model.JobSync}, {FileGC, model.JobGC}} {
		var jobs Jobs
		if _, err := decode(raw, x.file, &jobs); err != nil {
			return nil, err
		}
		for _, j := range jobs.Data {
			id := j.ID
			if x.typ == model.JobGC {
				id = j.Store // one GC per store, named after it
			}
			bj := model.BackupJob{ID: x.typ + ":" + id, Name: cmp.Or(j.Comment, id), Type: x.typ, Schedule: j.Schedule,
				Enabled: !j.Disable && (x.typ != model.JobGC || j.Schedule != ""), Dest: j.Store, LastRun: unix(j.LastEnd),
				NextRun: unix(j.NextRun)}
			if x.typ == model.JobSync {
				arrow := " ← "
				if j.Direction == "push" {
					arrow = " → "
				}
				bj.Dest = j.Store + arrow + j.Remote + ":" + j.RemoteStore
			}
			bj.LastStatus, bj.LastError = jobStatus(j.LastState)
			if bj.LastStatus == model.BackupOK {
				bj.LastSuccess = bj.LastRun
			}
			if x.typ == model.JobGC {
				for i := range info.Stores {
					if info.Stores[i].Name == j.Store {
						info.Stores[i].LastGC, info.Stores[i].GCStatus = bj.LastRun, bj.LastStatus
					}
				}
			}
			info.Jobs = append(info.Jobs, bj)
		}
	}
	slices.SortStableFunc(info.Jobs, func(a, b model.BackupJob) int { return strings.Compare(a.ID, b.ID) })
	if m, ok := raw[FileMissing]; ok {
		for _, l := range strings.Split(strings.TrimSpace(string(m)), "\n") {
			info.Missing = append(info.Missing, l)
			snap.Warnf("not read: %s", l)
		}
	}
	snap.Backups = append(snap.Backups, info)
	snap.Sort()
	return snap, nil
}
