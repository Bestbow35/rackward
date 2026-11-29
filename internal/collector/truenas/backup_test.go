package truenas

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// The lab's NAS: snapshot tasks on the pool roots only (not recursive), so no
// dataset under them has a copy, and none counts as "local snapshots" either.
func TestBackupsLab(t *testing.T) {
	snap, err := Parse("nas", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Backups) != 1 {
		t.Fatalf("backups %+v", snap.Backups)
	}
	b := snap.Backups[0]
	if b.Kind != Kind || b.DeviceKey != devKey || len(b.Jobs) != 3 || len(b.Copies) != 0 || len(b.Protect) != 7 {
		t.Fatalf("info %+v", b)
	}
	for _, j := range b.Jobs {
		if j.Type != model.JobSnapshot || j.LastStatus != model.BackupOK || j.Dest != "same pool, kept 2 months" {
			t.Errorf("job %+v", j)
		}
	}
	for _, p := range b.Protect {
		if p.Covered || p.LocalOnly {
			t.Errorf("target %+v", p)
		}
	}
}

func TestBackupsSynthetic(t *testing.T) {
	raw := load(t)
	over, err := collector.ReadRaw("../../../testdata/truenas/synthetic-backups")
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range over {
		raw[k] = v
	}
	snap, err := Parse("nas", raw)
	if err != nil {
		t.Fatal(err)
	}
	b := snap.Backups[0]
	got := map[string]model.BackupTarget{}
	for _, p := range b.Protect {
		got[p.Target] = p
	}
	if len(got) != 4 {
		t.Fatalf("protect %+v", b.Protect)
	}
	if p := got["dataset/tank/media"]; !p.Covered || p.JobRun == nil {
		t.Errorf("media %+v", p)
	}
	if p := got["dataset/tank/photos"]; !p.Covered {
		t.Errorf("photos %+v", p)
	}
	// A pull replication copies another NAS's data here: it doesn't protect docs.
	if p := got["dataset/tank/docs"]; p.Covered || !p.LocalOnly {
		t.Errorf("docs %+v", p)
	}
	if p := got["dataset/tank/scratch"]; p.Covered || !p.LocalOnly {
		t.Errorf("scratch %+v", p)
	}
	copies := map[string]model.BackupCopy{}
	for _, c := range b.Copies {
		copies[c.Target] = c
	}
	if c := copies["dataset/tank/media"]; c.LastStatus != model.BackupOK || c.LastSuccess == nil || c.Job != "replication:1" ||
		c.Dest != "backup/media" {
		t.Errorf("media copy %+v", c)
	}
	if c := copies["dataset/tank/photos"]; c.LastStatus != model.BackupFailed || c.LastError != "Failed to copy: 401 bad credentials" ||
		c.Dest != "b2-bucket" || c.LastSuccess != nil {
		t.Errorf("photos copy %+v", c)
	}
	var cs *model.BackupJob
	for i := range b.Jobs {
		if b.Jobs[i].ID == "cloudsync:4" {
			cs = &b.Jobs[i]
		}
	}
	if cs == nil || cs.Type != model.JobCloudSync || cs.Schedule != "30 1 * * *" || cs.LastStatus != model.BackupFailed {
		t.Errorf("cloud sync job %+v", cs)
	}
}

// A backup read that fails part way reports nothing (the stored state stays).
func TestBackupsPartial(t *testing.T) {
	raw := load(t)
	delete(raw, FileCloudSync)
	snap, err := Parse("nas", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Backups) != 0 {
		t.Errorf("backups %+v", snap.Backups)
	}
}
