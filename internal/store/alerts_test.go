package store

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
)

// Updating reopens the warnings that still hold (decision 0173), without a
// message; what is fine by now, or was only news, stays closed. Going back
// makes them notices again.
func TestWarningsReopened(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "w.db"), quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	cycle(t, s, dumbLab(), time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	fsys, err := fs.Sub(migrationFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, s.db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 83); err != nil {
		t.Fatal(err)
	}
	var dev string
	if err := s.db.QueryRow(`SELECT id FROM device LIMIT 1`).Scan(&dev); err != nil {
		t.Fatal(err)
	}
	for name, status := range map[string]string{"sda": "warning", "sdb": "ok", "sdc": "degraded"} {
		mustExec(t, s.db, `INSERT INTO health (device_id, kind, name, status, source) VALUES (?, 'disk', ?, ?, 'x')`, dev, name, status)
	}
	notice := `INSERT INTO incident (id, key, title, notice, state, opened_at, resolved_at) VALUES (?, ?, 'x', 1, 'resolved', '2026-11-20T12:00:00Z', '2026-11-20T12:00:00Z')`
	for id, key := range map[int]string{1: "disk/sda", 2: "disk/sda", 3: "disk/sdb", 4: "disk/sdc"} {
		mustExec(t, s.db, notice, id, "health:"+dev+"/"+key)
	}
	mustExec(t, s.db, notice, 5, "device:"+dev)
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	open, err := s.Incidents(ctx, IncidentQuery{Open: true})
	if err != nil || len(open) != 1 || open[0].ID != 2 || !open[0].Warning || open[0].Notice || open[0].Told != nil {
		t.Fatalf("open = %+v, %v", open, err)
	}
	if problems, err := s.Incidents(ctx, IncidentQuery{Open: true, Problems: true}); err != nil || len(problems) != 0 {
		t.Errorf("problems = %+v, %v", problems, err)
	}
	if _, err := p.DownTo(ctx, 83); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM incident WHERE notice = 1 AND state = 'resolved' AND resolved_at <> ''`).Scan(&n); err != nil || n != 5 {
		t.Errorf("after going back: %d notices, %v", n, err)
	}
}

func TestAcknowledge(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "a.db"), quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	at := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	id, err := s.CreateIncident(ctx, Incident{Key: "link:x", Title: "x", State: IncidentOpen, OpenedAt: at})
	if err != nil {
		t.Fatal(err)
	}
	for _, again := range []string{"", AgainWorse, AgainReminder} {
		if _, err := s.AddNotification(ctx, Notification{IncidentID: id, Target: "t", Kind: NotifyProblem, Again: again, Due: at, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Acknowledge(ctx, id, "sam", at); err != nil {
		t.Fatal(err)
	}
	in, err := s.IncidentByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	// The engine saves what it read before somebody pressed the button: that stays.
	old := in
	old.AckedAt, old.AckedBy, old.Told = time.Time{}, "", Told{"link:x": {"a": 2}}
	if err := s.UpdateIncident(ctx, old); err != nil {
		t.Fatal(err)
	}
	if in, err = s.IncidentByID(ctx, id); err != nil || !in.AckedAt.Equal(at) || in.AckedBy != "sam" || in.Told["link:x"]["a"] != 2 {
		t.Errorf("incident = %+v, %v", in, err)
	}
	for _, n := range in.Notifications {
		if want := map[bool]string{true: NotifyCancelled, false: NotifyQueued}[n.Again == AgainReminder]; n.State != want {
			t.Errorf("%q message is %s, want %s", n.Again, n.State, want)
		}
	}
	in.State, in.ResolvedAt = IncidentResolved, at
	if err := s.UpdateIncident(ctx, in); err != nil {
		t.Fatal(err)
	}
	if err := s.Acknowledge(ctx, id, "sam", at); !errors.Is(err, ErrNotFound) {
		t.Errorf("a problem that is over: %v", err)
	}
}
