package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// BMC says a device is another machine's management controller (iLO, iDRAC,
// IPMI; decision 0019). The host is a device, or a rack item not linked to one.
// Only the user sets these.
type BMC struct {
	DeviceID     string `json:"device_id"`                // the controller
	HostDeviceID string `json:"host_device_id,omitempty"` // the machine it manages…
	HostItemID   int64  `json:"host_item_id,omitempty"`   // …or the rack item, when that isn't a device
}

// BMCs lists every management controller.
func (s *Store) BMCs(ctx context.Context) ([]BMC, error) {
	out := []BMC{}
	err := s.each(ctx, "bmc", `SELECT device_id, host_device_id, host_item_id FROM device_bmc ORDER BY device_id`, func(rows *sql.Rows) error {
		var b BMC
		var hd sql.NullString
		var hi sql.NullInt64
		if err := rows.Scan(&b.DeviceID, &hd, &hi); err != nil {
			return err
		}
		b.HostDeviceID, b.HostItemID = hd.String, hi.Int64
		out = append(out, b)
		return nil
	})
	return out, err
}

func deviceExists(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device WHERE id = ?`, id).Scan(&n)
	return n > 0, err
}

// SetBMC makes b.DeviceID the controller of its host, replacing whatever the
// controller or the host had before. A rack item linked to a device is stored
// as that device, so the map knows it too.
func (s *Store) SetBMC(ctx context.Context, b BMC) error {
	if b.DeviceID == "" || (b.HostDeviceID == "") == (b.HostItemID == 0) {
		return fmt.Errorf("%w: give the controller and one host (a device or a rack item)", ErrInvalid)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if ok, err := deviceExists(ctx, tx, b.DeviceID); err != nil || !ok {
			if err == nil {
				err = fmt.Errorf("%w: no such device", ErrInvalid)
			}
			return err
		}
		if b.HostItemID != 0 {
			var dev sql.NullString
			if err := tx.QueryRowContext(ctx, `SELECT device_id FROM rack_item WHERE id = ?`, b.HostItemID).Scan(&dev); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return fmt.Errorf("%w: no such rack item", ErrInvalid)
				}
				return err
			}
			if dev.Valid && dev.String != "" {
				b.HostDeviceID, b.HostItemID = dev.String, 0
			}
		}
		if b.HostDeviceID != "" {
			if b.HostDeviceID == b.DeviceID {
				return fmt.Errorf("%w: a device can't manage itself", ErrInvalid)
			}
			if ok, err := deviceExists(ctx, tx, b.HostDeviceID); err != nil || !ok {
				if err == nil {
					err = fmt.Errorf("%w: no such host device", ErrInvalid)
				}
				return err
			}
		}
		// A controller isn't a host and a host isn't a controller.
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device_bmc WHERE host_device_id = ?`, b.DeviceID).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: that device has a management controller of its own", ErrConflict)
		}
		if b.HostDeviceID != "" {
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device_bmc WHERE device_id = ?`, b.HostDeviceID).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return fmt.Errorf("%w: that host is itself a management controller", ErrConflict)
			}
		}
		var hd any
		var hi any
		if b.HostDeviceID != "" {
			hd = b.HostDeviceID
		} else {
			hi = b.HostItemID
		}
		// Check the reverse order too. Re-saving a legacy association is safe.
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM rack_item i WHERE i.device_id = ?
			AND NOT EXISTS (SELECT 1 FROM device_bmc WHERE device_id = i.device_id
				AND host_device_id IS ? AND host_item_id IS ?)`, b.DeviceID, hd, hi).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: unlink this device from its rack item before making it a management controller", ErrConflict)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM device_bmc WHERE device_id = ? OR host_device_id = ? OR host_item_id = ?`, b.DeviceID, hd, hi); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO device_bmc (device_id, host_device_id, host_item_id) VALUES (?, ?, ?)`, b.DeviceID, hd, hi)
		return err
	})
}

// DeleteBMC says the device isn't a management controller after all.
func (s *Store) DeleteBMC(ctx context.Context, deviceID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM device_bmc WHERE device_id = ?`, deviceID)
	if err != nil {
		return fmt.Errorf("store: delete bmc: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
