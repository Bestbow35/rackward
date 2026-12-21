package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Bestbow35/rackward/internal/diff"
)

// Devices that discovery drops from the state (deleted Proxmox guests,
// decision 0048).

// dropDevices deletes the discovered devices not in keep, with what hangs on
// their services: the foreign keys remove a device's rows, but not its checks
// or what's keyed by a service's number (which SQLite may hand out again).
// Services from the config stay, without a device.
func dropDevices(ctx context.Context, tx *sql.Tx, keep map[string]bool) error {
	drop, err := missingIDs(ctx, tx, "device", keep)
	if err != nil {
		return err
	}
	for _, id := range drop {
		for _, q := range []string{
			`UPDATE service SET device_id = NULL WHERE device_id = ? AND source = 'manual'`,
			`DELETE FROM home_tile WHERE key IN (SELECT 'service:' || id FROM service WHERE device_id = ?)`,
			`DELETE FROM home_layout_tile WHERE tile_key IN (SELECT 'service:' || id FROM service WHERE device_id = ?)`,
			`DELETE FROM web_ident WHERE key IN (SELECT 'service:' || id FROM service WHERE device_id = ?)`,
			// The service keeps its row until the device's cascade takes it.
			`DELETE FROM "check" WHERE id IN (SELECT check_id FROM service WHERE device_id = ?)`,
			`DELETE FROM device WHERE id = ?`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return fmt.Errorf("store: delete device %s: %w", id, err)
			}
		}
	}
	return nil
}

func saveRemovedMACs(ctx context.Context, tx *sql.Tx, list []diff.RemovedMAC) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM removed_mac`); err != nil {
		return fmt.Errorf("store: removed MACs: %w", err)
	}
	for _, r := range list {
		if _, err := tx.ExecContext(ctx, `INSERT INTO removed_mac (mac, seen_at) VALUES (?, ?) ON CONFLICT DO NOTHING`,
			r.MAC, ts(r.SeenAt)); err != nil {
			return fmt.Errorf("store: removed MAC: %w", err)
		}
	}
	return nil
}

func (s *Store) loadRemovedMACs(ctx context.Context) ([]diff.RemovedMAC, error) {
	var out []diff.RemovedMAC
	err := s.each(ctx, "removed MACs", `SELECT mac, seen_at FROM removed_mac ORDER BY mac`, func(rows *sql.Rows) error {
		var r diff.RemovedMAC
		var at string
		if err := rows.Scan(&r.MAC, &at); err != nil {
			return err
		}
		r.SeenAt = parseTS(at)
		out = append(out, r)
		return nil
	})
	return out, err
}
