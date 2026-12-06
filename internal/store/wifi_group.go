package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
)

// WiFiGroup is an access point's Wi-Fi group on the map (decision 0059): its
// Wi-Fi devices are set out in this grid, sorted by name, wherever they come
// from. Out are the devices taken out of it by hand.
type WiFiGroup struct {
	APID  string   `json:"ap_id"`
	By    string   `json:"by"` // rows | columns
	Count int      `json:"count"`
	GapX  int      `json:"gap_x"`
	GapY  int      `json:"gap_y"`
	DX    float64  `json:"dx"` // the grid's top-left corner, relative to the access point
	DY    float64  `json:"dy"`
	Out   []string `json:"out"`
}

// The limits of the map's Line up settings (web/src/layout.ts).
const (
	groupMaxCount = 99
	groupMaxGap   = 200
)

// WiFiGroups returns every access point's Wi-Fi group, with the devices taken out of it.
func (s *Store) WiFiGroups(ctx context.Context) ([]WiFiGroup, error) {
	var out []WiFiGroup
	at := map[string]int{}
	err := s.each(ctx, "wifi group", `SELECT ap_id, by, count, gap_x, gap_y, dx, dy FROM wifi_group ORDER BY ap_id`,
		func(rows *sql.Rows) error {
			g := WiFiGroup{Out: []string{}}
			if err := rows.Scan(&g.APID, &g.By, &g.Count, &g.GapX, &g.GapY, &g.DX, &g.DY); err != nil {
				return err
			}
			at[g.APID] = len(out)
			out = append(out, g)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "wifi group out", `SELECT ap_id, device_id FROM wifi_group_out ORDER BY ap_id, device_id`,
		func(rows *sql.Rows) error {
			var ap, dev string
			if err := rows.Scan(&ap, &dev); err != nil {
				return err
			}
			if i, ok := at[ap]; ok {
				out[i].Out = append(out[i].Out, dev)
			}
			return nil
		})
	return out, err
}

// SaveWiFiGroup creates or changes an access point's Wi-Fi group and, in the
// same transaction, forgets the saved places of unpin (its Wi-Fi devices, which
// the group sets out from now on). The devices taken out of it stay out.
func (s *Store) SaveWiFiGroup(ctx context.Context, g WiFiGroup, unpin []string) error {
	switch {
	case g.By != "rows" && g.By != "columns":
		return fmt.Errorf("store: Wi-Fi group %s: by must be rows or columns", g.APID)
	case g.Count < 1 || g.Count > groupMaxCount:
		return fmt.Errorf("store: Wi-Fi group %s: count must be 1–%d", g.APID, groupMaxCount)
	case g.GapX < 0 || g.GapX > groupMaxGap || g.GapY < 0 || g.GapY > groupMaxGap:
		return fmt.Errorf("store: Wi-Fi group %s: gaps must be 0–%d", g.APID, groupMaxGap)
	case math.IsNaN(g.DX) || math.IsNaN(g.DY) || math.IsInf(g.DX, 0) || math.IsInf(g.DY, 0):
		return fmt.Errorf("store: Wi-Fi group %s: offset must be finite", g.APID)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `INSERT INTO wifi_group (ap_id, by, count, gap_x, gap_y, dx, dy)
		SELECT id, ?, ?, ?, ?, ?, ? FROM device WHERE id = ?
		ON CONFLICT (ap_id) DO UPDATE SET by = excluded.by, count = excluded.count, gap_x = excluded.gap_x,
		gap_y = excluded.gap_y, dx = excluded.dx, dy = excluded.dy, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`,
		g.By, g.Count, g.GapX, g.GapY, g.DX, g.DY, g.APID)
	if err != nil {
		return fmt.Errorf("store: Wi-Fi group %s: %w", g.APID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("store: Wi-Fi group %s: no such device", g.APID)
	}
	for _, id := range unpin {
		if _, err := tx.ExecContext(ctx, `DELETE FROM layout WHERE device_id = ?`, id); err != nil {
			return fmt.Errorf("store: Wi-Fi group %s: unpin %s: %w", g.APID, id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	return nil
}

// DeleteWiFiGroup removes an access point's Wi-Fi group, and with it the list
// of devices taken out. Removing one that isn't there is not an error.
func (s *Store) DeleteWiFiGroup(ctx context.Context, apID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM wifi_group WHERE ap_id = ?`, apID); err != nil {
		return fmt.Errorf("store: delete Wi-Fi group %s: %w", apID, err)
	}
	return nil
}

// SetWiFiGroupOut takes a device out of an access point's Wi-Fi group (out) or
// adds it back. Adding back a device that was out forgets its saved place in the
// same transaction, so the group sets it out again; one that wasn't out is left
// as it is. Taking out needs the Wi-Fi group and the device to exist.
func (s *Store) SetWiFiGroupOut(ctx context.Context, apID, deviceID string, out bool) error {
	if !out {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("store: begin: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		res, err := tx.ExecContext(ctx, `DELETE FROM wifi_group_out WHERE ap_id = ? AND device_id = ?`, apID, deviceID)
		if err != nil {
			return fmt.Errorf("store: Wi-Fi group %s: add back %s: %w", apID, deviceID, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil // it wasn't out of this group: its place stays
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM layout WHERE device_id = ?`, deviceID); err != nil {
			return fmt.Errorf("store: Wi-Fi group %s: unpin %s: %w", apID, deviceID, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("store: commit: %w", err)
		}
		return nil
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO wifi_group_out (ap_id, device_id)
		SELECT g.ap_id, d.id FROM wifi_group g, device d WHERE g.ap_id = ? AND d.id = ?
		ON CONFLICT DO NOTHING`, apID, deviceID)
	if err != nil {
		return fmt.Errorf("store: Wi-Fi group %s: take out %s: %w", apID, deviceID, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM wifi_group_out WHERE ap_id = ? AND device_id = ?`, apID, deviceID).Scan(&exists); err != nil {
			return fmt.Errorf("store: Wi-Fi group %s: %w", apID, err)
		}
		if exists == 0 {
			return fmt.Errorf("store: Wi-Fi group %s: no such Wi-Fi group or device %s", apID, deviceID)
		}
	}
	return nil
}
