package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Wi-Fi by hand (decision 0136): which access point a device is on, for
// brands no source reads. Only these functions write it; a cycle never does.

func (s *Store) loadManualWiFi(ctx context.Context) ([]diff.ManualWiFi, error) {
	var out []diff.ManualWiFi
	err := s.each(ctx, "wifi by hand", `SELECT device_id, ap_id, created_at FROM wifi_manual ORDER BY device_id`,
		func(rows *sql.Rows) error {
			var m diff.ManualWiFi
			var at string
			if err := rows.Scan(&m.DeviceID, &m.APID, &at); err != nil {
				return err
			}
			m.Added = parseTS(at)
			out = append(out, m)
			return nil
		})
	return out, err
}

// SetManualWiFi says a device is on an access point's Wi-Fi, in place of the
// one said before. An access point can be on another one (a mesh); a circle
// is refused.
func (s *Store) SetManualWiFi(ctx context.Context, device, ap string) error {
	device, ap = strings.TrimSpace(device), strings.TrimSpace(ap)
	if ap == "" {
		return invalid("choose the access point it is on")
	}
	if device == ap {
		return invalid("a device can't be on its own Wi-Fi")
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		for _, id := range []string{device, ap} {
			var name, guest string
			err := tx.QueryRowContext(ctx, `SELECT CASE WHEN name <> '' THEN name ELSE id END, guest_kind FROM device WHERE id = ?`,
				id).Scan(&name, &guest)
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: device %s", ErrNotFound, id)
			}
			if err != nil {
				return err
			}
			if guest != "" {
				return invalid("%s is a %s: it has no Wi-Fi of its own", name, model.GuestKind(guest))
			}
		}
		// From the access point up: the device must not be on the way.
		up, seen := ap, map[string]bool{}
		for !seen[up] {
			seen[up] = true
			err := tx.QueryRowContext(ctx, `SELECT ap_id FROM wifi_manual WHERE device_id = ?`, up).Scan(&up)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				return err
			}
			if up == device {
				return fmt.Errorf("%w: that access point is itself on this device's Wi-Fi", ErrConflict)
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO wifi_manual (device_id, ap_id, created_at) VALUES (?, ?, ?)
			ON CONFLICT (device_id) DO UPDATE SET ap_id = excluded.ap_id, created_at = excluded.created_at`,
			device, ap, ts(time.Now())); err != nil {
			return fmt.Errorf("store: wifi by hand: %w", err)
		}
		return nil
	})
}

// DeleteManualWiFi forgets it.
func (s *Store) DeleteManualWiFi(ctx context.Context, device string) error {
	r, err := s.db.ExecContext(ctx, `DELETE FROM wifi_manual WHERE device_id = ?`, device)
	if err != nil {
		return fmt.Errorf("store: wifi by hand: %w", err)
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
