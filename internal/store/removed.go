package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Devices that discovery drops from the state (deleted Proxmox guests,
// decision 0048).

// dropDevices deletes the discovered devices not in keep, with what hangs on
// their services: the foreign keys remove a device's rows, but not its checks
// or what's keyed by a service's number (which SQLite may hand out again).
// Services from the config stay, without a device.
func (s *Store) dropDevices(ctx context.Context, tx *sql.Tx, keep map[string]bool) error {
	drop, err := missingIDs(ctx, tx, "device", keep)
	if err != nil {
		return err
	}
	for _, id := range drop {
		if err := s.dropDevice(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// dropDevice deletes one device with its services, their checks and cards, and everything that hangs on it. Its gear stays in the rack.
func (s *Store) dropDevice(ctx context.Context, tx *sql.Tx, id string) error {
	if err := s.keepGear(ctx, tx, id); err != nil {
		return err
	}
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
	return nil
}

// ErrStillThere: only a device that is gone can be removed; a source would bring any other back with its next scan.
var ErrStillThere = fmt.Errorf("%w: a source still sees it, so it would come back: remove it there", ErrConflict)

// RemoveDevice removes a device the user says isn't there any more: one added by hand, or one that is gone (decision 0162).
func (s *Store) RemoveDevice(ctx context.Context, id string) error {
	err := s.DeleteManualDevice(ctx, id)
	if !errors.Is(err, ErrNotManual) {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var name, kind string
		var present bool
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(name, ''), NULLIF(hostname, ''), id), kind, present FROM device WHERE id = ?`, id).
			Scan(&name, &kind, &present)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("store: remove device: %w", err)
		}
		if present {
			return ErrStillThere
		}
		if _, err := insertEvents(ctx, tx, []model.Event{{TS: time.Now(), Kind: model.EventDeviceRemoved, DeviceID: id,
			Summary: "removed by hand: " + name, Before: map[string]any{"name": name, "kind": kind}}}); err != nil {
			return err
		}
		return s.dropDevice(ctx, tx, id)
	})
}

// removedMeanwhile are the devices of next that were gone and that the user removed while the scan ran: the scan began with them, and
// must not write them back.
func removedMeanwhile(ctx context.Context, tx *sql.Tx, next *diff.State) (map[string]bool, error) {
	out := map[string]bool{}
	for i := range next.Devices {
		d := &next.Devices[i]
		if d.Present || d.Source == model.SourceManual {
			continue // a source saw it: it is back
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device WHERE id = ?`, d.ID).Scan(&n); err != nil {
			return nil, fmt.Errorf("store: devices: %w", err)
		}
		out[d.ID] = n == 0
	}
	return out, nil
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
