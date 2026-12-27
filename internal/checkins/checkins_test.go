package checkins

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/backup"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func open(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "t.db"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestACallThatComesFailsAndStaysAway(t *testing.T) {
	ctx, st := context.Background(), open(t)
	now := time.Date(2026, 3, 1, 2, 0, 0, 0, time.UTC)
	var told []string
	w := &Watch{Store: st, Now: func() time.Time { return now }, Publish: func(evs []model.Event) {
		for _, e := range evs {
			told = append(told, string(e.Kind)+": "+e.Summary)
		}
	}}
	step := func(d time.Duration, want ...string) {
		t.Helper()
		now = now.Add(d)
		if err := w.CheckLate(ctx); err != nil {
			t.Fatal(err)
		}
		if strings.Join(told, "\n") != strings.Join(want, "\n") {
			t.Errorf("at %s told %q, want %q", now, told, want)
		}
		told = nil
	}
	state := func(want string) {
		t.Helper()
		list, err := st.CheckIns(ctx)
		if err != nil || len(list) != 1 {
			t.Fatalf("%v %v", list, err)
		}
		if got := backup.CheckInState(&list[0], now); got != want {
			t.Errorf("state %s, want %s", got, want)
		}
	}
	hit := func(code int) {
		t.Helper()
		if err := w.Hit(ctx, "rwc_x", code); err != nil {
			t.Fatal(err)
		}
	}
	id, err := st.CreateCheckIn(ctx, store.CheckInInput{Name: " nightly ", EveryMin: 1440, LateMin: 180}, Hash("rwc_x"), "", now)
	if err != nil {
		t.Fatal(err)
	}
	state(backup.CheckInWaiting)
	step(26 * time.Hour)
	step(2*time.Hour, "backup_missing: No check-in from nightly · it never called")
	step(48 * time.Hour) // told once
	hit(0)
	state(backup.CheckInOK)
	step(26 * time.Hour)
	hit(12)
	state(backup.CheckInFailed)
	step(time.Minute, "backup_failed: Backup failed: nightly said so (exit code 12)")
	hit(12) // tried again at once
	step(time.Minute)
	now = now.Add(24 * time.Hour)
	hit(-1)
	step(time.Minute, "backup_failed: Backup failed: nightly said so")
	step(28*time.Hour, "backup_missing: No check-in from nightly · the last call was 28 h ago")
	state(backup.CheckInLate)
	hit(0)
	state(backup.CheckInOK)

	if err := w.Hit(ctx, "rwc_other", 0); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an unknown link: %v", err)
	}
	if err := st.ReplaceCheckInLink(ctx, id, Hash("rwc_new")); err != nil {
		t.Fatal(err)
	}
	if err := w.Hit(ctx, "rwc_x", 0); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the old link still works: %v", err)
	}
	if err := st.DeleteCheckIn(ctx, id, backup.CheckInKey(id)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []store.CheckInInput{{EveryMin: 60, LateMin: 5}, {Name: "x", EveryMin: 1, LateMin: 5}, {Name: "x", EveryMin: 60}} {
		if _, err := st.CreateCheckIn(ctx, bad, "h", "", now); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestRestoreReminders(t *testing.T) {
	ctx, st := context.Background(), open(t)
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local)
	sys := []backup.System{{Key: "pbs|pbs", Name: "pbs-01"}}
	due := func(days int) string {
		t.Helper()
		tests, err := st.RestoreTests(ctx)
		if err != nil {
			t.Fatal(err)
		}
		evs, err := st.SaveBackupMarks(ctx, Restores(sys, tests, days, now))
		if err != nil {
			t.Fatal(err)
		}
		if len(evs) == 0 {
			return ""
		}
		return evs[0].Summary
	}
	if err := st.ListRestoreSystems(ctx, []string{"pbs|pbs"}, now); err != nil {
		t.Fatal(err)
	}
	if got := due(180); got != "" {
		t.Errorf("just listed: %q", got)
	}
	now = now.AddDate(0, 0, 181)
	if got := due(0); got != "" {
		t.Errorf("reminders are off: %q", got)
	}
	if got := due(180); got != "Try a restore from pbs-01 · never tested" {
		t.Errorf("due: %q", got)
	}
	if got := due(180); got != "" {
		t.Errorf("told twice: %q", got)
	}
	if err := st.SaveRestoreTest(ctx, "pbs|pbs", now.Format(time.DateOnly), " fine ", "me", now); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveRestoreTest(ctx, "pbs|pbs", now.AddDate(0, 0, 1).Format(time.DateOnly), "", "me", now); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("a test in the future: %v", err)
	}
	day := now.Format(time.DateOnly)
	now = now.AddDate(0, 0, 200)
	if got := due(180); got != "Try a restore from pbs-01 · last tested on "+day {
		t.Errorf("due again: %q", got)
	}
}
