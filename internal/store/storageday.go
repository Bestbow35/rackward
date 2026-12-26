package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// saveStorageDays keeps how full everything is today (decision 0133): the last
// reading of a day wins. What a source remembers of earlier days fills the days
// nothing was read here.
func saveStorageDays(ctx context.Context, tx *sql.Tx, next *diff.State, known map[string]bool) error {
	const insert = `INSERT INTO storage_day (device_id, kind, name, day, used_pct, used, total) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (device_id, kind, name, day) DO `
	put := func(d model.StorageDay, conflict string) error {
		if !known[d.DeviceID] {
			return nil
		}
		var used, total any
		if d.Total > 0 {
			used, total = d.Used, d.Total
		}
		if _, err := tx.ExecContext(ctx, insert+conflict, d.DeviceID, string(d.Kind), d.Name, d.Day.UTC().Format(time.DateOnly), d.UsedPct,
			used, total); err != nil {
			return fmt.Errorf("store: storage day %s: %w", d.Key(), err)
		}
		return nil
	}
	for i := range next.Health {
		h := &next.Health[i]
		if d, ok := h.StorageDay(h.ReadAt); ok {
			if err := put(d, `UPDATE SET used_pct = excluded.used_pct, used = excluded.used, total = excluded.total
				WHERE used_pct IS NOT excluded.used_pct OR used IS NOT excluded.used OR total IS NOT excluded.total`); err != nil {
				return err
			}
		}
	}
	for _, d := range next.StorageDays {
		if err := put(d, `NOTHING`); err != nil {
			return err
		}
	}
	return nil
}

// StorageDays are the fill levels since that day, by StorageDay.Key.
func (s *Store) StorageDays(ctx context.Context, since time.Time) (map[string][]model.StorageDay, error) {
	out := map[string][]model.StorageDay{}
	rows, err := s.db.QueryContext(ctx, `SELECT device_id, kind, name, day, used_pct, COALESCE(used, 0), COALESCE(total, 0)
		FROM storage_day WHERE day >= ? ORDER BY day`, since.UTC().Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("store: storage days: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var d model.StorageDay
		var kind, day string
		if err := rows.Scan(&d.DeviceID, &kind, &d.Name, &day, &d.UsedPct, &d.Used, &d.Total); err != nil {
			return nil, fmt.Errorf("store: storage days: %w", err)
		}
		d.Kind = model.HealthKind(kind)
		if d.Day, err = time.Parse(time.DateOnly, day); err != nil {
			return nil, fmt.Errorf("store: storage day %q: %w", day, err)
		}
		out[d.Key()] = append(out[d.Key()], d)
	}
	return out, rows.Err()
}

func (s *Store) pruneStorageDays(ctx context.Context, before time.Time) (int64, error) {
	r, err := s.db.ExecContext(ctx, `DELETE FROM storage_day WHERE day < ?`, before.UTC().Format(time.DateOnly))
	if err != nil {
		return 0, fmt.Errorf("store: prune storage days: %w", err)
	}
	return r.RowsAffected()
}
