package truenas

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Backups (M18, decision 0033): replication, cloud sync and rsync tasks copy
// datasets off the pool; snapshot tasks keep copies on it. Read with health.
const (
	FileReplication = "replication.query.json"
	FileCloudSync   = "cloudsync.query.json"
	FileRsync       = "rsynctask.query.json"
	FileSnapTasks   = "pool.snapshottask.query.json"
	FileDatasets    = "pool.dataset.query.json"
)

// datasetQuery asks for names, where each is mounted and its sizes (decision
// 0046): no other properties, no children trees.
var datasetQuery = []any{[]any{}, map[string]any{
	"extra": map[string]any{"flat": true, "retrieve_children": true,
		"properties": []string{"name", "mountpoint", "used", "available", "usedbysnapshots", "referenced"}},
	"select": []string{"name", "pool", "type", "mountpoint", "used", "available", "usedbysnapshots", "referenced"},
}}

// --- wire types ---

// tnDate decodes {"$date": <ms>}.
type tnDate struct {
	MS int64 `json:"$date"`
}

func (d *tnDate) time() *time.Time {
	if d == nil || d.MS <= 0 {
		return nil
	}
	t := time.UnixMilli(d.MS).UTC()
	return &t
}

// tnSchedule is a task's cron schedule.
type tnSchedule struct {
	Minute string `json:"minute,omitempty"`
	Hour   string `json:"hour,omitempty"`
	Dom    string `json:"dom,omitempty"`
	Month  string `json:"month,omitempty"`
	Dow    string `json:"dow,omitempty"`
}

func (s *tnSchedule) text() string {
	if s == nil || s.Minute == "" {
		return ""
	}
	return strings.Join([]string{s.Minute, s.Hour, s.Dom, s.Month, s.Dow}, " ")
}

// tnState is a replication / snapshot task's state.
type tnState struct {
	State    string  `json:"state,omitempty"` // FINISHED | ERROR | RUNNING | PENDING | WAITING | HOLD
	Datetime *tnDate `json:"datetime,omitempty"`
	Error    string  `json:"error,omitempty" scrub:"label"`
}

// tnJob is a cloud sync / rsync task's last job.
type tnJob struct {
	State        string  `json:"state,omitempty"` // SUCCESS | FAILED | RUNNING | ABORTED | WAITING
	TimeFinished *tnDate `json:"time_finished,omitempty"`
	TimeStarted  *tnDate `json:"time_started,omitempty"`
	Error        string  `json:"error,omitempty" scrub:"label"`
}

// Replications is replication.query.
type Replications []struct {
	ID             int         `json:"id"`
	Name           string      `json:"name,omitempty" scrub:"label"`
	Direction      string      `json:"direction,omitempty"` // PUSH | PULL
	Transport      string      `json:"transport,omitempty"` // SSH | SSH+NETCAT | LOCAL
	SourceDatasets []string    `json:"source_datasets,omitempty" scrub:"path"`
	TargetDataset  string      `json:"target_dataset,omitempty" scrub:"path"`
	Recursive      bool        `json:"recursive"`
	Exclude        []string    `json:"exclude,omitempty" scrub:"path"`
	Enabled        bool        `json:"enabled"`
	Auto           bool        `json:"auto"`
	Schedule       *tnSchedule `json:"schedule,omitempty"`
	State          *tnState    `json:"state,omitempty"`
}

// CloudSyncs is cloudsync.query.
type CloudSyncs []struct {
	ID          int         `json:"id"`
	Description string      `json:"description,omitempty" scrub:"label"`
	Path        string      `json:"path,omitempty" scrub:"path"`
	Direction   string      `json:"direction,omitempty"` // PUSH | PULL
	Enabled     bool        `json:"enabled"`
	Schedule    *tnSchedule `json:"schedule,omitempty"`
	Job         *tnJob      `json:"job,omitempty"`
	Credentials *struct {
		Name     string `json:"name,omitempty" scrub:"label"`
		Provider any    `json:"provider,omitempty"` // a string, or {"type": "S3", …} on 25.10
	} `json:"credentials,omitempty"`
}

// Rsyncs is rsynctask.query.
type Rsyncs []struct {
	ID         int         `json:"id"`
	Desc       string      `json:"desc,omitempty" scrub:"label"`
	Path       string      `json:"path,omitempty" scrub:"path"`
	Direction  string      `json:"direction,omitempty"` // PUSH | PULL
	RemoteHost string      `json:"remotehost,omitempty" scrub:"host"`
	Enabled    bool        `json:"enabled"`
	Schedule   *tnSchedule `json:"schedule,omitempty"`
	Job        *tnJob      `json:"job,omitempty"`
}

// SnapTasks is pool.snapshottask.query.
type SnapTasks []struct {
	ID            int         `json:"id"`
	Dataset       string      `json:"dataset" scrub:"path"`
	Recursive     bool        `json:"recursive"`
	Exclude       []string    `json:"exclude,omitempty" scrub:"path"`
	Enabled       bool        `json:"enabled"`
	LifetimeValue int         `json:"lifetime_value,omitempty"`
	LifetimeUnit  string      `json:"lifetime_unit,omitempty"`
	Schedule      *tnSchedule `json:"schedule,omitempty"`
	State         *tnState    `json:"state,omitempty"`
}

// Datasets is pool.dataset.query (flat).
type Datasets []struct {
	Name       string     `json:"name" scrub:"path"`
	Pool       string     `json:"pool" scrub:"root"`
	Type       string     `json:"type"` // FILESYSTEM | VOLUME
	Mountpoint zfsText    `json:"mountpoint,omitempty" scrub:"path"`
	Used       *zfsNumber `json:"used,omitempty"`
	Available  *zfsNumber `json:"available,omitempty"`
	Snapshots  *zfsNumber `json:"usedbysnapshots,omitempty"`
	Referenced *zfsNumber `json:"referenced,omitempty"`
}

// zfsNumber is a numeric ZFS property: {"parsed": <bytes>, …}.
type zfsNumber struct {
	Parsed int64 `json:"parsed"`
}

// zfsText is a text property, given either as a string or as {"value": "…"}.
// A dataset that isn't mounted has none.
type zfsText string

// UnmarshalJSON accepts both shapes.
func (t *zfsText) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		var p struct {
			Value *string `json:"value"`
		}
		if err := json.Unmarshal(b, &p); err != nil {
			return err
		}
		if p.Value != nil {
			s = *p.Value
		}
	}
	*t = zfsText(s)
	return nil
}

// --- parse ---

// skipDataset: TrueNAS's own datasets, never user data.
func skipDataset(name string) bool {
	for _, seg := range strings.Split(name, "/") {
		if strings.HasPrefix(seg, ".") || seg == "ix-applications" || seg == "ix-apps" {
			return true
		}
	}
	return false
}

// protectable lists the datasets that should have a copy: each pool's
// direct children, or the pool itself when it has none. Deeper ones are
// covered through them.
func protectable(ds Datasets, boot string) []string {
	kids := map[string][]string{}
	var roots []string
	for _, d := range ds {
		if d.Pool == boot || skipDataset(d.Name) {
			continue
		}
		parent, _, nested := strings.Cut(d.Name, "/")
		switch {
		case !nested:
			roots = append(roots, d.Name)
		case strings.Count(d.Name, "/") == 1:
			kids[parent] = append(kids[parent], d.Name)
		}
	}
	slices.Sort(roots)
	var out []string
	for _, r := range roots {
		if len(kids[r]) == 0 {
			out = append(out, r)
			continue
		}
		k := kids[r]
		slices.Sort(k)
		out = append(out, k...)
	}
	return out
}

// within: dataset d is a or under a (recursive) — or a is under d, which
// copies part of it.
func covers(src string, recursive bool, d string) bool {
	return src == d || strings.HasPrefix(src, d+"/") || (recursive && strings.HasPrefix(d, src+"/"))
}

// mountDataset turns "/mnt/tank/media/photos" into "tank/media/photos".
func mountDataset(p string) string {
	p = strings.TrimSuffix(path.Clean(p), "/")
	if rest, ok := strings.CutPrefix(p, "/mnt/"); ok {
		return rest
	}
	return ""
}

func replStatus(st *tnState) (status, errText string, at *time.Time) {
	if st == nil {
		return "", "", nil
	}
	at = st.Datetime.time()
	switch strings.ToUpper(st.State) {
	case "FINISHED", "SUCCESS":
		return model.BackupOK, "", at
	case "ERROR", "FAILED":
		return model.BackupFailed, firstLine(st.Error), at
	case "RUNNING":
		return model.BackupRunning, "", at
	}
	return "", "", at
}

func jobStatus(j *tnJob) (status, errText string, at *time.Time) {
	if j == nil {
		return "", "", nil
	}
	at = j.TimeFinished.time()
	if at == nil {
		at = j.TimeStarted.time()
	}
	switch strings.ToUpper(j.State) {
	case "SUCCESS":
		return model.BackupOK, "", at
	case "FAILED", "ABORTED", "ERROR":
		return model.BackupFailed, firstNonEmpty(firstLine(j.Error), strings.ToLower(j.State)), at
	case "RUNNING":
		return model.BackupRunning, "", at
	}
	return "", "", at
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 160 {
		s = strings.TrimSpace(s[:157]) + "…"
	}
	return s
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// parseStorage lists the filesystems with their sizes (decision 0046). TrueNAS's
// own datasets and the boot pool aren't user data. Datasets read without sizes
// (an older recording) give nothing.
func parseStorage(snap *collector.Snapshot, raw collector.Raw, bootPool string) error {
	var ds Datasets
	ok, err := decode(raw, FileDatasets, &ds)
	if err != nil || !ok {
		return err
	}
	for _, d := range ds {
		if d.Type != "FILESYSTEM" || d.Pool == bootPool || skipDataset(d.Name) || d.Used == nil {
			continue
		}
		a := model.StorageArea{DeviceKey: devKey, Source: snap.Collector, Kind: model.AreaDataset, Name: d.Name,
			Used: d.Used.Parsed}
		if m := string(d.Mountpoint); strings.HasPrefix(m, "/") {
			a.Path = m
		}
		if d.Available != nil {
			a.Available = d.Available.Parsed
		}
		// Used counts the children's snapshots too, so Snapshots does.
		for _, c := range ds {
			if c.Snapshots != nil && (c.Name == d.Name || strings.HasPrefix(c.Name, d.Name+"/")) {
				a.Snapshots += c.Snapshots.Parsed
			}
		}
		// What a mount of it shows as used.
		switch {
		case d.Referenced != nil:
			a.Own = d.Referenced.Parsed
		case d.Snapshots != nil:
			a.Own = max(d.Used.Parsed-d.Snapshots.Parsed, 0)
		}
		snap.Storage = append(snap.Storage, a)
	}
	return nil
}

// parseBackups builds the NAS's BackupInfo. Nothing is reported when the
// dataset list wasn't read (health not due, or it failed).
func parseBackups(snap *collector.Snapshot, raw collector.Raw, name, bootPool string) error {
	var ds Datasets
	ok, err := decode(raw, FileDatasets, &ds)
	if err != nil || !ok {
		return err
	}
	var repl Replications
	var cs CloudSyncs
	var rs Rsyncs
	var st SnapTasks
	for _, x := range []struct {
		file string
		v    any
	}{{FileReplication, &repl}, {FileCloudSync, &cs}, {FileRsync, &rs}, {FileSnapTasks, &st}} {
		if ok, err := decode(raw, x.file, x.v); err != nil {
			return err
		} else if !ok {
			return nil // a part missing: keep what's stored rather than report false gaps
		}
	}
	info := model.BackupInfo{DeviceKey: devKey, Kind: Kind, Source: snap.Collector, Name: name,
		Jobs: []model.BackupJob{}, Copies: []model.BackupCopy{}}

	// A copying job: its ID, and what it covers ("dataset/…" form).
	type copier struct {
		job       *model.BackupJob
		srcs      []string
		recursive bool
	}
	var copiers []copier
	addJob := func(j model.BackupJob, srcs []string, recursive bool) {
		info.Jobs = append(info.Jobs, j)
		if j.Enabled && j.Type != model.JobSnapshot {
			copiers = append(copiers, copier{&info.Jobs[len(info.Jobs)-1], srcs, recursive})
		}
	}
	for _, r := range repl {
		j := model.BackupJob{ID: "replication:" + strconv.Itoa(r.ID), Name: firstNonEmpty(r.Name, "replication "+strconv.Itoa(r.ID)),
			Type: model.JobReplication, Schedule: r.Schedule.text(), Enabled: r.Enabled, Recursive: r.Recursive,
			Dest: r.TargetDataset}
		if strings.EqualFold(r.Transport, "LOCAL") {
			j.Dest += " (same NAS)"
		}
		for _, s := range r.SourceDatasets {
			j.Targets = append(j.Targets, "dataset/"+s)
		}
		for _, s := range r.Exclude {
			j.Exclude = append(j.Exclude, "dataset/"+s)
		}
		j.LastStatus, j.LastError, j.LastRun = replStatus(r.State)
		if j.LastStatus == model.BackupOK {
			j.LastSuccess = j.LastRun
		}
		srcs := r.SourceDatasets
		if strings.EqualFold(r.Direction, "PULL") {
			srcs = nil // it copies another system's datasets here
		}
		addJob(j, srcs, r.Recursive)
	}
	syncJob := func(id, typ, name, p, dir, dest string, en bool, sch *tnSchedule, last *tnJob) {
		j := model.BackupJob{ID: id, Name: name, Type: typ, Schedule: sch.text(), Enabled: en, Dest: dest}
		ds := mountDataset(p)
		if ds != "" {
			j.Targets = []string{"dataset/" + ds}
		}
		j.LastStatus, j.LastError, j.LastRun = jobStatus(last)
		if j.LastStatus == model.BackupOK {
			j.LastSuccess = j.LastRun
		}
		var srcs []string
		if ds != "" && !strings.EqualFold(dir, "PULL") {
			srcs = []string{ds}
		}
		addJob(j, srcs, true)
	}
	for _, c := range cs {
		dest := "cloud"
		if c.Credentials != nil {
			dest = c.Credentials.Name
		}
		syncJob("cloudsync:"+strconv.Itoa(c.ID), model.JobCloudSync, firstNonEmpty(c.Description, "cloud sync "+strconv.Itoa(c.ID)),
			c.Path, c.Direction, dest, c.Enabled, c.Schedule, c.Job)
	}
	for _, r := range rs {
		syncJob("rsync:"+strconv.Itoa(r.ID), model.JobBackup, firstNonEmpty(r.Desc, "rsync "+strconv.Itoa(r.ID)),
			r.Path, r.Direction, r.RemoteHost, r.Enabled, r.Schedule, r.Job)
	}
	type snapper struct {
		ds        string
		recursive bool
	}
	var snappers []snapper
	for _, t := range st {
		j := model.BackupJob{ID: "snapshot:" + strconv.Itoa(t.ID), Name: "snapshots of " + t.Dataset, Type: model.JobSnapshot,
			Schedule: t.Schedule.text(), Enabled: t.Enabled, Recursive: t.Recursive, Targets: []string{"dataset/" + t.Dataset},
			Dest: "same pool"}
		if t.LifetimeValue > 0 {
			unit := strings.ToLower(t.LifetimeUnit)
			if t.LifetimeValue != 1 {
				unit += "s"
			}
			j.Dest += fmt.Sprintf(", kept %d %s", t.LifetimeValue, unit)
		}
		j.LastStatus, j.LastError, j.LastRun = replStatus(t.State)
		if j.LastStatus == model.BackupOK {
			j.LastSuccess = j.LastRun
		}
		addJob(j, nil, false)
		if t.Enabled {
			snappers = append(snappers, snapper{t.Dataset, t.Recursive})
		}
	}

	for _, d := range protectable(ds, bootPool) {
		t := model.BackupTarget{Target: "dataset/" + d, Name: d}
		for _, c := range copiers {
			for _, s := range c.srcs {
				if !covers(s, c.recursive, d) {
					continue
				}
				t.Covered = true
				if c.job.LastRun != nil && (t.JobRun == nil || c.job.LastRun.After(*t.JobRun)) {
					t.JobRun = c.job.LastRun
				}
				info.Copies = append(info.Copies, model.BackupCopy{Target: t.Target, Name: d, Job: c.job.ID, Dest: c.job.Dest,
					LastRun: c.job.LastRun, LastStatus: c.job.LastStatus, LastError: c.job.LastError, LastSuccess: c.job.LastSuccess})
				break
			}
		}
		if !t.Covered {
			for _, s := range snappers {
				if s.ds == d || (s.recursive && strings.HasPrefix(d, s.ds+"/")) {
					t.LocalOnly = true
				}
			}
		}
		info.Protect = append(info.Protect, t)
	}
	snap.Backups = append(snap.Backups, info)
	return nil
}
