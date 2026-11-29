package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
)

// Position is a device's place on the topology map.
type Position struct {
	DeviceID string  `json:"device_id"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
}

// Layout returns every saved map position, keyed by device ID.
func (s *Store) Layout(ctx context.Context) (map[string]Position, error) {
	out := map[string]Position{}
	err := s.each(ctx, "layout", `SELECT device_id, x, y FROM layout`, func(rows *sql.Rows) error {
		var p Position
		if err := rows.Scan(&p.DeviceID, &p.X, &p.Y); err != nil {
			return err
		}
		out[p.DeviceID] = p
		return nil
	})
	return out, err
}

// SaveLayout upserts map positions in one transaction. Positions of devices
// that don't exist are skipped and returned, so a stale browser can't fail
// the whole save.
func (s *Store) SaveLayout(ctx context.Context, ps []Position) (skipped []string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, p := range ps {
		if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) {
			return nil, fmt.Errorf("store: layout %s: position must be finite", p.DeviceID)
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO layout (device_id, x, y)
			SELECT id, ?, ? FROM device WHERE id = ?
			ON CONFLICT (device_id) DO UPDATE SET x = excluded.x, y = excluded.y,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`, p.X, p.Y, p.DeviceID)
		if err != nil {
			return nil, fmt.Errorf("store: layout %s: %w", p.DeviceID, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			skipped = append(skipped, p.DeviceID)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit: %w", err)
	}
	return skipped, nil
}
