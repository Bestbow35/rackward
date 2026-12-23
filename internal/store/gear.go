package store

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// The gear library's own table and the parts saved with a rack item or a
// device's model (decision 0119).

var (
	gearID = regexp.MustCompile(`^((my|nb)/)?[a-z0-9][a-z0-9-]{0,119}$`)
	partID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

// maxParts bounds the parts saved with one device.
const maxParts = 40

func cleanGear(id string, parts map[string]string) error {
	switch {
	case id != "" && !gearID.MatchString(id):
		return fmt.Errorf("%w: gear: not a model's id", ErrInvalid)
	case len(parts) > 0 && id == "":
		return fmt.Errorf("%w: parts need a model", ErrInvalid)
	case len(parts) > maxParts:
		return fmt.Errorf("%w: parts: at most %d", ErrInvalid, maxParts)
	}
	for slot, p := range parts {
		if !partID.MatchString(slot) || p != "" && !partID.MatchString(p) {
			return fmt.Errorf("%w: parts: slot and part ids are lowercase letters, digits and dashes", ErrInvalid)
		}
	}
	return nil
}

func partsText(parts map[string]string) string {
	if len(parts) == 0 {
		return ""
	}
	b, _ := json.Marshal(parts) // strings only, sorted by key
	return string(b)
}

func readParts(s string) map[string]string {
	if s == "" {
		return nil
	}
	var m map[string]string
	if json.Unmarshal([]byte(s), &m) != nil {
		return nil // never keep a rack from opening
	}
	return m
}

// CustomGear is one device the user described; Data is JSON.
type CustomGear struct {
	ID   string
	Data []byte
}

// CustomGearList lists the user's own gear.
func (s *Store) CustomGearList(ctx context.Context) ([]CustomGear, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, data FROM gear_custom ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: own gear: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []CustomGear
	for rows.Next() {
		var g CustomGear
		if err := rows.Scan(&g.ID, &g.Data); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SaveCustomGear adds or changes one.
func (s *Store) SaveCustomGear(ctx context.Context, g CustomGear) error {
	if !strings.HasPrefix(g.ID, "my/") || !gearID.MatchString(g.ID) {
		return fmt.Errorf("%w: gear: not an id for your own gear", ErrInvalid)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO gear_custom (id, data) VALUES (?, ?)
		ON CONFLICT (id) DO UPDATE SET data = excluded.data, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`, g.ID, string(g.Data))
	if err != nil {
		return fmt.Errorf("store: save own gear: %w", err)
	}
	return nil
}

// DeleteCustomGear removes one that nothing uses.
func (s *Store) DeleteCustomGear(ctx context.Context, id string) error {
	var used int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM rack_item WHERE gear = ?1) + (SELECT count(*) FROM faceplate_override WHERE model = ?1)`, id).Scan(&used); err != nil {
		return fmt.Errorf("store: own gear in use: %w", err)
	}
	if used > 0 {
		if used == 1 {
			return fmt.Errorf("%w: one of your devices is this model; give it another one first", ErrConflict)
		}
		return fmt.Errorf("%w: %d of your devices are this model; give them another one first", ErrConflict, used)
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM gear_custom WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: remove own gear: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
