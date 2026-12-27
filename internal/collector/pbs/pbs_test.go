package pbs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixtures = "../../../testdata/pbs/synthetic-4"

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParse(t *testing.T) {
	snap, err := Parse("pbs-01", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Backups) != 1 || len(snap.Devices) != 0 {
		t.Fatalf("snapshot %+v", snap)
	}
	b := snap.Backups[0]
	if b.Kind != Kind || b.Source != "pbs-01" || len(b.Stores) != 2 || len(b.Copies) != 5 || len(b.Protect) != 0 {
		t.Fatalf("info %+v", b)
	}
	if s := b.Stores[0]; s.Name != "main" || s.Used != 3500000000000 || s.Groups != 5 || s.Snapshots != 68 || s.VerifyFails != 1 ||
		s.Unverified != 1 || s.LastGC == nil || s.GCStatus != model.BackupOK {
		t.Errorf("store %+v", s)
	}
	copies := map[string]model.BackupCopy{}
	for _, c := range b.Copies {
		copies[c.Target+" "+c.Dest] = c
	}
	if c := copies["ct/101 pbs-01:main"]; c.Name != "web-01" || c.LastStatus != model.BackupOK || c.Verified != "ok" || c.Count != 14 ||
		c.Size != 2147483648 {
		t.Errorf("ct/101 %+v", c)
	}
	if c := copies["ct/101 pbs-01:main (lab2)"]; c.Name != "app-07" || c.LastStatus != model.BackupOK {
		t.Errorf("ct/101 in lab2 %+v", c)
	}
	if c := copies["vm/102 pbs-01:main"]; c.Verified != "failed" {
		t.Errorf("vm/102 %+v", c)
	}
	// The last task failed after the last good copy.
	if c := copies["ct/105 pbs-01:main"]; c.LastStatus != model.BackupFailed || c.LastError != "backup failed: connection reset by peer" ||
		c.LastSuccess == nil || !c.LastSuccess.Before(*c.LastRun) {
		t.Errorf("ct/105 %+v", c)
	}
	if c := copies["host/build-01 pbs-01:main"]; c.LastStatus != model.BackupOK {
		t.Errorf("host %+v", c)
	}
	jobs := map[string]model.BackupJob{}
	for _, j := range b.Jobs {
		jobs[j.ID] = j
	}
	if len(jobs) != 6 {
		t.Errorf("jobs %+v", b.Jobs)
	}
	if j := jobs["verify:v-main"]; j.Type != model.JobVerify || j.LastStatus != model.BackupOK || j.LastSuccess == nil || !j.Enabled {
		t.Errorf("verify %+v", j)
	}
	if j := jobs["prune:p-main"]; j.LastStatus != "" || j.LastRun != nil || j.NextRun == nil {
		t.Errorf("prune %+v", j)
	}
	if j := jobs["sync:s-offsite"]; j.LastStatus != model.BackupFailed || j.LastError != "connection error: host unreachable" ||
		j.Dest != "offsite ← pbs-02:main" {
		t.Errorf("sync %+v", j)
	}
	if j := jobs["sync:s-push"]; j.LastStatus != model.BackupOK || j.Dest != "main → pbs-03:cloud" {
		t.Errorf("push sync %+v", j)
	}
	if j := jobs["gc:offsite"]; j.Enabled || j.LastStatus != model.BackupOK {
		t.Errorf("gc offsite (no schedule) %+v", j)
	}
}

func TestFetch(t *testing.T) {
	t.Run("4.x", func(t *testing.T) { testFetch(t, false) })
	t.Run("before push jobs", func(t *testing.T) { testFetch(t, true) })
}

// testFetch reads a fake PBS. old = one that refuses the sync-direction parameter (before 3.3); a new one lists the push
// jobs only when asked.
func testFetch(t *testing.T, old bool) {
	raw := load(t)
	if old {
		raw[FileSync] = []byte(`{"data": [{"id": "s-offsite", "store": "offsite", "remote": "pbs-02", "remote-store": "main"}]}`)
	}
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "PBSAPIToken=rackward@pbs!rackward:secret" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/api2/json")
		mu.Lock()
		paths = append(paths, r.URL.RequestURI())
		mu.Unlock()
		file := map[string]string{"/version": FileVersion, "/admin/datastore": FileDatastores, "/status/datastore-usage": FileUsage,
			"/admin/verify": FileVerify, "/admin/prune": FilePrune, "/admin/sync": FileSync, "/admin/gc": FileGC,
			"/nodes/localhost/tasks": FileTasks}[p]
		if rest, ok := strings.CutPrefix(p, "/admin/datastore/"); ok {
			store, what, _ := strings.Cut(rest, "/")
			ns := r.URL.Query().Get("ns")
			switch what {
			case "namespace":
				file = NamespacesFile(store)
			case "groups":
				file = GroupsFile(store, ns)
			case "snapshots":
				file = SnapshotsFile(store, ns)
			}
		}
		if dir := r.URL.Query().Get("sync-direction"); file == FileSync && old && dir != "" {
			http.Error(w, "parameter verification errors", http.StatusBadRequest)
			return
		} else if file == FileSync && !old && dir != "all" {
			_, _ = w.Write([]byte(`{"data": []}`))
			return
		}
		b, ok := raw[file]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(b)
	}))
	defer srv.Close()
	c, err := New(config.PBS{Common: config.Common{Name: "pbs-01", URL: srv.URL, Insecure: true}, TokenID: "rackward@pbs!rackward",
		TokenSecret: "secret"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Backups) != 1 || len(snap.Backups[0].Copies) != 5 || len(snap.Warnings) != 0 {
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("snapshot %+v (paths %v)", snap, paths)
	}
	syncs, want := 0, 2
	if old {
		want = 1
	}
	for _, j := range snap.Backups[0].Jobs {
		if j.Type == model.JobSync {
			syncs++
		}
	}
	if syncs != want {
		t.Errorf("%d sync jobs, want %d", syncs, want)
	}
}
