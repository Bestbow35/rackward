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
	// Anchor is the access point a Wi-Fi device was on when it was pinned here, or the zone
	// a client that follows its switch was given this place in ("" = none).
	Anchor string `json:"anchor,omitempty"`
}

// Layout returns every saved map position, keyed by device ID.
func (s *Store) Layout(ctx context.Context) (map[string]Position, error) {
	out := map[string]Position{}
	err := s.each(ctx, "layout", `SELECT device_id, x, y, COALESCE(anchor_id, '') FROM layout`, func(rows *sql.Rows) error {
		var p Position
		if err := rows.Scan(&p.DeviceID, &p.X, &p.Y, &p.Anchor); err != nil {
			return err
		}
		out[p.DeviceID] = p
		return nil
	})
	return out, err
}

// LayoutEdit is one map edit. A nil Zones leaves the tree alone, an empty
// slice removes every zone. NoZone works the same way. Pinned Wi-Fi clients
// follow an AP moved with a zone.
type LayoutEdit struct {
	Positions []Position `json:"positions"`
	Clear     []string   `json:"clear"`
	Cards     []MapCard  `json:"cards"`
	Zones     []MapZone  `json:"zones"`
	NoZone    []string   `json:"no_zone"`
}

// EditLayout keeps the frames and the devices moved with them in the same
// transaction. Positions of devices that no longer exist are skipped.
func (s *Store) EditLayout(ctx context.Context, edit LayoutEdit) ([]string, error) {
	var skipped []string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		for _, id := range edit.Clear {
			if _, err := tx.ExecContext(ctx, `DELETE FROM layout WHERE device_id = ?`, id); err != nil {
				return fmt.Errorf("store: clear layout %s: %w", id, err)
			}
		}
		if err := saveMapCards(ctx, tx, edit.Cards); err != nil {
			return err
		}
		var err error
		skipped, err = savePositions(ctx, tx, edit.Positions, edit.Zones != nil)
		if err != nil {
			return err
		}
		if edit.Zones != nil {
			if err := replaceZones(ctx, tx, edit.Zones); err != nil {
				return err
			}
		}
		if edit.NoZone != nil {
			return replaceNoZone(ctx, tx, edit.NoZone)
		}
		return nil
	})
	return skipped, err
}

// SaveLayout upserts only map positions.
func (s *Store) SaveLayout(ctx context.Context, ps []Position) ([]string, error) {
	return s.EditLayout(ctx, LayoutEdit{Positions: ps})
}

func savePositions(ctx context.Context, tx *sql.Tx, ps []Position, withZones bool) ([]string, error) {
	var skipped []string
	for _, p := range ps {
		if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0) {
			return nil, fmt.Errorf("store: layout %s: position must be finite", p.DeviceID)
		}
		if withZones {
			// Pinned clients can be hidden. Move them before overwriting
			// the access point's saved position. A first pin has no delta.
			if _, err := tx.ExecContext(ctx, `UPDATE layout AS pin
				SET x = pin.x + (?1 - ap.x), y = pin.y + (?2 - ap.y),
					updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
				FROM layout AS ap WHERE ap.device_id = ?3 AND pin.anchor_id = ap.device_id
					AND (ap.x != ?1 OR ap.y != ?2)`, p.X, p.Y, p.DeviceID); err != nil {
				return nil, fmt.Errorf("store: move Wi-Fi pins for %s: %w", p.DeviceID, err)
			}
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO layout (device_id, x, y, anchor_id)
			SELECT id, ?, ?, NULLIF(?, '') FROM device WHERE id = ?
			ON CONFLICT (device_id) DO UPDATE SET x = excluded.x, y = excluded.y, anchor_id = excluded.anchor_id,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`, p.X, p.Y, p.Anchor, p.DeviceID)
		if err != nil {
			return nil, fmt.Errorf("store: layout %s: %w", p.DeviceID, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			skipped = append(skipped, p.DeviceID)
		}
	}
	return skipped, nil
}

// ClearLayout forgets the saved positions of these devices, so the map places them again.
func (s *Store) ClearLayout(ctx context.Context, ids []string) error {
	_, err := s.EditLayout(ctx, LayoutEdit{Clear: ids})
	return err
}
