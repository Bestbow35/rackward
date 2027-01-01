package model

import "time"

// Backup statuses of a job, a run or a copy (M18, decision 0033).
const (
	BackupOK      = "ok"
	BackupWarning = "warning" // finished with warnings (some files skipped)
	BackupFailed  = "failed"
	BackupRunning = "running"
)

// Backup job types.
const (
	JobBackup      = "backup"      // copies guests / hosts / files somewhere else
	JobReplication = "replication" // ZFS send to another pool or host
	JobCloudSync   = "cloudsync"   // to a cloud bucket / remote
	JobSnapshot    = "snapshot"    // local snapshots on the same pool: not a copy
	JobVerify      = "verify"      // PBS: reads the copies back
	JobPrune       = "prune"       // PBS: drops old copies
	JobGC          = "gc"          // PBS: garbage collection
	JobSync        = "sync"        // PBS: pulls a remote datastore
)

// BackupInfo is what one backup system reports (M18, decision 0033): its
// jobs, the newest copy of each thing it holds, what it should protect, and
// its datastores. A source reports one per system it reads (a Proxmox node,
// a PBS, a NAS, a status file); when it doesn't read backups in a run, it
// reports none and its last ones are kept.
type BackupInfo struct {
	DeviceKey string `json:"device_key,omitempty"` // the system's device in the snapshot (PVE node, NAS)
	DeviceID  string `json:"device_id,omitempty"`  // set by correlate
	Kind      string `json:"kind"`                 // proxmox | pbs | truenas | synology | restic | borg | status | duplicati | kopia | backrest | urbackup | zerobyte | healthchecks
	Source    string `json:"source"`               // collector instance name
	Name      string `json:"name,omitempty"`       // the system's own name ("PVE1", "pbs-01")

	Jobs   []BackupJob  `json:"jobs"`
	Copies []BackupCopy `json:"copies"`
	// Protect lists what should have a copy (a Proxmox node's guests, a NAS's
	// datasets), each with whether a job covers it. Copies from any system
	// count for them.
	Protect []BackupTarget `json:"protect,omitempty"`
	Stores  []BackupStore  `json:"stores,omitempty"`
	// Missing lists the parts the system didn't answer for ("task logs").
	Missing []string `json:"missing,omitempty"`
}

// Key identifies an info: "<source>|<kind>|<device key or id>".
func (b *BackupInfo) Key() string {
	id := b.DeviceID
	if id == "" {
		id = b.DeviceKey
	}
	return b.Source + "|" + b.Kind + "|" + id
}

// BackupJob is a scheduled backup, replication, sync, verify or prune job.
type BackupJob struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Type     string `json:"type"` // JobBackup, JobReplication…
	Schedule string `json:"schedule,omitempty"`
	Enabled  bool   `json:"enabled"`
	Dest     string `json:"dest,omitempty"` // a storage, datastore, remote, bucket

	// What it covers, in BackupCopy.Target form ("ct/101", "dataset/tank/media").
	// All = every guest of its host (vzdump --all). Recursive: a dataset's
	// children count too.
	All       bool     `json:"all,omitempty"`
	Targets   []string `json:"targets,omitempty"`
	Exclude   []string `json:"exclude,omitempty"`
	Recursive bool     `json:"recursive,omitempty"`

	LastRun     *time.Time `json:"last_run,omitempty"`
	LastStatus  string     `json:"last_status,omitempty"` // BackupOK… "" = never ran
	LastError   string     `json:"last_error,omitempty"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	NextRun     *time.Time `json:"next_run,omitempty"`
	// Failed names what failed in the last run when only some of it did
	// ("seerr (ct/102)").
	Failed []string `json:"failed,omitempty"`
}

// BackupCopy is the newest copy of one thing a system holds, or tried to
// make: a guest, a host, a dataset, a set of paths.
type BackupCopy struct {
	// Target: "vm/<id>" | "ct/<id>" (Proxmox guests, as PBS names them) |
	// "host/<name>" | "dataset/<pool/name>" | "path/<…>".
	Target    string `json:"target"`
	Name      string `json:"name,omitempty"`       // the guest's / host's name as the backup records it
	DeviceKey string `json:"device_key,omitempty"` // the protected device, when it's in the same snapshot
	DeviceID  string `json:"device_id,omitempty"`  // set by correlate
	Job       string `json:"job,omitempty"`        // the job ID that made it, when known
	Dest      string `json:"dest,omitempty"`

	LastRun     *time.Time `json:"last_run,omitempty"`
	LastStatus  string     `json:"last_status,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	LastSuccess *time.Time `json:"last_success,omitempty"`
	Count       int        `json:"count,omitempty"`    // copies kept
	Size        int64      `json:"size,omitempty"`     // bytes, newest copy
	Verified    string     `json:"verified,omitempty"` // ok | failed | "" (not verified / unknown)
	// MaxAgeMin is how old a good copy may get by its own schedule, when that
	// is known (a check-in, decision 0157): a monthly one isn't too old after a week.
	MaxAgeMin int `json:"max_age_min,omitempty"`
}

// BackupTarget is something that should have a copy.
type BackupTarget struct {
	Target    string `json:"target"`
	Name      string `json:"name,omitempty"`
	DeviceKey string `json:"device_key,omitempty"` // the guest in the snapshot
	DeviceID  string `json:"device_id,omitempty"`  // set by correlate
	// Covered: an enabled job includes it. LocalOnly: only snapshots on the
	// same pool do (a NAS dataset with a snapshot task and nothing else).
	Covered   bool `json:"covered"`
	LocalOnly bool `json:"local_only,omitempty"`
	// JobRun is the newest run of a job that covers it: a thing first seen
	// before that run and still without a copy was skipped, not "new".
	JobRun *time.Time `json:"job_run,omitempty"`
}

// BackupStore is a backup datastore (PBS): its usage and housekeeping.
type BackupStore struct {
	Name        string     `json:"name"`
	Total       int64      `json:"total,omitempty"`
	Used        int64      `json:"used,omitempty"`
	Groups      int        `json:"groups,omitempty"`
	Snapshots   int        `json:"snapshots,omitempty"`
	LastGC      *time.Time `json:"last_gc,omitempty"`
	GCStatus    string     `json:"gc_status,omitempty"`
	Unverified  int        `json:"unverified,omitempty"`    // newest snapshots never verified
	VerifyFails int        `json:"verify_failed,omitempty"` // newest snapshots that failed verification
	// FullAt is when the server itself reckons it will be full (decision 0133); in the past when it isn't filling up.
	FullAt *time.Time `json:"full_at,omitempty"`
}
