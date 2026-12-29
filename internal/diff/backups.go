package diff

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/backup"
	"github.com/Bestbow35/rackward/internal/model"
)

// BackupState is a protected thing's tracked status (M18, decision 0033).
type BackupState struct {
	Key       string    `json:"key"`
	Status    string    `json:"status"`
	Since     time.Time `json:"since"`      // when Status last changed
	FirstSeen time.Time `json:"first_seen"` // when it was first listed
}

// BackupSubject is a protected thing's event subject; BackupJobSubject a job's.
func BackupSubject(key string) string { return "backup:" + key }

// BackupJobSubject is a backup job's (or a job-less copy's) event subject.
func BackupJobSubject(source, id string) string { return "backup-job:" + source + "/" + id }

// backups carries backup systems' reports and raises their events.
//
// Carrying: a source that reported backups this cycle replaces its own; one
// that ran without reporting any (they're read with health, every
// schedule.health) or failed keeps its last. A source no longer configured
// loses them.
//
// Events, never on the baseline cycle and never for a source read for the
// first time (that's inventory):
//   - backup_failed: a job's last run failed and that run is new (another
//     run, or the job was fine before; for a job not listed before, newer than
//     every run known); on a system without backup jobs
//     (PBS), the same per copy;
//   - backup_missing: a protected thing turned missing or stale (from any
//     other status, or new while its source was tracked). A failed one isn't
//     missing too: backup_failed said it. Nor is one that needs no backup
//     (State.IgnoredBackups).
func (d *differ) backups(next *State, baseline bool) {
	reported := map[string]bool{}
	for _, b := range d.res.Backups {
		reported[b.Source] = true
		b.DeviceID = d.stable(b.DeviceID)
		for i := range b.Copies {
			b.Copies[i].DeviceID = d.stable(b.Copies[i].DeviceID)
		}
		for i := range b.Protect {
			b.Protect[i].DeviceID = d.stable(b.Protect[i].DeviceID)
		}
		next.Backups = append(next.Backups, b)
	}
	next.Backups = carry(next.Backups, d.prev.Backups, func(b *model.BackupInfo) string { return b.Source }, d.unreportedKeeps(reported))
	slices.SortStableFunc(next.Backups, func(a, b model.BackupInfo) int { return strings.Compare(a.Key(), b.Key()) })

	known := map[string]bool{}
	prevInfo := map[string]*model.BackupInfo{}
	for i := range d.prev.Backups {
		known[d.prev.Backups[i].Source] = true
		prevInfo[d.prev.Backups[i].Key()] = &d.prev.Backups[i]
	}
	if !baseline {
		for i := range next.Backups {
			if p := prevInfo[next.Backups[i].Key()]; p != nil && reported[next.Backups[i].Source] {
				d.backupFailures(p, &next.Backups[i])
			}
		}
	}

	prevState := map[string]*BackupState{}
	for i := range d.prev.BackupStates {
		prevState[d.prev.BackupStates[i].Key] = &d.prev.BackupStates[i]
	}
	firstSeen := func(key, dev string) time.Time {
		t := time.Time{}
		if p := prevState[key]; p != nil {
			t = p.FirstSeen
		}
		if x := d.next[dev]; x != nil && !x.FirstSeen.IsZero() && (t.IsZero() || x.FirstSeen.Before(t)) {
			t = x.FirstSeen
		}
		return t
	}
	items, _ := backup.Assess(backup.WithCheckIns(next.Backups, d.prev.CheckIns), d.o.Now, d.o.BackupMaxAge, firstSeen, d.prev.IgnoredBackups)
	next.IgnoredBackups, next.CheckIns = d.prev.IgnoredBackups, d.prev.CheckIns
	next.AcceptedExposures, next.FineOff, next.AcceptedHealth = d.prev.AcceptedExposures, d.prev.FineOff, d.prev.AcceptedHealth
	for _, it := range items {
		if it.DeviceID != "" && d.next[it.DeviceID] == nil {
			continue // the guest is gone: device_gone says so
		}
		n := BackupState{Key: it.Key, Status: it.Status, Since: d.o.Now, FirstSeen: d.o.Now}
		p := prevState[it.Key]
		if p != nil {
			n.FirstSeen = p.FirstSeen
			if p.Status == it.Status {
				n.Since = p.Since
			}
		}
		if f := firstSeen(it.Key, it.DeviceID); !f.IsZero() && f.Before(n.FirstSeen) {
			n.FirstSeen = f
		}
		bad := it.Status == backup.StatusMissing || it.Status == backup.StatusStale
		wasBad := p != nil && (p.Status == backup.StatusMissing || p.Status == backup.StatusStale || p.Status == backup.StatusFailed)
		if bad && !it.Ignored && !baseline && !wasBad && (p != nil || known[it.Origin]) {
			name := it.Name
			if x := d.next[it.DeviceID]; x != nil {
				name = label(&x.Device)
			}
			e := model.Event{Kind: model.EventBackupMissing, DeviceID: it.DeviceID, Subject: BackupSubject(it.Key),
				Summary: "No recent backup: " + targetText(name, it.Target) + " · " + strings.Join(it.Reasons, "; "),
				After:   map[string]any{"status": it.Status, "target": it.Target, "origin": it.Origin}}
			if e.DeviceID == "" {
				e.DeviceID = it.HostID
			}
			if p != nil {
				e.Before = map[string]any{"status": p.Status}
			}
			d.emit(e)
		}
		next.BackupStates = append(next.BackupStates, n)
	}
}

// stable maps a correlate ID to its stable device ID ("" when unknown).
func (d *differ) stable(id string) string {
	if id == "" {
		return ""
	}
	if s, ok := d.mapping[id]; ok {
		return s
	}
	return ""
}

func (d *differ) backupFailures(p, n *model.BackupInfo) {
	pj := map[string]*model.BackupJob{}
	for i := range p.Jobs {
		pj[p.Jobs[i].ID] = &p.Jobs[i]
	}
	sys := n.Name
	if sys == "" {
		sys = n.Source
	}
	var newest time.Time // the newest run reported last time
	for _, j := range p.Jobs {
		if j.LastRun != nil && j.LastRun.After(newest) {
			newest = *j.LastRun
		}
	}
	for _, j := range n.Jobs {
		was := pj[j.ID]
		if j.LastStatus != model.BackupFailed || (was != nil && was.LastStatus == model.BackupFailed && sameTime(was.LastRun, j.LastRun)) {
			continue
		}
		// A job not listed before is inventory, unless it failed after every
		// run known (Proxmox's "vzdump runs on" entry appears with a second job).
		if was == nil && (newest.IsZero() || j.LastRun == nil || !j.LastRun.After(newest)) {
			continue
		}
		var before map[string]any
		if was != nil {
			before = map[string]any{"last_status": was.LastStatus}
		}
		what := cmp.Or(j.Name, j.ID)
		s := "Backup failed: " + jobWord(j.Type) + " " + what + " on " + sys
		if len(j.Failed) > 0 {
			s += " · " + strings.Join(j.Failed, ", ")
		}
		if j.LastError != "" {
			s += " · " + j.LastError
		}
		d.emit(model.Event{Kind: model.EventBackupFailed, DeviceID: n.DeviceID, Subject: BackupJobSubject(n.Source, j.ID),
			Summary: s, After: map[string]any{"job": j.ID, "type": j.Type, "failed": j.Failed, "error": j.LastError, "source": n.Source},
			Before: before})
	}
	// Copies speak for themselves only on a system without backup jobs (PBS:
	// Proxmox pushes to it); elsewhere the job's event covers them.
	for _, j := range n.Jobs {
		if j.Type == model.JobBackup {
			return
		}
	}
	pc := map[string]*model.BackupCopy{}
	for i := range p.Copies {
		pc[p.Copies[i].Target+"|"+p.Copies[i].Dest] = &p.Copies[i]
	}
	for _, c := range n.Copies {
		was := pc[c.Target+"|"+c.Dest]
		if c.Job != "" || c.LastStatus != model.BackupFailed || was == nil ||
			(was.LastStatus == model.BackupFailed && sameTime(was.LastRun, c.LastRun)) {
			continue
		}
		dev := c.DeviceID
		if dev == "" {
			dev = n.DeviceID
		}
		s := "Backup failed: " + targetText(c.Name, c.Target) + " on " + sys
		if c.LastError != "" {
			s += " · " + c.LastError
		}
		d.emit(model.Event{Kind: model.EventBackupFailed, DeviceID: dev, Subject: BackupJobSubject(n.Source, c.Target),
			Summary: s, After: map[string]any{"target": c.Target, "error": c.LastError, "source": n.Source},
			Before: map[string]any{"last_status": was.LastStatus}})
	}
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func targetText(name, target string) string {
	if name == "" {
		return target
	}
	return name + " (" + target + ")"
}

func jobWord(t string) string {
	switch t {
	case model.JobReplication:
		return "replication"
	case model.JobCloudSync:
		return "cloud sync"
	case model.JobVerify:
		return "verify job"
	case model.JobSync:
		return "sync job"
	case model.JobPrune:
		return "prune job"
	case model.JobGC:
		return "garbage collection"
	case model.JobSnapshot:
		return "snapshot task"
	}
	return "backup job"
}
