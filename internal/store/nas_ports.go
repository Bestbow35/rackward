package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Check against the devices read for this state. A replacement can keep the
// same source name and device ID, but must never inherit the old NAS's cards.
func (s *Store) loadNASPorts(ctx context.Context, devices []diff.Device) (map[string][]model.NASPort, error) {
	serials := map[string]string{}
	for i := range devices {
		d := &devices[i]
		if d.SourceKind() == model.KindNAS && d.Source == "synology" && !d.Observed && !d.IsGuest() {
			serials[d.ID] = correlate.SerialKey(d.Serial)
		}
	}
	var out map[string][]model.NASPort
	err := s.each(ctx, "NAS ports", `SELECT device_id, serial, mac, port FROM nas_port ORDER BY device_id, port, mac`,
		func(rows *sql.Rows) error {
			var id, serial string
			var p model.NASPort
			if err := rows.Scan(&id, &serial, &p.MAC, &p.Port); err != nil {
				return err
			}
			if serials[id] == serial {
				if out == nil {
					out = make(map[string][]model.NASPort)
				}
				out[id] = append(out[id], p)
			}
			return nil
		})
	return out, err
}

// SetNASPorts replaces the confirmed cards for one NAS. An explicit empty
// list clears them. No switch port or cable is stored by this operation.
func (s *Store) SetNASPorts(ctx context.Context, device, serial string, ports []model.NASPort) error {
	serial = correlate.SerialKey(serial)
	if serial == "" {
		return invalid("confirm the NAS serial number")
	}
	if ports == nil || len(ports) > 256 {
		return invalid("ports must be a list of up to 256 cards")
	}
	ports = slices.Clone(ports)
	jacks, macs := map[int]bool{}, map[string]bool{}
	for i := range ports {
		p := &ports[i]
		p.MAC = model.MustMAC(p.MAC)
		if !model.UsableMAC(p.MAC) || macs[p.MAC] {
			return invalid("each card needs a different unicast MAC address")
		}
		if p.Port < 0 || p.Port > 256 || p.Port > 0 && jacks[p.Port] {
			return invalid("choose a different LAN port from 1 to 256 for each card, or 0 if unknown")
		}
		macs[p.MAC], jacks[p.Port] = true, true
	}

	return s.inTx(ctx, func(tx *sql.Tx) error {
		var have string
		var nas bool
		err := tx.QueryRowContext(ctx, `SELECT serial, reported_kind = 'nas' AND source = 'synology' AND observed = 0 AND guest_kind = ''
			FROM device WHERE id = ?`, device).Scan(&have, &nas)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !nas || correlate.SerialKey(have) == "" {
			return invalid("choose a Synology NAS with a serial number")
		}
		if correlate.SerialKey(have) != serial {
			return fmt.Errorf("%w: the NAS serial number has changed, reload the device", ErrConflict)
		}
		if len(ports) > 0 {
			if err := checkNASPorts(ctx, tx, device, ports); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM nas_port WHERE device_id = ?`, device); err != nil {
			return err
		}
		for _, p := range ports {
			// A replacement can leave a hidden assignment under its predecessor's
			// serial. Reuse just this MAC if the original NAS has been replaced.
			var saved, current string
			err := tx.QueryRowContext(ctx, `SELECT p.serial, d.serial FROM nas_port p JOIN device d ON d.id = p.device_id
				WHERE p.mac = ?`, p.MAC).Scan(&saved, &current)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil && (correlate.SerialKey(current) == "" || correlate.SerialKey(current) == saved) {
				return fmt.Errorf("%w: a MAC address is already assigned to another NAS", ErrConflict)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO nas_port (device_id, serial, mac, port) VALUES (?, ?, ?, ?)
				ON CONFLICT (mac) DO UPDATE SET device_id = excluded.device_id, serial = excluded.serial, port = excluded.port`,
				device, serial, p.MAC, p.Port); err != nil {
				return fmt.Errorf("store: save NAS port: %w", err)
			}
		}
		return nil
	})
}

// A wired client observation is expected. Another machine's own card, a
// guest's MAC or a Wi-Fi interface must not be assigned to this NAS.
func checkNASPorts(ctx context.Context, tx *sql.Tx, device string, ports []model.NASPort) error {
	var conflict bool
	err := tx.QueryRowContext(ctx, `WITH wanted AS (SELECT json_extract(value, '$.mac') AS mac FROM json_each(?))
		SELECT EXISTS (
			SELECT 1 FROM device d, json_each(d.macs) m WHERE d.id <> ? AND d.present = 1
				AND (d.observed = 0 OR d.guest_kind <> '') AND m.value IN wanted
			UNION ALL
			SELECT 1 FROM interface i JOIN device d ON d.id = i.device_id WHERE d.present = 1 AND i.mac IN wanted
				AND (i.kind = 'wireless' OR (d.id <> ? AND (d.observed = 0 OR d.guest_kind <> '')))
		)`, js(ports), device, device).Scan(&conflict)
	if err != nil {
		return err
	}
	if conflict {
		return fmt.Errorf("%w: a MAC address belongs to another device or a wireless interface", ErrConflict)
	}

	// A confirmed member keeps the bond DSM reported. Ignore the previous
	// user-supplied MAC so the assignment can still be corrected.
	rows, err := tx.QueryContext(ctx, `SELECT name, kind, port_index, bond_parent,
		CASE WHEN source = 'synology' THEN mac ELSE '' END FROM interface
		WHERE device_id = ? AND (source = 'synology' OR (source = ? AND bond_parent <> ''))`, device, model.SourceNASPort)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var ifs []model.Interface
	for rows.Next() {
		var i model.Interface
		if err := rows.Scan(&i.Name, &i.Kind, &i.PortIndex, &i.BondParent, &i.MAC); err != nil {
			return err
		}
		ifs = append(ifs, i)
	}
	for _, p := range ports {
		if !p.Fits(ifs) {
			return fmt.Errorf("%w: LAN %d conflicts with the interfaces reported by DSM", ErrConflict, p.Port)
		}
	}
	return rows.Err()
}
