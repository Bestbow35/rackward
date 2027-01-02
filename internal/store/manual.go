package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
)

// Manual devices and links (M8, decision 0017) are device / interface / link
// rows with source = 'manual'. Only these functions write them; SaveCycle
// leaves them alone. Each change records an event in the same transaction.

// Errors for the API.
var (
	ErrNotManual = errors.New("store: discovered by a source: only devices and cables added by hand can be changed here")
	ErrInvalid   = errors.New("store: invalid")
	ErrConflict  = errors.New("store: conflict")
)

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// ManualKinds are the device kinds a user can add.
var ManualKinds = []model.DeviceKind{model.KindUnmanaged, model.KindSwitch, model.KindRouter, model.KindAP,
	model.KindServer, model.KindNAS, model.KindClient, model.KindOther}

// MaxManualPorts bounds a manual device's port count.
const MaxManualPorts = 96

// ManualDevice is a device added by hand.
type ManualDevice struct {
	Name   string           `json:"name"`
	Kind   model.DeviceKind `json:"kind"`
	Vendor string           `json:"vendor,omitempty"`
	Model  string           `json:"model,omitempty"`
	MgmtIP string           `json:"mgmt_ip,omitempty"`
	Ports  int              `json:"ports"` // Port1..PortN; 0 = ports unknown
	// Gear is its exact model, Parts what is in it (decision 0119). The API turns
	// them into Ports and Kinds (of Port1, Port2 …; none = rj45).
	Gear          string                `json:"gear,omitempty"`
	Parts         map[string]string     `json:"parts,omitempty"`
	Kinds         []model.InterfaceKind `json:"-"`
	ModuleSockets map[string]bool       `json:"-"`
	// SameAs is the device Rackward found that this one is (decision 0217). Only
	// when adding; later with SetSameDevice.
	SameAs string `json:"same_as,omitempty"`
}

func (m *ManualDevice) clean() error {
	m.Name, m.Vendor, m.Model, m.MgmtIP = strings.TrimSpace(m.Name), strings.TrimSpace(m.Vendor),
		strings.TrimSpace(m.Model), strings.TrimSpace(m.MgmtIP)
	if m.Kind == "" {
		m.Kind = model.KindUnmanaged
	}
	switch {
	case m.Name == "" || len(m.Name) > 100:
		return invalid("name: required, at most 100 characters")
	case !slices.Contains(ManualKinds, m.Kind):
		return invalid("kind: one of %v", ManualKinds)
	case len(m.Vendor) > 100 || len(m.Model) > 100:
		return invalid("vendor / model: at most 100 characters")
	case m.Ports < 0 || m.Ports > MaxManualPorts:
		return invalid("ports: 0 to %d", MaxManualPorts)
	}
	if m.MgmtIP != "" {
		a, err := netip.ParseAddr(m.MgmtIP)
		if err != nil {
			return invalid("mgmt_ip: not an IP address")
		}
		m.MgmtIP = a.Unmap().String()
	}
	return cleanGear(m.Gear, m.Parts)
}

// saveManualGear sets the kinds of a device's ports and its model. Without a
// model nothing changes: one chosen on its page stays.
func saveManualGear(ctx context.Context, tx *sql.Tx, id string, in ManualDevice) error {
	if in.Gear == "" {
		return nil
	}
	if err := setManualPortKinds(ctx, tx, id, in.Kinds); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO faceplate_override (device_id, model, layout, parts) VALUES (?, ?, NULL, ?)
		ON CONFLICT (device_id) DO UPDATE SET layout = CASE WHEN model = excluded.model THEN layout END, model = excluded.model,
		parts = excluded.parts, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`, id, in.Gear, partsText(in.Parts))
	if err != nil {
		return fmt.Errorf("store: save the model: %w", err)
	}
	return nil
}

func setManualPortKinds(ctx context.Context, tx *sql.Tx, id string, kinds []model.InterfaceKind) error {
	for i, k := range kinds {
		if _, err := tx.ExecContext(ctx, `UPDATE interface SET kind = ? WHERE id = ? AND source = 'manual'`, string(k), id+"/"+portName(i+1)); err != nil {
			return fmt.Errorf("store: port kinds: %w", err)
		}
	}
	return nil
}

// SaveManualModule keeps the chosen module and the manual ports it provides
// in one transaction. A discovered device always gets its ports from its source.
func (s *Store) SaveManualModule(ctx context.Context, o faceplate.Override, kinds []model.InterfaceKind, sockets map[string]bool) error {
	if o.Model == "" || len(kinds) == 0 || len(kinds) > MaxManualPorts {
		return invalid("a module needs a model with 1 to %d ports", MaxManualPorts)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		old, err := manualDevice(ctx, tx, o.DeviceID)
		if err != nil {
			return err
		}
		if err := checkModuleCables(ctx, tx, o.DeviceID, kinds, sockets); err != nil {
			return err
		}
		if err := setManualPorts(ctx, tx, o.DeviceID, old.Ports, len(kinds)); err != nil {
			return err
		}
		if err := setManualPortKinds(ctx, tx, o.DeviceID, kinds); err != nil {
			return err
		}
		return saveFaceplateOverride(ctx, tx, o)
	})
}

// A port can disappear or change medium even when the new module is the same
// size. Rack cables and wall jacks need not have a corresponding network link.
func checkModuleCables(ctx context.Context, tx *sql.Tx, id string, kinds []model.InterfaceKind, sockets map[string]bool) error {
	// Switching from 1.36 copper-first numbering to chassis numbering
	// can move a cable even when both its old and new sockets are copper.
	var reorder bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM interface
		WHERE device_id=? AND source='manual' AND port_index=1 AND kind<>?)`, id, kinds[0]).Scan(&reorder); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `WITH rack_ports(port) AS (
		SELECT a_port FROM rack_cable JOIN rack_item ON rack_item.id = a_item WHERE device_id = ?1
		UNION ALL SELECT b_port FROM rack_cable JOIN rack_item ON rack_item.id = b_item WHERE device_id = ?1)
		SELECT name, port_index, kind FROM interface WHERE device_id = ?1 AND source = 'manual' AND name IN (
			SELECT a_interface FROM link WHERE a_device_id = ?1
			UNION ALL SELECT b_interface FROM link WHERE b_device_id = ?1
			UNION ALL SELECT port FROM rack_ports
			UNION ALL SELECT iface FROM jack_port WHERE device_id = ?1)
		UNION ALL SELECT port, 0, '' FROM rack_ports WHERE port GLOB '*.[ps][0-9]*'`, id)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		var index int
		var kind model.InterfaceKind
		if err := rows.Scan(&name, &index, &kind); err != nil {
			return err
		}
		// Before a device was linked to the rack item, its cable could
		// have been saved by slot and socket (exp.s1) instead of PortN.
		if index == 0 && sockets[name] {
			continue
		}
		if !reorder && index > 0 && index <= len(kinds) && kinds[index-1] == kind {
			continue
		}
		return fmt.Errorf("%w: %s has a cable: remove it first", ErrConflict, name)
	}
	return rows.Err()
}

func portName(i int) string { return fmt.Sprintf("Port%d", i) }

func newDeviceID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "dev_" + hex.EncodeToString(b[:])
}

// manualDeviceIDs lists the manual devices that exist now.
func manualDeviceIDs(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM device WHERE source = 'manual'`)
	if err != nil {
		return nil, fmt.Errorf("store: manual devices: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *Store) inTx(ctx context.Context, f func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// AddManualDevice adds a device by hand and returns its ID.
func (s *Store) AddManualDevice(ctx context.Context, in ManualDevice) (string, error) {
	if err := in.clean(); err != nil {
		return "", err
	}
	id := newDeviceID()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := addManualDevice(ctx, tx, id, in, time.Now(), "added by hand"); err != nil || in.SameAs == "" {
			return err
		}
		return s.setSameDevice(ctx, tx, id, in.SameAs)
	})
	return id, err
}

func addManualDevice(ctx context.Context, tx *sql.Tx, id string, in ManualDevice, now time.Time, why string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO device (id, correlate_id, kind, name, vendor, model, mgmt_ip, status,
		observed, source, sources, manual_fields, present, missing_cycles, first_seen, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'unknown', 0, 'manual', '["manual"]', ?, 1, 0, ?, ?)`,
		id, correlate.ManualID(id), string(in.Kind), in.Name, in.Vendor, in.Model, in.MgmtIP, js(diff.ManualFieldNames),
		ts(now), ts(now)); err != nil {
		return fmt.Errorf("store: add device: %w", err)
	}
	if err := setManualPorts(ctx, tx, id, 0, in.Ports); err != nil {
		return err
	}
	if err := saveManualGear(ctx, tx, id, in); err != nil {
		return err
	}
	_, err := insertEvents(ctx, tx, []model.Event{{TS: now, Kind: model.EventDeviceAdded, DeviceID: id,
		Summary: fmt.Sprintf("%s: %s (%s%s)", why, in.Name, in.Kind, portsText(in.Ports)),
		After:   map[string]any{"name": in.Name, "kind": in.Kind, "ports": in.Ports}}})
	return err
}

func portsText(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return ", 1 port"
	}
	return fmt.Sprintf(", %d ports", n)
}

// setManualPorts grows or shrinks Port1..PortN. A port with a cable can't go.
func setManualPorts(ctx context.Context, tx *sql.Tx, id string, from, to int) error {
	for i := from + 1; i <= to; i++ {
		if _, err := tx.ExecContext(ctx, `INSERT INTO interface (id, device_id, name, kind, port_index, source)
			VALUES (?, ?, ?, 'rj45', ?, 'manual') ON CONFLICT (id) DO NOTHING`, id+"/"+portName(i), id, portName(i), i); err != nil {
			return fmt.Errorf("store: add port: %w", err)
		}
	}
	for i := to + 1; i <= from; i++ {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM link WHERE (a_device_id = ? AND a_interface = ?)
			OR (b_device_id = ? AND b_interface = ?)`, id, portName(i), id, portName(i)).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: %s has a cable: remove it first", ErrConflict, portName(i))
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM interface WHERE id = ?`, id+"/"+portName(i)); err != nil {
			return err
		}
	}
	return nil
}

// manualDevice loads a manual device's editable fields (ErrNotFound / ErrNotManual).
func manualDevice(ctx context.Context, tx *sql.Tx, id string) (ManualDevice, error) {
	var m ManualDevice
	var src, kind string
	err := tx.QueryRowContext(ctx, `SELECT source, kind, name, vendor, model, mgmt_ip,
		(SELECT count(*) FROM interface WHERE device_id = device.id AND source = 'manual' AND name LIKE 'Port%')
		FROM device WHERE id = ?`, id).Scan(&src, &kind, &m.Name, &m.Vendor, &m.Model, &m.MgmtIP, &m.Ports)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, err
	}
	if src != model.SourceManual {
		return m, ErrNotManual
	}
	m.Kind = model.DeviceKind(kind)
	return m, nil
}

// UpdateManualDevice edits a device added by hand.
func (s *Store) UpdateManualDevice(ctx context.Context, id string, in ManualDevice) error {
	if err := in.clean(); err != nil {
		return err
	}
	if in.SameAs != "" {
		return invalid("same_as: send it on its own")
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		old, err := manualDevice(ctx, tx, id)
		if err != nil {
			return err
		}
		if in.ModuleSockets != nil && len(in.Kinds) > 0 {
			// Editing a name or address must not renumber a legacy module.
			var same bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM faceplate_override
				WHERE device_id=? AND model=? AND parts=?)`, id, in.Gear, partsText(in.Parts)).Scan(&same); err != nil {
				return err
			}
			if same && old.Ports == in.Ports {
				in.Kinds = nil
			} else if err := checkModuleCables(ctx, tx, id, in.Kinds, in.ModuleSockets); err != nil {
				return err
			}
		}
		if err := setManualPorts(ctx, tx, id, old.Ports, in.Ports); err != nil {
			return err
		}
		if err := saveManualGear(ctx, tx, id, in); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE device SET kind = ?, name = ?, vendor = ?, model = ?,
			mgmt_ip = CASE WHEN macs = '[]' THEN ? ELSE mgmt_ip END, -- a found one's address is what the scans say (0217)
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			string(in.Kind), in.Name, in.Vendor, in.Model, in.MgmtIP, id); err != nil {
			return fmt.Errorf("store: edit device: %w", err)
		}
		return nil
	})
}

// DeleteManualDevice removes a device added by hand, with its ports and its cables on the map. Its gear stays in the rack.
func (s *Store) DeleteManualDevice(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		old, err := manualDevice(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := insertEvents(ctx, tx, []model.Event{{TS: time.Now(), Kind: model.EventDeviceRemoved, DeviceID: id,
			Summary: "removed by hand: " + old.Name, Before: map[string]any{"name": old.Name, "kind": old.Kind}}}); err != nil {
			return err
		}
		if err := s.keepGear(ctx, tx, id); err != nil {
			return err
		}
		// Links cascade (manual ones and those inferred behind it).
		if _, err := tx.ExecContext(ctx, `DELETE FROM device WHERE id = ?`, id); err != nil {
			return fmt.Errorf("store: delete device: %w", err)
		}
		return nil
	})
}

// ManualLinkEnd is one end of a cable added by hand: a device and, if known,
// its port (an interface name of that device).
type ManualLinkEnd struct {
	DeviceID  string `json:"device_id"`
	Interface string `json:"interface,omitempty"`
}

// AddManualLink adds a cable by hand and returns its ID. Each named port can
// carry one manual cable; a discovered link on it gives way (diff).
// An optional speedMbps (0..1000000) records the cable speed when ports don't report one.
func (s *Store) AddManualLink(ctx context.Context, a, b ManualLinkEnd, speedMbps ...int) (string, error) {
	speed := 0
	if len(speedMbps) > 0 {
		speed = speedMbps[0]
	}
	var id string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = addManualLink(ctx, tx, a, b, speed, time.Now())
		return err
	})
	return id, err
}

func addManualLink(ctx context.Context, tx *sql.Tx, a, b ManualLinkEnd, speedMbps int, now time.Time) (string, error) {
	if speedMbps < 0 || speedMbps > 1000000 {
		return "", invalid("speed_mbps must be between 0 and 1000000")
	}
	a.Interface, b.Interface = strings.TrimSpace(a.Interface), strings.TrimSpace(b.Interface)
	if a.DeviceID == "" || b.DeviceID == "" {
		return "", invalid("both ends need a device")
	}
	if a.DeviceID == b.DeviceID {
		return "", invalid("a cable connects two different devices")
	}
	names := map[string]string{}
	bonds := map[string]string{}
	for _, e := range []ManualLinkEnd{a, b} {
		var name string
		err := tx.QueryRowContext(ctx, `SELECT CASE WHEN name <> '' THEN name ELSE id END FROM device WHERE id = ?`, e.DeviceID).Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("%w: device %s", ErrNotFound, e.DeviceID)
		}
		if err != nil {
			return "", err
		}
		names[e.DeviceID] = name
		if e.Interface == "" {
			continue
		}
		var bond string
		err = tx.QueryRowContext(ctx, `SELECT bond_parent FROM interface WHERE device_id = ? AND name = ?`,
			e.DeviceID, e.Interface).Scan(&bond)
		if errors.Is(err, sql.ErrNoRows) {
			return "", invalid("%s has no port %q", name, e.Interface)
		}
		if err != nil {
			return "", err
		}
		bonds[e.DeviceID] = bond
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM link WHERE source = 'manual' AND
			((a_device_id = ? AND a_interface = ?) OR (b_device_id = ? AND b_interface = ?))`,
			e.DeviceID, e.Interface, e.DeviceID, e.Interface).Scan(&n); err != nil {
			return "", err
		}
		if n > 0 {
			return "", fmt.Errorf("%w: %s %s already has a cable added by hand", ErrConflict, name, e.Interface)
		}
	}
	ea := model.Endpoint{DeviceID: a.DeviceID, Interface: a.Interface, Bond: bonds[a.DeviceID]}
	eb := model.Endpoint{DeviceID: b.DeviceID, Interface: b.Interface, Bond: bonds[b.DeviceID]}
	id := diff.LinkID(ea, eb)
	// The same ends may already be a discovered link: it becomes the manual one.
	if _, err := tx.ExecContext(ctx, `INSERT INTO link (id, a_device_id, a_interface, a_bond, b_device_id, b_interface,
		b_bond, source, confidence, evidence, sources, status, missing_cycles, speed_mbps, first_seen, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'manual', ?, '["added by hand"]', '["manual"]', 'up', 0, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET source = 'manual', confidence = excluded.confidence, evidence = excluded.evidence,
		sources = excluded.sources, status = 'up', missing_cycles = 0, speed_mbps = excluded.speed_mbps, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`,
		id, ea.DeviceID, ea.Interface, ea.Bond, eb.DeviceID, eb.Interface, eb.Bond, model.ConfManual, speedMbps, ts(now), ts(now)); err != nil {
		return "", fmt.Errorf("store: add link: %w", err)
	}
	label := func(e model.Endpoint) string {
		if e.Interface == "" {
			return names[e.DeviceID]
		}
		return names[e.DeviceID] + " " + e.Interface
	}
	_, err := insertEvents(ctx, tx, []model.Event{{TS: now, Kind: model.EventLinkAdded, DeviceID: a.DeviceID, LinkID: id,
		Summary: fmt.Sprintf("cable added by hand: %s ↔ %s", label(ea), label(eb)),
		After:   map[string]any{"a": ea, "b": eb, "source": model.LinkManual}}})
	return id, err
}

// DeleteManualLink removes a cable added by hand.
func (s *Store) DeleteManualLink(ctx context.Context, id string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var src, a, ai, b, bi string
		err := tx.QueryRowContext(ctx, `SELECT source, a_device_id, a_interface, b_device_id, b_interface FROM link WHERE id = ?`,
			id).Scan(&src, &a, &ai, &b, &bi)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if src != string(model.LinkManual) {
			return ErrNotManual
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM link WHERE id = ?`, id); err != nil {
			return fmt.Errorf("store: delete link: %w", err)
		}
		// Devices put behind a manual unmanaged switch by this cable's MAC table
		// go with it (rebuilt next cycle from any cable it still has).
		if _, err := tx.ExecContext(ctx, `DELETE FROM link WHERE source = 'fdb' AND (a_device_id IN (?, ?) OR b_device_id IN (?, ?))
			AND EXISTS (SELECT 1 FROM device WHERE source = 'manual' AND kind = 'unmanaged'
			            AND id IN (link.a_device_id, link.b_device_id))`, a, b, a, b); err != nil {
			return fmt.Errorf("store: delete link: %w", err)
		}
		_, err = insertEvents(ctx, tx, []model.Event{{TS: time.Now(), Kind: model.EventLinkRemoved, DeviceID: a, LinkID: id,
			Summary: "cable removed by hand",
			Before:  map[string]any{"a": model.Endpoint{DeviceID: a, Interface: ai}, "b": model.Endpoint{DeviceID: b, Interface: bi}}}})
		return err
	})
}

// --- suggestions ---

// Suggestion states.
const (
	SuggestionOpen      = "open"
	SuggestionDismissed = "dismissed"
	SuggestionAccepted  = "accepted"
)

// Suggestion is a stored unmanaged-switch suggestion.
type Suggestion struct {
	ID          string    `json:"id"`
	DeviceID    string    `json:"device_id"`
	Port        string    `json:"port"`
	State       string    `json:"state"`
	Devices     []string  `json:"devices"`
	Unknown     int       `json:"unknown"`
	MACs        []string  `json:"macs"`
	Evidence    string    `json:"evidence"`
	Present     bool      `json:"present"`
	UnmanagedID string    `json:"unmanaged_device_id,omitempty"`
	FirstSeen   time.Time `json:"first_seen"`
	LastSeen    time.Time `json:"last_seen"`
	DecidedAt   time.Time `json:"decided_at,omitzero"`
}

// SuggestionID is a suggestion's stable ID (one per switch port).
func SuggestionID(deviceID, port string) string {
	h := sha256.Sum256([]byte(deviceID + "|" + port))
	return "sug_" + hex.EncodeToString(h[:6])
}

// saveSuggestions writes the cycle's suggestions. Open ones that no longer
// qualify are removed; dismissed / accepted ones are kept (marked absent).
func saveSuggestions(ctx context.Context, tx *sql.Tx, list []correlate.Suggestion, known map[string]bool) error {
	now := ts(time.Now())
	keep := map[string]bool{}
	for _, sg := range list {
		if !known[sg.DeviceID] {
			continue
		}
		devs := []string{}
		for _, d := range sg.Devices {
			if known[d] {
				devs = append(devs, d)
			}
		}
		id := SuggestionID(sg.DeviceID, sg.Port)
		keep[id] = true
		if _, err := tx.ExecContext(ctx, `INSERT INTO suggestion (id, device_id, port, devices, unknown, macs, evidence,
			present, first_seen, last_seen) VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?)
			ON CONFLICT (id) DO UPDATE SET devices = excluded.devices, unknown = excluded.unknown, macs = excluded.macs,
			evidence = excluded.evidence, present = 1, last_seen = excluded.last_seen`,
			id, sg.DeviceID, sg.Port, js(devs), sg.Unknown, js(sg.MACs), sg.Evidence, now, now); err != nil {
			return fmt.Errorf("store: suggestion: %w", err)
		}
	}
	drop, absent, err := staleSuggestions(ctx, tx, keep)
	if err != nil {
		return err
	}
	for _, id := range drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM suggestion WHERE id = ?`, id); err != nil {
			return err
		}
	}
	for _, id := range absent {
		if _, err := tx.ExecContext(ctx, `UPDATE suggestion SET present = 0 WHERE id = ?`, id); err != nil {
			return err
		}
	}
	return nil
}

// staleSuggestions: present rows not in keep — open ones to delete, decided ones to mark absent.
func staleSuggestions(ctx context.Context, tx *sql.Tx, keep map[string]bool) (drop, absent []string, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, state FROM suggestion WHERE present = 1`)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, state string
		if err := rows.Scan(&id, &state); err != nil {
			return nil, nil, err
		}
		if keep[id] {
			continue
		}
		if state == SuggestionOpen {
			drop = append(drop, id)
		} else {
			absent = append(absent, id)
		}
	}
	return drop, absent, rows.Err()
}

// Suggestions lists suggestions: open ones by default, every state with all.
func (s *Store) Suggestions(ctx context.Context, all bool) ([]Suggestion, error) {
	q := `SELECT id, device_id, port, state, devices, unknown, macs, evidence, present,
		COALESCE(unmanaged_device_id, ''), first_seen, last_seen, COALESCE(decided_at, '') FROM suggestion`
	if !all {
		q += ` WHERE state = 'open' AND present = 1`
	}
	q += ` ORDER BY first_seen, id`
	var out []Suggestion
	err := s.each(ctx, "suggestions", q, func(rows *sql.Rows) error {
		var x Suggestion
		var devs, macs, first, last, decided string
		var present int
		if err := rows.Scan(&x.ID, &x.DeviceID, &x.Port, &x.State, &devs, &x.Unknown, &macs, &x.Evidence, &present,
			&x.UnmanagedID, &first, &last, &decided); err != nil {
			return err
		}
		_ = json.Unmarshal([]byte(devs), &x.Devices)
		_ = json.Unmarshal([]byte(macs), &x.MACs)
		x.Present = present == 1
		x.FirstSeen, x.LastSeen = parseTS(first), parseTS(last)
		if decided != "" {
			x.DecidedAt = parseTS(decided)
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

func suggestion(ctx context.Context, tx *sql.Tx, id string) (Suggestion, error) {
	var x Suggestion
	var present int
	err := tx.QueryRowContext(ctx, `SELECT id, device_id, port, state, present FROM suggestion WHERE id = ?`, id).
		Scan(&x.ID, &x.DeviceID, &x.Port, &x.State, &present)
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	x.Present = present == 1
	return x, err
}

// DismissSuggestion hides a suggestion for good (restore = true opens it again).
func (s *Store) DismissSuggestion(ctx context.Context, id string, restore bool) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		x, err := suggestion(ctx, tx, id)
		if err != nil {
			return err
		}
		from, to := SuggestionOpen, SuggestionDismissed
		if restore {
			from, to = SuggestionDismissed, SuggestionOpen
		}
		if x.State != from {
			return fmt.Errorf("%w: the suggestion is %s", ErrConflict, x.State)
		}
		_, err = tx.ExecContext(ctx, `UPDATE suggestion SET state = ?, decided_at = ? WHERE id = ?`, to, ts(time.Now()), id)
		return err
	})
}

// AcceptSuggestion turns a suggestion into a manual unmanaged switch cabled
// to the suggested port (name "" = a default), in one transaction. It
// returns the new device's ID.
// in is what the user said it is: a name and a model, both optional.
func (s *Store) AcceptSuggestion(ctx context.Context, id string, in ManualDevice) (string, error) {
	dev := newDeviceID()
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		x, err := suggestion(ctx, tx, id)
		if err != nil {
			return err
		}
		if x.State != SuggestionOpen || !x.Present {
			return fmt.Errorf("%w: the suggestion is %s", ErrConflict, map[bool]string{true: x.State, false: "no longer current"}[x.Present])
		}
		var sw string
		if err := tx.QueryRowContext(ctx, `SELECT CASE WHEN name <> '' THEN name ELSE id END FROM device WHERE id = ?`,
			x.DeviceID).Scan(&sw); err != nil {
			return err
		}
		if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
			in.Name = "Unmanaged switch (" + sw + " " + x.Port + ")"
		}
		if err := in.clean(); err != nil {
			return err
		}
		now := time.Now()
		if err := addManualDevice(ctx, tx, dev, in, now, "accepted suggestion"); err != nil {
			return err
		}
		if _, err := addManualLink(ctx, tx, ManualLinkEnd{DeviceID: x.DeviceID, Interface: x.Port}, ManualLinkEnd{DeviceID: dev}, 0, now); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE suggestion SET state = 'accepted', decided_at = ?, unmanaged_device_id = ? WHERE id = ?`,
			ts(now), dev, id)
		return err
	})
	if err != nil {
		return "", err
	}
	return dev, nil
}
