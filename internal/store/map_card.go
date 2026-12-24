package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
)

// MapCard is how a device's card looks on the map (decision 0123).
type MapCard struct {
	DeviceID string `json:"device_id,omitempty"`
	// W and H are its size in map pixels; 0 = as wide as usual, as tall as what it lists.
	W int `json:"w,omitempty"`
	H int `json:"h,omitempty"`
	// Look says what is folded away or listed in full (CardWords).
	Look []string `json:"look,omitempty"`
}

// CardWords are what Look can hold: every running thing listed, and the parts folded away.
var CardWords = []string{"all", "no-running", "no-pools", "no-drives"}

// The sizes a card can have: no narrower than the usual one, which the map's layout counts on.
const (
	minCardW, maxCardW = 230, 1000
	minCardH, maxCardH = 100, 4000
)

func (c *MapCard) check() error {
	if c.W != 0 && (c.W < minCardW || c.W > maxCardW) {
		return fmt.Errorf("w must be %d to %d", minCardW, maxCardW)
	}
	if c.H != 0 && (c.H < minCardH || c.H > maxCardH) {
		return fmt.Errorf("h must be %d to %d", minCardH, maxCardH)
	}
	for i, w := range c.Look {
		if !slices.Contains(CardWords, w) || slices.Contains(c.Look[:i], w) {
			return fmt.Errorf("look: each of %s at most once", strings.Join(CardWords, ", "))
		}
	}
	return nil
}

// MapCards returns every card that doesn't look as usual, keyed by device ID.
func (s *Store) MapCards(ctx context.Context) (map[string]MapCard, error) {
	out := map[string]MapCard{}
	err := s.each(ctx, "map cards", `SELECT device_id, COALESCE(w, 0), COALESCE(h, 0), look FROM map_card`, func(rows *sql.Rows) error {
		var c MapCard
		var look string
		if err := rows.Scan(&c.DeviceID, &c.W, &c.H, &look); err != nil {
			return err
		}
		c.Look = strings.Fields(look)
		out[c.DeviceID] = c
		return nil
	})
	return out, err
}

// SaveMapCards stores how these cards look, in one transaction; one without a size or a word looks as usual again.
// Cards of devices that don't exist are skipped, as in SaveLayout.
func (s *Store) SaveMapCards(ctx context.Context, cs []MapCard) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, c := range cs {
		if err := c.check(); err != nil {
			return fmt.Errorf("store: map card %s: %w", c.DeviceID, err)
		}
		if c.W == 0 && c.H == 0 && len(c.Look) == 0 {
			_, err = tx.ExecContext(ctx, `DELETE FROM map_card WHERE device_id = ?`, c.DeviceID)
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO map_card (device_id, w, h, look)
				SELECT id, NULLIF(?, 0), NULLIF(?, 0), ? FROM device WHERE id = ?
				ON CONFLICT (device_id) DO UPDATE SET w = excluded.w, h = excluded.h, look = excluded.look,
				updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`, c.W, c.H, strings.Join(c.Look, " "), c.DeviceID)
		}
		if err != nil {
			return fmt.Errorf("store: map card %s: %w", c.DeviceID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	return nil
}
