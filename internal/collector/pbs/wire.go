package pbs

import (
	"encoding/json"
	"strings"
)

// Wire types: the API answers' "data", only the fields the parser reads (the
// fixture scrubber re-encodes captures through these). Written from the
// Proxmox Backup Server 3.x / 4.x API reference; not verified on hardware.

type envelope[T any] struct {
	Data T `json:"data"`
}

// Version is /version.
type Version = envelope[struct {
	Version string `json:"version"`
	Release string `json:"release,omitempty"`
}]

// Datastores is /admin/datastore.
type Datastores = envelope[[]struct {
	Store       string `json:"store" scrub:"label"`
	Comment     string `json:"comment,omitempty" scrub:"label"`
	Maintenance string `json:"maintenance,omitempty"`
}]

// Usage is /status/datastore-usage: each store's size and use.
type Usage = envelope[[]struct {
	Store string `json:"store" scrub:"label"`
	Total int64  `json:"total,omitempty"`
	Used  int64  `json:"used,omitempty"`
	Avail int64  `json:"avail,omitempty"`
	Error string `json:"error,omitempty" scrub:"label"`
	// Full is when it reckons the store will be full, from its last month. In
	// the past: use is flat or falling. Missing: too few days yet.
	Full int64 `json:"estimated-full-date,omitempty"`
}]

// Namespaces is /admin/datastore/<store>/namespace.
type Namespaces = envelope[[]struct {
	NS string `json:"ns" scrub:"path"`
}]

// Groups is /admin/datastore/<store>/groups: one per guest / host backed up.
type Groups = envelope[[]wireGroup]

type wireGroup struct {
	Type string `json:"backup-type"` // vm | ct | host
	// ID is a VMID for vm / ct (kept: it's how a copy finds its guest), a
	// hostname for host.
	ID         string `json:"backup-id"`
	LastBackup int64  `json:"last-backup"`
	Count      int    `json:"backup-count"`
	Comment    string `json:"comment,omitempty" scrub:"name"` // Proxmox's notes template: the guest's name by default
}

// Snapshots is /admin/datastore/<store>/snapshots, cut at fetch to each
// group's newest (a store holds thousands).
type Snapshots = envelope[[]wireSnapshot]

type wireSnapshot struct {
	Type         string `json:"backup-type"`
	ID           string `json:"backup-id"`
	Time         int64  `json:"backup-time"`
	Size         int64  `json:"size,omitempty"`
	Verification *struct {
		State string `json:"state"` // ok | failed
	} `json:"verification,omitempty"`
}

// Jobs is /admin/verify, /admin/prune, /admin/sync or /admin/gc: every job
// with its last run.
type Jobs = envelope[[]wireJob]

type wireJob struct {
	ID          string `json:"id,omitempty" scrub:"label"`
	Store       string `json:"store,omitempty" scrub:"label"`
	Schedule    string `json:"schedule,omitempty"`
	Comment     string `json:"comment,omitempty" scrub:"label"`
	Remote      string `json:"remote,omitempty" scrub:"label"`
	RemoteStore string `json:"remote-store,omitempty" scrub:"label"`
	Direction   string `json:"sync-direction,omitempty"` // push | pull; pull when absent
	Disable     bool   `json:"disable,omitempty"`
	// last-run-state is "ok", an error message, or absent (never ran).
	LastState string `json:"last-run-state,omitempty" scrub:"label"`
	LastEnd   int64  `json:"last-run-endtime,omitempty"`
	NextRun   int64  `json:"next-run,omitempty"`
}

// Tasks is /nodes/localhost/tasks?typefilter=backup: who sent what, and
// whether it worked.
type Tasks = envelope[[]wireTask]

type wireTask struct {
	WorkerID  string `json:"worker_id,omitempty" scrub:"path"` // "<store>:<type>/<id>" (namespaces: "<store>:<ns>:<type>/<id>")
	StartTime int64  `json:"starttime"`
	EndTime   int64  `json:"endtime,omitempty"`
	Status    string `json:"status,omitempty" scrub:"label"` // OK | an error | WARNINGS: n
}

// WireType returns a pointer to the wire type for a raw file, or nil if the
// parser doesn't read it. Used by the fixture scrubber.
func WireType(file string) any {
	switch {
	case file == FileVersion:
		return &Version{}
	case file == FileDatastores:
		return &Datastores{}
	case file == FileUsage:
		return &Usage{}
	case file == FileVerify, file == FilePrune, file == FileSync, file == FileGC:
		return &Jobs{}
	case file == FileTasks:
		return &Tasks{}
	case strings.HasSuffix(file, "/namespaces.json"):
		return &Namespaces{}
	case strings.Contains(file, "/groups"):
		return &Groups{}
	case strings.Contains(file, "/snapshots"):
		return &Snapshots{}
	}
	return nil
}

// newestSnapshots keeps each group's newest snapshot.
func newestSnapshots(b []byte) ([]byte, error) {
	var s Snapshots
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	best := map[string]wireSnapshot{}
	var order []string
	for _, x := range s.Data {
		k := x.Type + "/" + x.ID
		if p, ok := best[k]; !ok || x.Time > p.Time {
			if !ok {
				order = append(order, k)
			}
			best[k] = x
		}
	}
	out := Snapshots{Data: []wireSnapshot{}}
	for _, k := range order {
		out.Data = append(out.Data, best[k])
	}
	return json.Marshal(out)
}
