package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Check-ins and restore tests (decision 0157). A link's secret is never
// stored, only its SHA-256, like an API token's.

// Limits of a check-in.
const (
	MaxCheckIns     = 200
	MinCheckInEvery = 5             // minutes
	MaxCheckInEvery = 400 * 24 * 60 // a yearly job, with room
	maxCheckInLate  = 60 * 24 * 60
	maxNote         = 500
)

// CheckInInput is what the user sets.
type CheckInInput struct {
	Name     string `json:"name"`
	DeviceID string `json:"device_id"`
	EveryMin int    `json:"every_min"`
	LateMin  int    `json:"late_min"`
}

func (in *CheckInInput) check() error {
	in.Name, in.DeviceID = strings.TrimSpace(in.Name), strings.TrimSpace(in.DeviceID)
	switch {
	case in.Name == "":
		return fmt.Errorf("%w: give it a name", ErrInvalid)
	case len([]rune(in.Name)) > 64:
		return fmt.Errorf("%w: the name is too long (64 characters)", ErrInvalid)
	case in.EveryMin < MinCheckInEvery || in.EveryMin > MaxCheckInEvery:
		return fmt.Errorf("%w: it can run every 5 minutes at most and every 400 days at least", ErrInvalid)
	case in.LateMin < 1 || in.LateMin > maxCheckInLate:
		return fmt.Errorf("%w: \"late\" is between 1 minute and 60 days", ErrInvalid)
	}
	return nil
}

const checkInCols = `id, name, device_id, every_min, late_min, created_at, last_at, last_ok, last_status, last_code, told_due, told_failed`

func scanCheckIn(sc interface{ Scan(...any) error }) (model.CheckIn, error) {
	var c model.CheckIn
	var created string
	var dev, at, ok, told sql.NullString
	if err := sc.Scan(&c.ID, &c.Name, &dev, &c.EveryMin, &c.LateMin, &created, &at, &ok, &c.LastStatus, &c.LastCode, &c.ToldDue, &told); err != nil {
		return c, err
	}
	c.DeviceID, c.Created = dev.String, parseTS(created)
	c.LastAt, c.LastOK, c.ToldFailed = parseTSPtr(at), parseTSPtr(ok), parseTSPtr(told)
	return c, nil
}

// CheckIns lists them by name.
func (s *Store) CheckIns(ctx context.Context) ([]model.CheckIn, error) {
	var out []model.CheckIn
	err := s.each(ctx, "check-ins", `SELECT `+checkInCols+` FROM backup_checkin ORDER BY name COLLATE NOCASE, id`, func(rows *sql.Rows) error {
		c, err := scanCheckIn(rows)
		out = append(out, c)
		return err
	})
	return out, err
}

// CreateCheckIn adds one by the SHA-256 (hex) of its link's secret.
func (s *Store) CreateCheckIn(ctx context.Context, in CheckInInput, hash, by string, now time.Time) (int64, error) {
	if err := in.check(); err != nil {
		return 0, err
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM backup_checkin`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: check-in: %w", err)
	}
	if n >= MaxCheckIns {
		return 0, fmt.Errorf("%w: there are %d check-ins already", ErrConflict, n)
	}
	r, err := s.db.ExecContext(ctx, `INSERT INTO backup_checkin (name, device_id, every_min, late_min, hash, created_at, created_by) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		in.Name, deviceArg(in.DeviceID), in.EveryMin, in.LateMin, hash, ts(now), by)
	if err != nil {
		return 0, fmt.Errorf("store: check-in: %w", err)
	}
	return r.LastInsertId()
}

func one(r sql.Result, err error, what string) error {
	if err != nil {
		return fmt.Errorf("store: %s: %w", what, err)
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateCheckIn changes what the user set.
func (s *Store) UpdateCheckIn(ctx context.Context, id int64, in CheckInInput) error {
	if err := in.check(); err != nil {
		return err
	}
	r, err := s.db.ExecContext(ctx, `UPDATE backup_checkin SET name = ?, device_id = ?, every_min = ?, late_min = ? WHERE id = ?`,
		in.Name, deviceArg(in.DeviceID), in.EveryMin, in.LateMin, id)
	return one(r, err, "change check-in")
}

// ReplaceCheckInLink gives it a new secret: the old link stops working.
func (s *Store) ReplaceCheckInLink(ctx context.Context, id int64, hash string) error {
	r, err := s.db.ExecContext(ctx, `UPDATE backup_checkin SET hash = ? WHERE id = ?`, hash, id)
	return one(r, err, "new check-in link")
}

// DeleteCheckIn removes it; key is its restore test's.
func (s *Store) DeleteCheckIn(ctx context.Context, id int64, key string) error {
	r, err := s.db.ExecContext(ctx, `DELETE FROM backup_checkin WHERE id = ?`, id)
	if err := one(r, err, "remove check-in"); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM restore_test WHERE key = ?`, key)
	return err
}

// RecordCheckIn notes a call by its link's hash. ErrNotFound for a link that
// doesn't exist. tell gets the check-in as it was and says which event the
// call makes, or nil; both are saved together.
func (s *Store) RecordCheckIn(ctx context.Context, hash, status string, code int, now time.Time, tell func(was model.CheckIn) *model.Event) ([]model.Event, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: check-in: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	was, err := scanCheckIn(tx.QueryRowContext(ctx, `SELECT `+checkInCols+` FROM backup_checkin WHERE hash = ?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("store: check-in: %w", err)
	}
	okAt, told := was.LastOK, was.ToldFailed
	if status == model.BackupOK {
		okAt, told = &now, nil
	}
	var evs []model.Event
	if e := tell(was); e != nil {
		evs, told = append(evs, *e), &now
	}
	if _, err := tx.ExecContext(ctx, `UPDATE backup_checkin SET last_at = ?, last_ok = ?, last_status = ?, last_code = ?, told_failed = ?, told_due = '' WHERE id = ?`,
		ts(now), tsPtr(okAt), status, code, tsPtr(told), was.ID); err != nil {
		return nil, fmt.Errorf("store: check-in: %w", err)
	}
	if len(evs) > 0 {
		if evs, err = insertEvents(ctx, tx, evs); err != nil {
			return nil, err
		}
	}
	return evs, tx.Commit()
}

// BackupMark is one reminder to send: a missing call (CheckIn and the due
// time it was missed at) or a restore test (Key and the day it counts from).
type BackupMark struct {
	CheckIn int64
	Key     string
	For     string
	Event   model.Event
}

// SaveBackupMarks marks each as told and stores its event, in one
// transaction. One that was told already, or is gone, is skipped.
func (s *Store) SaveBackupMarks(ctx context.Context, marks []BackupMark) ([]model.Event, error) {
	if len(marks) == 0 {
		return nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: backup reminders: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var evs []model.Event
	for _, m := range marks {
		q, id := `UPDATE restore_test SET told_for = ? WHERE key = ? AND told_for != ?`, any(m.Key)
		if m.CheckIn != 0 {
			q, id = `UPDATE backup_checkin SET told_due = ? WHERE id = ? AND told_due != ?`, m.CheckIn
		}
		r, err := tx.ExecContext(ctx, q, m.For, id, m.For)
		if err != nil {
			return nil, fmt.Errorf("store: backup reminder: %w", err)
		}
		if n, _ := r.RowsAffected(); n == 1 {
			evs = append(evs, m.Event)
		}
	}
	out, err := insertEvents(ctx, tx, evs)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

// RestoreTests are the systems' restore tests, by key.
func (s *Store) RestoreTests(ctx context.Context) (map[string]model.RestoreTest, error) {
	out := map[string]model.RestoreTest{}
	err := s.each(ctx, "restore tests", `SELECT key, since, tested, note, tested_by, told_for FROM restore_test`, func(rows *sql.Rows) error {
		var t model.RestoreTest
		var since string
		if err := rows.Scan(&t.Key, &since, &t.Tested, &t.Note, &t.By, &t.ToldFor); err != nil {
			return err
		}
		t.Since = parseTS(since)
		out[t.Key] = t
		return nil
	})
	return out, err
}

// ListRestoreSystems starts the clock of systems seen for the first time.
func (s *Store) ListRestoreSystems(ctx context.Context, keys []string, now time.Time) error {
	for _, k := range keys {
		if _, err := s.db.ExecContext(ctx, `INSERT INTO restore_test (key, since) VALUES (?, ?) ON CONFLICT DO NOTHING`, k, ts(now)); err != nil {
			return fmt.Errorf("store: restore tests: %w", err)
		}
	}
	return nil
}

// SaveRestoreTest writes down a test: the day ("" = never after all) and a note.
func (s *Store) SaveRestoreTest(ctx context.Context, key, tested, note, by string, now time.Time) error {
	note = strings.TrimSpace(note)
	switch {
	case !ValidDate(tested):
		return fmt.Errorf("%w: not a date", ErrInvalid)
	case tested > now.Local().Format(time.DateOnly):
		return fmt.Errorf("%w: that day is still to come", ErrInvalid)
	case len([]rune(note)) > maxNote:
		return fmt.Errorf("%w: the note is too long (%d characters)", ErrInvalid, maxNote)
	}
	if tested == "" {
		by = ""
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO restore_test (key, since, tested, note, tested_by) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET tested = excluded.tested, note = excluded.note, tested_by = excluded.tested_by`, key, ts(now), tested, note, by)
	if err != nil {
		return fmt.Errorf("store: restore test: %w", err)
	}
	return nil
}
