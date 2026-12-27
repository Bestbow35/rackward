package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/Bestbow35/rackward/internal/exposure"
)

// What the user said is fine as it is (decision 0141).

func (s *Store) acceptedExposures(ctx context.Context) (map[string]exposure.Accepted, error) {
	out := map[string]exposure.Accepted{}
	err := s.each(ctx, "accepted exposures", `SELECT key, level, target, note, accepted_by, accepted_at FROM exposure_accepted`,
		func(rows *sql.Rows) error {
			var k, at string
			var a exposure.Accepted
			if err := rows.Scan(&k, &a.Level, &a.Target, &a.Note, &a.By, &at); err != nil {
				return err
			}
			a.At = parseTS(at)
			out[k] = a
			return nil
		})
	return out, err
}

// AcceptExposure stores that the exposure key is meant to be there; nil = it isn't any more.
func (s *Store) AcceptExposure(ctx context.Context, key string, a *exposure.Accepted) error {
	var err error
	if a == nil {
		_, err = s.db.ExecContext(ctx, `DELETE FROM exposure_accepted WHERE key = ?`, key)
	} else {
		_, err = s.db.ExecContext(ctx, `INSERT INTO exposure_accepted (key, level, target, note, accepted_by, accepted_at)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (key) DO UPDATE SET level = excluded.level, target = excluded.target,
			note = excluded.note, accepted_by = excluded.accepted_by, accepted_at = excluded.accepted_at`,
			key, a.Level, a.Target, a.Note, a.By, ts(a.At))
	}
	if err != nil {
		return fmt.Errorf("store: accept exposure: %w", err)
	}
	return nil
}

func (s *Store) fineOff(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	err := s.each(ctx, "guests that may be off", `SELECT device_id FROM guest_fine_off`, func(rows *sql.Rows) error {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		out[id] = true
		return nil
	})
	return out, err
}

// SetFineOff says that these guests may be off, or that they may not. All of them or none.
func (s *Store) SetFineOff(ctx context.Context, devices []string, fine bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, id := range devices {
		if fine {
			_, err = tx.ExecContext(ctx, `INSERT INTO guest_fine_off (device_id, created_at) VALUES (?, ?)
				ON CONFLICT (device_id) DO NOTHING`, id, ts(time.Now()))
		} else {
			_, err = tx.ExecContext(ctx, `DELETE FROM guest_fine_off WHERE device_id = ?`, id)
		}
		if err != nil {
			return fmt.Errorf("store: guest %s may be off: %w", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	return nil
}
