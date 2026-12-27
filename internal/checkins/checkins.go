// Package checkins runs the check-in links and the restore-test reminders
// (decision 0157): it notes a script's call, tells when one failed or didn't
// come, and when a restore should be tested again. What is late is
// internal/backup's to say.
package checkins

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/Bestbow35/rackward/internal/backup"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// SettingRestoreDays is the setting with the days between restore tests; "0"
// = no reminders.
const SettingRestoreDays = "backups.restore_test_days"

// MaxRestoreDays is the longest reminder.
const MaxRestoreDays = 1095

// settle: after a start, a call that came while Rackward was off gets time to
// be tried again (curl --retry) before it is called missing.
const settle = 10 * time.Minute

// Store is what the watch reads and writes.
type Store interface {
	CheckIns(ctx context.Context) ([]model.CheckIn, error)
	RecordCheckIn(ctx context.Context, hash, status string, code int, now time.Time, tell func(was model.CheckIn) *model.Event) ([]model.Event, error)
	SaveBackupMarks(ctx context.Context, marks []store.BackupMark) ([]model.Event, error)
	RestoreTests(ctx context.Context) (map[string]model.RestoreTest, error)
	ListRestoreSystems(ctx context.Context, keys []string, now time.Time) error
	Setting(ctx context.Context, key string) (string, bool, error)
	LoadState(ctx context.Context) (*diff.State, error)
}

// Watch looks for missing calls every minute and for restore tests every hour.
type Watch struct {
	Store   Store
	Publish func([]model.Event) // the saved events: live stream, alerts, log
	Log     *slog.Logger
	Now     func() time.Time
}

func (w *Watch) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

func (w *Watch) publish(evs []model.Event) {
	if len(evs) > 0 && w.Publish != nil {
		w.Publish(evs)
	}
}

// Hash is what is stored of a link's secret.
func Hash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

// Subject names a check-in in events.
func Subject(id int64) string { return diff.BackupSubject("checkin/" + strconv.FormatInt(id, 10)) }

// Hit notes a call. code is the script's exit code: 0 = it went well.
func (w *Watch) Hit(ctx context.Context, secret string, code int) error {
	now := w.now()
	status := model.BackupOK
	if code != 0 {
		status = model.BackupFailed
	}
	evs, err := w.Store.RecordCheckIn(ctx, Hash(secret), status, code, now, func(was model.CheckIn) *model.Event {
		if status == model.BackupOK {
			return nil
		}
		// One that fails again and again is told once per run, but a script that tries every few minutes is not told each time.
		again := time.Duration(was.EveryMin) * time.Minute / 2
		if was.LastStatus == model.BackupFailed && was.ToldFailed != nil && now.Sub(*was.ToldFailed) < again {
			return nil
		}
		s := "Backup failed: " + was.Name + " said so"
		if code > 0 {
			s += " (exit code " + strconv.Itoa(code) + ")"
		}
		return &model.Event{TS: now, Kind: model.EventBackupFailed, DeviceID: was.DeviceID, Subject: Subject(was.ID), Summary: s,
			After: map[string]any{"checkin": was.Name, "exit_code": code}}
	})
	if err != nil {
		return err
	}
	w.publish(evs)
	return nil
}

// Late are the missing calls to tell now.
func Late(list []model.CheckIn, now time.Time) []store.BackupMark {
	var out []store.BackupMark
	for i := range list {
		c := &list[i]
		due := backup.CheckInDue(c)
		mark := due.UTC().Format(time.RFC3339)
		if backup.CheckInState(c, now) != backup.CheckInLate || c.ToldDue == mark {
			continue
		}
		why := "it never called"
		if c.LastAt != nil {
			why = "the last call was " + backup.Age(now.Sub(*c.LastAt)) + " ago"
		}
		out = append(out, store.BackupMark{CheckIn: c.ID, For: mark, Event: model.Event{TS: now, Kind: model.EventBackupMissing, DeviceID: c.DeviceID,
			Subject: Subject(c.ID), Summary: "No check-in from " + c.Name + " · " + why,
			After: map[string]any{"checkin": c.Name, "due": mark}}})
	}
	return out
}

// Days reads the setting.
func Days(v string, ok bool) int {
	n, err := strconv.Atoi(v)
	if !ok || err != nil || n < 0 || n > MaxRestoreDays {
		return backup.DefaultRestoreDays
	}
	return n
}

// Restores are the restore tests to remind of now.
func Restores(systems []backup.System, tests map[string]model.RestoreTest, days int, now time.Time) []store.BackupMark {
	var out []store.BackupMark
	for _, s := range systems {
		t, ok := tests[s.Key]
		if !ok {
			continue
		}
		due, on := backup.RestoreDue(t, days)
		from := backup.RestoreFrom(t)
		if !on || now.Before(due) || t.ToldFor == from {
			continue
		}
		why := "never tested"
		if t.Tested != "" {
			why = "last tested on " + t.Tested
		}
		out = append(out, store.BackupMark{Key: s.Key, For: from, Event: model.Event{TS: now, Kind: model.EventRestoreTestDue, DeviceID: s.DeviceID,
			Subject: "restore-test:" + s.Key, Summary: "Try a restore from " + cmp.Or(s.Name, s.Key) + " · " + why,
			After: map[string]any{"system": s.Name, "last_tested": t.Tested}}})
	}
	return out
}

// CheckLate tells missing calls.
func (w *Watch) CheckLate(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	list, err := w.Store.CheckIns(ctx)
	if err != nil {
		return err
	}
	evs, err := w.Store.SaveBackupMarks(ctx, Late(list, w.now()))
	if err != nil {
		return fmt.Errorf("check-ins: %w", err)
	}
	w.publish(evs)
	return nil
}

// CheckRestores starts the clock of new systems and reminds of due tests.
func (w *Watch) CheckRestores(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	v, ok, err := w.Store.Setting(ctx, SettingRestoreDays)
	if err != nil {
		return err
	}
	st, err := w.Store.LoadState(ctx)
	if err != nil {
		return err
	}
	now := w.now()
	names := map[string]string{}
	for i := range st.Devices {
		names[st.Devices[i].ID] = cmp.Or(st.Devices[i].Name, st.Devices[i].Hostname, st.Devices[i].MgmtIP)
	}
	systems := backup.Systems(st.Backups, st.CheckIns, func(id string) string { return names[id] })
	keys := make([]string, 0, len(systems))
	for _, s := range systems {
		keys = append(keys, s.Key)
	}
	if err := w.Store.ListRestoreSystems(ctx, keys, now); err != nil {
		return err
	}
	tests, err := w.Store.RestoreTests(ctx)
	if err != nil {
		return err
	}
	evs, err := w.Store.SaveBackupMarks(ctx, Restores(systems, tests, Days(v, ok), now))
	if err != nil {
		return err
	}
	w.publish(evs)
	return nil
}

// Run watches until ctx ends.
func (w *Watch) Run(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(settle):
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	warn := func(what string, err error) {
		if err != nil && ctx.Err() == nil && w.Log != nil {
			w.Log.Warn(what, "err", err)
		}
	}
	for n := 0; ; n++ {
		warn("backups: missing check-ins", w.CheckLate(ctx))
		if n%60 == 0 {
			warn("backups: restore tests", w.CheckRestores(ctx))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}
