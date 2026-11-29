package backupfile

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixtures = "../../../testdata/backup_status/"

func parseDir(t *testing.T, dir string) model.BackupInfo {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures + dir)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := Parse("status", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Backups) != 1 {
		t.Fatalf("backups %+v", snap.Backups)
	}
	return snap.Backups[0]
}

func TestRestic(t *testing.T) {
	b := parseDir(t, "restic")
	if b.Kind != "restic" || len(b.Copies) != 3 || len(b.Jobs) != 0 {
		t.Fatalf("info %+v", b)
	}
	// Sorted by host + paths: build-01, web-01 /etc,/srv, web-01 /var/lib/postgresql.
	c := b.Copies[1]
	want := time.Date(2026, 11, 25, 2, 2, 40, 0, time.UTC)
	if c.Target != "host/web-01" || c.Name != "web-01: /etc, /srv" || c.Count != 2 || !c.LastSuccess.Equal(want) || c.Size != 2097152 {
		t.Errorf("web-01 %+v", c)
	}
	if c := b.Copies[2]; !c.LastSuccess.Equal(time.Date(2026, 11, 25, 2, 0, 0, 0, time.UTC)) {
		t.Errorf("zone not applied %+v", c)
	}
	if c := b.Copies[0]; c.Target != "host/build-01" || c.LastStatus != model.BackupOK {
		t.Errorf("build-01 %+v", c)
	}
}

func TestBorg(t *testing.T) {
	b := parseDir(t, "borg")
	if b.Kind != "borg" || len(b.Copies) != 1 {
		t.Fatalf("info %+v", b)
	}
	c := b.Copies[0]
	if c.Target != "host/nas-01" || c.Count != 2 || c.Size != 510000000 || c.LastSuccess == nil || c.Dest != "ssh://backup@10.0.0.40/./nas" {
		t.Errorf("copy %+v", c)
	}
}

func TestRackwardFormat(t *testing.T) {
	b := parseDir(t, "rackward")
	if b.Kind != "status" || len(b.Jobs) != 3 || len(b.Copies) != 2 {
		t.Fatalf("info %+v", b)
	}
	j := b.Jobs[0]
	if j.Name != "nightly (restic)" || j.LastStatus != model.BackupFailed || j.LastError != "repository is already locked" ||
		j.LastSuccess == nil || j.NextRun == nil {
		t.Errorf("nightly %+v", j)
	}
	if j := b.Jobs[1]; j.LastStatus != model.BackupOK || j.LastSuccess == nil {
		t.Errorf("configs %+v", j)
	}
	if j := b.Jobs[2]; j.LastStatus != "" || j.LastRun != nil {
		t.Errorf("never %+v", j)
	}
	if c := b.Copies[0]; c.Target != "host/web-01" || c.Job != "nightly" || c.LastStatus != model.BackupFailed {
		t.Errorf("copy %+v", c)
	}
}

func TestNotAStatusFile(t *testing.T) {
	if _, err := Parse("x", collector.Raw{FileStatus: []byte(`{"hello": 1}`)}); err == nil {
		t.Error("parsed")
	}
	if _, err := Parse("x", collector.Raw{FileStatus: []byte(`{"rackward_backup_status": 2, "jobs": []}`)}); err == nil {
		t.Error("version 2 parsed")
	}
}

func TestFetch(t *testing.T) {
	b, err := os.ReadFile(fixtures + "restic/status.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "u" || p != "p" || r.Method != http.MethodGet {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	c, err := New(config.BackupStatus{Common: config.Common{Name: "restic", URL: srv.URL + "/s.json"}, Username: "u", Password: "p"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil || len(snap.Backups[0].Copies) != 3 {
		t.Fatalf("http: %v %+v", err, snap)
	}
	p := filepath.Join(t.TempDir(), "status.json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	c, err = New(config.BackupStatus{Common: config.Common{Name: "restic", URL: "file://" + p}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if snap, err := c.Collect(context.Background()); err != nil || len(snap.Backups[0].Copies) != 3 {
		t.Fatalf("file: %v %+v", err, snap)
	}
}
