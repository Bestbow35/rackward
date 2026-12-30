package store

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MapZone groups devices by their stable IDs. Members are the direct children,
// even when a filter currently hides them.
type MapZone struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Parent  string   `json:"parent,omitempty"`
	Color   string   `json:"color"`
	X       int      `json:"x"`
	Y       int      `json:"y"`
	W       int      `json:"w"`
	H       int      `json:"h"`
	Locked  bool     `json:"locked"`
	Members []string `json:"members"`
}

const mainMap = "main"

var zoneID = regexp.MustCompile(`^[a-zA-Z0-9_:-]{1,64}$`)

func checkZones(zones []MapZone) error {
	if len(zones) > 512 {
		return fmt.Errorf("too many zones")
	}
	parents := map[string]string{}
	assigned := map[string]bool{}
	const limit = 1_000_000
	for _, z := range zones {
		if _, seen := parents[z.ID]; seen || !zoneID.MatchString(z.ID) {
			return fmt.Errorf("invalid or duplicate zone ID")
		}
		parents[z.ID] = z.Parent
		if strings.TrimSpace(z.Name) == "" || utf8.RuneCountInString(z.Name) > 64 || strings.IndexFunc(z.Name, unicode.IsControl) >= 0 {
			return fmt.Errorf("zone name must be 1 to 64 characters")
		}
		switch z.Color {
		case "blue", "teal", "amber", "purple", "rose", "slate":
		default:
			return fmt.Errorf("invalid zone color")
		}
		if z.X < -limit || z.X > limit || z.Y < -limit || z.Y > limit || z.W < 200 || z.W > limit || z.H < 96 || z.H > limit {
			return fmt.Errorf("invalid zone size or position")
		}
		for _, id := range z.Members {
			if id == "" || assigned[id] {
				return fmt.Errorf("invalid or duplicate zone member")
			}
			assigned[id] = true
			if len(assigned) > 5000 {
				return fmt.Errorf("too many zone members")
			}
		}
	}
	// The order on the canvas is independent of the order of parents.
	for _, parent := range parents {
		for depth := 1; parent != ""; depth++ {
			next, ok := parents[parent]
			if !ok || depth >= len(zones) {
				return fmt.Errorf("missing or circular zone parent")
			}
			parent = next
		}
	}
	return nil
}

// MapZones reads the whole tree in one query, including empty zones.
func (s *Store) MapZones(ctx context.Context) ([]MapZone, error) {
	var out []MapZone
	err := s.each(ctx, "map zones", `SELECT z.id, z.name, COALESCE(z.parent_id, ''), z.color,
		z.x, z.y, z.w, z.h, z.locked, COALESCE(m.device_id, '')
		FROM map_zone z LEFT JOIN map_zone_member m ON m.view_id = z.view_id AND m.zone_id = z.id
		WHERE z.view_id = ? ORDER BY z.position, m.device_id`, func(rows *sql.Rows) error {
		var z MapZone
		var member string
		if err := rows.Scan(&z.ID, &z.Name, &z.Parent, &z.Color, &z.X, &z.Y, &z.W, &z.H, &z.Locked, &member); err != nil {
			return err
		}
		if len(out) == 0 || out[len(out)-1].ID != z.ID {
			z.Members = []string{}
			out = append(out, z)
		}
		if member != "" {
			last := &out[len(out)-1]
			last.Members = append(last.Members, member)
		}
		return nil
	}, mainMap)
	return out, err
}

// replaceZones writes one view, skipping stale devices just like positions.
func replaceZones(ctx context.Context, tx *sql.Tx, zones []MapZone) error {
	if err := checkZones(zones); err != nil {
		return fmt.Errorf("store: map zones: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM map_zone WHERE view_id = ?`, mainMap); err != nil {
		return fmt.Errorf("store: clear map zones: %w", err)
	}
	for i, z := range zones {
		if _, err := tx.ExecContext(ctx, `INSERT INTO map_zone
			(view_id, id, parent_id, position, name, color, x, y, w, h, locked)
			VALUES (?, ?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?)`,
			mainMap, z.ID, z.Parent, i, strings.TrimSpace(z.Name), z.Color, z.X, z.Y, z.W, z.H, z.Locked); err != nil {
			return fmt.Errorf("store: map zone: %w", err)
		}
		for _, id := range z.Members {
			if _, err := tx.ExecContext(ctx, `INSERT INTO map_zone_member (view_id, zone_id, device_id)
				SELECT ?, ?, id FROM device WHERE id = ?`, mainMap, z.ID, id); err != nil {
				return fmt.Errorf("store: map zone member: %w", err)
			}
		}
	}
	return nil
}
