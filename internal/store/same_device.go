package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// A device added by hand that is one Rackward found (decision 0217). It takes
// the found one's MACs: by these correlate joins what the sources see of it.

// seenFields are what such a device gets from the scans; the rest stays as typed.
var seenFields = []string{"hostname", "mgmt_ip", "status"}

// saveSeen writes what a scan saw of a device added by hand that is a found
// one. The user may have parted the two while the scan ran: then nothing.
func saveSeen(ctx context.Context, tx *sql.Tx, d *diff.Device) error {
	if len(d.MACs) == 0 {
		return nil
	}
	status := string(d.Status)
	if status == "" {
		status = string(model.StatusUnknown)
	}
	// Not seen now: the address it had stays, as for any device.
	if _, err := tx.ExecContext(ctx, `UPDATE device SET status = ?, hostname = COALESCE(NULLIF(?, ''), hostname),
		mgmt_ip = COALESCE(NULLIF(?, ''), mgmt_ip), sources = ?, last_seen = ?
		WHERE id = ? AND source = 'manual' AND EXISTS (SELECT 1 FROM json_each(device.macs) WHERE value IN (SELECT value FROM json_each(?)))`,
		status, d.Hostname, d.MgmtIP, js(d.Sources), ts(d.LastSeen), d.ID, js(d.MACs)); err != nil {
		return fmt.Errorf("store: device %s: %w", d.ID, err)
	}
	return nil
}

// SetSameDevice says that a device added by hand is the one Rackward found as
// found. That one's entry goes; its address and state, what was added to it and
// its history are the other's from now on. "" parts the two: the found one is
// back with the next scan.
func (s *Store) SetSameDevice(ctx context.Context, id, found string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return s.setSameDevice(ctx, tx, id, found) })
}

func (s *Store) setSameDevice(ctx context.Context, tx *sql.Tx, id, found string) error {
	if _, err := manualDevice(ctx, tx, id); err != nil {
		return err
	}
	if found == "" {
		_, err := tx.ExecContext(ctx, `UPDATE device SET macs = '[]', mgmt_ip = '', hostname = '', status = 'unknown', sources = '["manual"]',
			manual_fields = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ? AND macs <> '[]'`, js(diff.ManualFieldNames), id)
		if err != nil {
			return fmt.Errorf("store: part two devices: %w", err)
		}
		return nil
	}
	var source, guest, macs, ip, host, status string
	var observed bool
	err := tx.QueryRowContext(ctx, `SELECT source, guest_kind, macs, mgmt_ip, hostname, status, observed FROM device WHERE id = ?`, found).
		Scan(&source, &guest, &macs, &ip, &host, &status, &observed)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("store: same device: %w", err)
	}
	var list []string
	_ = json.Unmarshal([]byte(macs), &list)
	list = slices.DeleteFunc(list, func(m string) bool { return !model.UsableMAC(m) })
	switch {
	case err != nil:
		return invalid("same_as: that device isn't there any more")
	case source == model.SourceManual:
		return invalid("same_as: that device was added by hand too")
	case guest != "" || !observed:
		return invalid("same_as: a source reads that device itself: rename it or change its type instead")
	case len(list) == 0:
		return invalid("same_as: Rackward doesn't know that device's MAC address, so it can't find it again")
	}
	if err := moveDevice(ctx, tx, found, id); err != nil {
		return err
	}
	if err := s.dropDevice(ctx, tx, found); err != nil {
		return err
	}
	locked := slices.DeleteFunc(slices.Clone(diff.ManualFieldNames), func(f string) bool { return slices.Contains(seenFields, f) })
	// One that already was another found device is this one now.
	if _, err := tx.ExecContext(ctx, `UPDATE device SET macs = ?, mgmt_ip = ?, hostname = ?, status = ?, sources = '["manual"]', manual_fields = ?,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, js(list), ip, host, status, js(locked), id); err != nil {
		return fmt.Errorf("store: same device: %w", err)
	}
	return nil
}

// moveDevice gives to what was added to from, and its history. What to has
// itself stays, and from's goes with from; its gear stays in the rack.
func moveDevice(ctx context.Context, tx *sql.Tx, from, to string) error {
	qs := []string{
		// A cable between the two would be one to itself.
		`DELETE FROM link WHERE (a_device_id = ?1 AND b_device_id = ?2) OR (a_device_id = ?2 AND b_device_id = ?1)`,
		`UPDATE OR IGNORE link SET a_device_id = ?2 WHERE a_device_id = ?1 AND source = 'manual'`,
		`UPDATE OR IGNORE link SET b_device_id = ?2 WHERE b_device_id = ?1 AND source = 'manual'`,
		`UPDATE asset SET device_id = ?2 WHERE device_id = ?1 AND NOT EXISTS (SELECT 1 FROM asset WHERE device_id = ?2)`,
		`UPDATE note SET subject = 'device:' || ?2 WHERE subject = 'device:' || ?1`,
	}
	for _, t := range []string{"rack_item", "floor_item", "jack_port", "power_feed", "device_bmc", "wifi_manual", "wifi_group_out",
		"map_zone_member", "map_zone_none", "map_card", "layout", "service", "service_hint", "service_port", "service_removed", "media_app",
		"health_accepted", "guest_fine_off", "faceplate_override", "ip_record", "backup_checkin", "event", "log_entry"} {
		qs = append(qs, strings.ReplaceAll(`UPDATE OR IGNORE {t} SET device_id = ?2 WHERE device_id = ?1`, "{t}", t))
	}
	for _, q := range qs {
		if _, err := tx.ExecContext(ctx, q, from, to); err != nil {
			return fmt.Errorf("store: same device: %w", err)
		}
	}
	return nil
}
