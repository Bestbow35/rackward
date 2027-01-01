package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// Gear outlives its device (decision 0207): the hardware is usually still there when a device leaves the inventory, and so is its wiring.

// SetGearIDs tells the store how to name a device's chosen model as gear: a device keeps a NetBox type under its bare slug, a rack item
// as "nb/<slug>". f returns "" for a model it doesn't know, and must not use the store: it runs inside a transaction. Call it once,
// before anything runs.
func (s *Store) SetGearIDs(f func(model string) string) { s.gearIDs = f }

// keepGear unlinks the rack item that shows a device about to be deleted, and leaves on it what was known through the device: its name,
// model and parts, what powers it and its management controller. Its cables stay as they are. Call it before the device's row goes: the
// item would go with it.
func (s *Store) keepGear(ctx context.Context, tx *sql.Tx, deviceID string) error {
	var item int64
	var label, text, gear, parts, name, vendor, devModel, chosen, chosenParts string
	err := tx.QueryRowContext(ctx, `SELECT i.id, i.label, i.model, i.gear, i.parts,
		COALESCE(NULLIF(d.name, ''), NULLIF(d.hostname, ''), NULLIF(d.mgmt_ip, ''), d.id), d.vendor, COALESCE(NULLIF(d.model, ''), d.model_code),
		COALESCE(o.model, ''), COALESCE(o.parts, '')
		FROM rack_item i JOIN device d ON d.id = i.device_id LEFT JOIN faceplate_override o ON o.device_id = d.id
		WHERE i.device_id = ?`, deviceID).
		Scan(&item, &label, &text, &gear, &parts, &name, &vendor, &devModel, &chosen, &chosenParts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: keep the gear of %s: %w", deviceID, err)
	}
	if id := s.gearID(chosen, gear); id != "" {
		gear, parts = id, chosenParts
	}
	// No longer than the item's form takes, or it couldn't be saved again.
	label = cutRunes(cmp.Or(label, name), 80)
	text = cutRunes(cmp.Or(text, modelText(vendor, devModel)), 120)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		// OR IGNORE: the item may have a row of its own there. The device's then goes with the device.
		{`UPDATE OR IGNORE power_feed SET rack_item_id = ?, device_id = NULL WHERE device_id = ?`, []any{item, deviceID}},
		{`UPDATE OR IGNORE device_bmc SET host_item_id = ?, host_device_id = NULL WHERE host_device_id = ?`, []any{item, deviceID}},
		// The discovered link goes with the device: its whole route is now cables like any other.
		{`UPDATE rack_cable SET link_id = '' WHERE link_id IN
			(SELECT link_id FROM rack_cable WHERE (a_item = ? OR b_item = ?) AND link_id != '')`, []any{item, item}},
		{`UPDATE rack_item SET device_id = NULL, label = ?, model = ?, gear = ?, parts = ? WHERE id = ?`,
			[]any{label, text, gear, parts, item}},
	} {
		if _, err := tx.ExecContext(ctx, q.sql, q.args...); err != nil {
			return fmt.Errorf("store: keep the gear of %s: %w", deviceID, err)
		}
	}
	return nil
}

// gearID is a device's chosen model as a rack item has it; "" = none was chosen, or it isn't known. own is what the item has.
func (s *Store) gearID(chosen, own string) string {
	switch {
	case chosen == "":
		return ""
	case own == chosen || own == "nb/"+chosen:
		return own
	case s.gearIDs == nil:
		return ""
	}
	return s.gearIDs(chosen)
}

// modelText is a device's vendor and model in one text, the vendor once.
func modelText(vendor, name string) string {
	if strings.HasPrefix(strings.ToLower(name), strings.ToLower(vendor)) {
		return name
	}
	return strings.TrimSpace(vendor + " " + name)
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n]))
	}
	return s
}
