package diff

import (
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A Proxmox node with guests; job is the node's vzdump job, copies by guest key.
type pveWorld struct {
	guests    []string // guest keys "lxc:101"
	covered   map[string]bool
	job       model.BackupJob
	copies    map[string]model.BackupCopy
	noBackups bool // health not due: no BackupInfo this run
}

func (p *pveWorld) snaps() map[string]*collector.Snapshot {
	s := collector.NewSnapshot("pve", "proxmox")
	s.Devices = []model.Device{{Key: "node", Kind: model.KindServer, Name: "pve-01", Serial: "P1", Status: model.StatusUp, Source: "proxmox"}}
	info := model.BackupInfo{DeviceKey: "node", Kind: "proxmox", Source: "pve", Name: "pve-01", Jobs: []model.BackupJob{p.job}}
	for i, k := range p.guests {
		id := strings.TrimPrefix(k, "lxc:")
		s.Guests = append(s.Guests, model.Device{Key: k, Name: "ct-" + id, ParentKey: "node", GuestKind: model.GuestLXC,
			GuestID: id, Status: model.StatusUp, Source: "proxmox", MACs: []string{"02:00:00:00:01:0" + string(rune('0'+i))}})
		info.Protect = append(info.Protect, model.BackupTarget{Target: "ct/" + id, Name: "ct-" + id, DeviceKey: k, Covered: p.covered[k]})
		if c, ok := p.copies[k]; ok {
			c.Target, c.Name, c.DeviceKey = "ct/"+id, "ct-"+id, k
			info.Copies = append(info.Copies, c)
		}
	}
	if !p.noBackups {
		s.Backups = []model.BackupInfo{info}
	}
	return map[string]*collector.Snapshot{"pve": s}
}

func TestBackupEvents(t *testing.T) {
	w := newWorld(t)
	good := func(age time.Duration) model.BackupCopy {
		t := w.now.Add(-age)
		return model.BackupCopy{LastRun: &t, LastStatus: model.BackupOK, LastSuccess: &t}
	}
	run := w.now.Add(-time.Hour)
	p := &pveWorld{guests: []string{"lxc:101", "lxc:102"}, covered: map[string]bool{"lxc:101": true, "lxc:102": true, "lxc:103": false},
		job:    model.BackupJob{ID: "job-1", Type: model.JobBackup, Enabled: true, All: true, LastRun: &run, LastStatus: model.BackupOK},
		copies: map[string]model.BackupCopy{"lxc:101": good(time.Hour), "lxc:102": good(8*24*time.Hour - 12*time.Minute)}}
	want(t, w.cycle(p.snaps()), model.EventBaseline)
	if len(w.state.Backups) != 1 || len(w.state.BackupStates) != 2 {
		t.Fatalf("state %+v %+v", w.state.Backups, w.state.BackupStates)
	}
	want(t, w.cycle(p.snaps()))

	// 102's last good copy passes 8 days: once.
	want(t, w.cycle(p.snaps()), model.EventBackupMissing)
	want(t, w.cycle(p.snaps()))

	// A new guest in no job: device_new and backup_missing.
	p.guests = append(p.guests, "lxc:103")
	evs := w.cycle(p.snaps())
	want(t, evs, model.EventDeviceNew, model.EventBackupMissing)
	for _, e := range evs {
		if e.Kind == model.EventBackupMissing && (!strings.Contains(e.Summary, "ct-103 (ct/103)") || !strings.Contains(e.Summary, "in no backup job") ||
			e.DeviceID == "" || !strings.HasPrefix(e.Subject, "backup:guest:")) {
			t.Errorf("event %+v", e)
		}
	}

	// The job's next run fails for 101: one backup_failed (not one per guest).
	run2 := w.now
	p.job.LastRun, p.job.LastStatus, p.job.Failed, p.job.LastError = &run2, model.BackupFailed, []string{"ct-101 (ct/101)"}, "1 of 3 guests failed"
	c := p.copies["lxc:101"]
	c.LastRun, c.LastStatus, c.LastError = &run2, model.BackupFailed, "start failed"
	p.copies["lxc:101"] = c
	evs = w.cycle(p.snaps())
	want(t, evs, model.EventBackupFailed)
	if e := evs[0]; !strings.Contains(e.Summary, "backup job job-1 on pve-01 · ct-101 (ct/101) · 1 of 3 guests failed") ||
		e.Subject != "backup-job:pve/job-1" {
		t.Errorf("event %+v", e)
	}
	want(t, w.cycle(p.snaps())) // the same failed run: nothing new

	// Health not due: backups kept as they were, nothing changes.
	p.noBackups = true
	want(t, w.cycle(p.snaps()))
	if len(w.state.Backups) != 1 {
		t.Fatalf("backups dropped: %+v", w.state.Backups)
	}
	p.noBackups = false

	// The next run fails again: another event.
	run3 := w.now.Add(10 * time.Minute)
	p.job.LastRun = &run3
	want(t, w.cycle(p.snaps()), model.EventBackupFailed)
}

// A backup source read for the first time is inventory.
func TestBackupNewSourceIsInventory(t *testing.T) {
	w := newWorld(t)
	p := &pveWorld{guests: []string{"lxc:101"}, noBackups: true, job: model.BackupJob{ID: "j", Type: model.JobBackup}}
	want(t, w.cycle(p.snaps()), model.EventBaseline)
	p.noBackups = false
	want(t, w.cycle(p.snaps())) // 101 in no job, no copy: shown, not news
	if len(w.state.BackupStates) != 1 || w.state.BackupStates[0].Status != "missing" {
		t.Fatalf("states %+v", w.state.BackupStates)
	}
	want(t, w.cycle(p.snaps()))
}

// PBS has no backup jobs: a failed backup of one guest is its own event.
func TestBackupFailedCopyWithoutJob(t *testing.T) {
	w := newWorld(t)
	t0 := w.now
	pbs := func(status string, at time.Time) map[string]*collector.Snapshot {
		s := collector.NewSnapshot("pbs", "pbs")
		good := t0.Add(-24 * time.Hour)
		s.Backups = []model.BackupInfo{{Kind: "pbs", Source: "pbs", Jobs: []model.BackupJob{{ID: "verify:v", Type: model.JobVerify}},
			Copies: []model.BackupCopy{{Target: "ct/101", Name: "web", Dest: "pbs:main", LastRun: &at, LastStatus: status, LastSuccess: &good}}}}
		dev := collector.NewSnapshot("sw", "test")
		dev.Devices = []model.Device{{Key: "sw", Kind: model.KindSwitch, Name: "sw-01", Serial: "S1", Status: model.StatusUp, Source: "test"}}
		return map[string]*collector.Snapshot{"pbs": s, "sw": dev}
	}
	want(t, w.cycle(pbs(model.BackupOK, t0.Add(-24*time.Hour))), model.EventBaseline)
	evs := w.cycle(pbs(model.BackupFailed, t0))
	want(t, evs, model.EventBackupFailed)
	if !strings.Contains(evs[0].Summary, "web (ct/101) on pbs") {
		t.Errorf("event %+v", evs[0])
	}
	want(t, w.cycle(pbs(model.BackupFailed, t0)))
}

// A job listed for the first time is inventory, unless it failed after every
// run known: a second job brings Proxmox's "vzdump runs on" entry with it.
func TestBackupFailedNewJobEntry(t *testing.T) {
	d := &differ{}
	old, run := time.Date(2026, 11, 22, 1, 0, 0, 0, time.UTC), time.Date(2026, 11, 26, 20, 0, 0, 0, time.UTC)
	prev := &model.BackupInfo{Source: "pve", Jobs: []model.BackupJob{{ID: "all", Type: model.JobBackup, LastRun: &old, LastStatus: model.BackupOK}}}
	next := func(at time.Time) *model.BackupInfo {
		return &model.BackupInfo{Source: "pve", Jobs: []model.BackupJob{{ID: "vzdump:n", Type: model.JobBackup, LastRun: &at, LastStatus: model.BackupFailed}}}
	}
	d.backupFailures(prev, next(old))
	want(t, d.events)
	d.backupFailures(prev, next(run))
	want(t, d.events, model.EventBackupFailed)
}

// What the user said needs no backup is tracked, and raises nothing (decision 0135).
func TestBackupIgnored(t *testing.T) {
	w := newWorld(t)
	run := w.now.Add(-time.Hour)
	last := w.now.Add(-(8*24*time.Hour - 12*time.Minute))
	p := &pveWorld{guests: []string{"lxc:101"}, covered: map[string]bool{"lxc:101": true},
		job:    model.BackupJob{ID: "job-1", Type: model.JobBackup, Enabled: true, All: true, LastRun: &run, LastStatus: model.BackupOK},
		copies: map[string]model.BackupCopy{"lxc:101": {LastRun: &last, LastStatus: model.BackupOK, LastSuccess: &last}}}
	want(t, w.cycle(p.snaps()), model.EventBaseline)
	w.state.IgnoredBackups = map[string]bool{w.state.BackupStates[0].Key: true}
	for range 3 {
		want(t, w.cycle(p.snaps()))
	}
	if s := w.state.BackupStates[0].Status; s != "stale" || len(w.state.IgnoredBackups) != 1 {
		t.Errorf("status %q, ignored %v", s, w.state.IgnoredBackups)
	}
}
