package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Racks (decision 0019): drawn by the user, never by discovery. Units are
// numbered from the bottom: U1 is the lowest slot.

// MaxRackUnits is the tallest rack that can be drawn.
const MaxRackUnits = 60

// RackWidths are the rack widths in inches: a standard rack or a 10" mini rack.
var RackWidths = []int{19, 10}

// RackItemKinds are the hardware types a rack item can be. Any of them may
// link to an inventory device.
var RackItemKinds = []string{"server", "storage", "switch", "router", "patch", "ups", "battery", "pdu",
	"kvm", "console", "shelf", "cable", "blank", "fan", "computer", "other"}

// Rack is a rack and everything mounted in it, bottom first.
type Rack struct {
	ID    int64      `json:"id"`
	Name  string     `json:"name"`
	Units int        `json:"units"`
	Width int        `json:"width"`
	Items []RackItem `json:"items"`
}

// RackItem is one thing in a rack, filling Position .. Position+Height-1.
type RackItem struct {
	ID       int64  `json:"id"`
	RackID   int64  `json:"rack_id"`
	Kind     string `json:"kind"`
	DeviceID string `json:"device_id,omitempty"`
	Label    string `json:"label,omitempty"`
	Model    string `json:"model,omitempty"`
	Preset   string `json:"preset,omitempty"`
	Ports    int    `json:"ports,omitempty"`
	Position int    `json:"position"`
	Height   int    `json:"height"`
}

func cleanRack(name string, units, width int) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", fmt.Errorf("%w: a rack needs a name", ErrInvalid)
	case utf8.RuneCountInString(name) > 80:
		return "", fmt.Errorf("%w: rack name: at most 80 characters", ErrInvalid)
	case units < 1 || units > MaxRackUnits:
		return "", fmt.Errorf("%w: a rack has 1 to %d units", ErrInvalid, MaxRackUnits)
	case !slices.Contains(RackWidths, width):
		return "", fmt.Errorf("%w: a rack is 19 or 10 inches wide", ErrInvalid)
	}
	return name, nil
}

// Racks returns every rack (oldest first) with its items (lowest first).
func (s *Store) Racks(ctx context.Context) ([]Rack, error) {
	out := []Rack{}
	idx := map[int64]int{}
	err := s.each(ctx, "rack", `SELECT id, name, units, width FROM rack ORDER BY id`, func(rows *sql.Rows) error {
		var r Rack
		if err := rows.Scan(&r.ID, &r.Name, &r.Units, &r.Width); err != nil {
			return err
		}
		r.Items = []RackItem{}
		idx[r.ID] = len(out)
		out = append(out, r)
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "rack_item", `SELECT id, rack_id, kind, coalesce(device_id, ''), label, model, preset, ports, position, height
		FROM rack_item ORDER BY rack_id, position`, func(rows *sql.Rows) error {
		var it RackItem
		if err := rows.Scan(&it.ID, &it.RackID, &it.Kind, &it.DeviceID, &it.Label, &it.Model, &it.Preset, &it.Ports, &it.Position, &it.Height); err != nil {
			return err
		}
		if i, ok := idx[it.RackID]; ok {
			out[i].Items = append(out[i].Items, it)
		}
		return nil
	})
	return out, err
}

func rackConflict(err error, name string) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: rack.name") {
		return fmt.Errorf("%w: there is already a rack called %q", ErrConflict, name)
	}
	return err
}

// AddRack draws a new, empty rack and returns its ID.
func (s *Store) AddRack(ctx context.Context, name string, units, width int) (int64, error) {
	name, err := cleanRack(name, units, width)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO rack (name, units, width) VALUES (?, ?, ?)`, name, units, width)
	if err != nil {
		return 0, rackConflict(fmt.Errorf("store: add rack: %w", err), name)
	}
	return res.LastInsertId()
}

// UpdateRack renames or resizes a rack. It can't shrink below what's mounted.
func (s *Store) UpdateRack(ctx context.Context, id int64, name string, units, width int) error {
	name, err := cleanRack(name, units, width)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var top sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT max(position + height - 1) FROM rack_item WHERE rack_id = ?`, id).Scan(&top); err != nil {
			return err
		}
		if top.Valid && int(top.Int64) > units {
			return fmt.Errorf("%w: something is mounted at U%d; move it before making the rack %dU", ErrConflict, top.Int64, units)
		}
		res, err := tx.ExecContext(ctx, `UPDATE rack SET name = ?, units = ?, width = ? WHERE id = ?`, name, units, width, id)
		if err != nil {
			return rackConflict(fmt.Errorf("store: update rack: %w", err), name)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// DeleteRack removes a rack and unmounts everything in it.
func (s *Store) DeleteRack(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM rack WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete rack: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// checkSpace returns an error unless position .. position+height-1 fits in
// the rack and is free (ignoring item except).
func checkSpace(ctx context.Context, tx *sql.Tx, rackID int64, position, height int, except int64) error {
	var units int
	var name string
	if err := tx.QueryRowContext(ctx, `SELECT units, name FROM rack WHERE id = ?`, rackID).Scan(&units, &name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: no such rack", ErrInvalid)
		}
		return err
	}
	if height < 1 || height > MaxRackUnits {
		return fmt.Errorf("%w: height must be 1 to %d U", ErrInvalid, MaxRackUnits)
	}
	if position < 1 || position+height-1 > units {
		return fmt.Errorf("%w: U%d–U%d doesn't fit in %s (%dU)", ErrInvalid, position, position+height-1, name, units)
	}
	var lo, hi int
	var label, model, kind, dev string
	err := tx.QueryRowContext(ctx, `SELECT i.position, i.position + i.height - 1, i.label, i.model, i.kind, coalesce(d.name, '')
		FROM rack_item i LEFT JOIN device d ON d.id = i.device_id
		WHERE i.rack_id = ? AND i.id != ? AND i.position <= ? AND i.position + i.height - 1 >= ?
		ORDER BY i.position LIMIT 1`, rackID, except, position+height-1, position).Scan(&lo, &hi, &label, &model, &kind, &dev)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	what := kind
	for _, s := range []string{model, dev, label} {
		if s != "" {
			what = s
		}
	}
	return fmt.Errorf("%w: %s already fills U%d–U%d", ErrConflict, what, lo, hi)
}

var presetSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func cleanItem(it *RackItem) error {
	it.Label = strings.TrimSpace(it.Label)
	it.Model = strings.TrimSpace(it.Model)
	switch {
	case utf8.RuneCountInString(it.Label) > 80:
		return fmt.Errorf("%w: label: at most 80 characters", ErrInvalid)
	case utf8.RuneCountInString(it.Model) > 120:
		return fmt.Errorf("%w: model: at most 120 characters", ErrInvalid)
	case !slices.Contains(RackItemKinds, it.Kind):
		return fmt.Errorf("%w: kind must be one of %s", ErrInvalid, strings.Join(RackItemKinds, ", "))
	case it.Preset != "" && !presetSlug.MatchString(it.Preset):
		return fmt.Errorf("%w: preset: lowercase letters, digits and dashes", ErrInvalid)
	case it.Ports < 0 || it.Ports > 96:
		return fmt.Errorf("%w: ports: 0 to 96", ErrInvalid)
	}
	return nil
}

// checkDevice refuses an unknown device or one already mounted elsewhere.
func checkDevice(ctx context.Context, tx *sql.Tx, deviceID string, except int64) error {
	if deviceID == "" {
		return nil
	}
	var rack string
	err := tx.QueryRowContext(ctx, `SELECT r.name FROM rack_item i JOIN rack r ON r.id = i.rack_id
		WHERE i.device_id = ? AND i.id != ?`, deviceID, except).Scan(&rack)
	if err == nil {
		return fmt.Errorf("%w: that device is already mounted in %s", ErrConflict, rack)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device WHERE id = ?`, deviceID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: no such device", ErrInvalid)
	}
	return nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// AddRackItem mounts a piece of hardware and returns its ID.
func (s *Store) AddRackItem(ctx context.Context, it RackItem) (int64, error) {
	if err := cleanItem(&it); err != nil {
		return 0, err
	}
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := checkDevice(ctx, tx, it.DeviceID, 0); err != nil {
			return err
		}
		if err := checkSpace(ctx, tx, it.RackID, it.Position, it.Height, 0); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO rack_item (rack_id, kind, device_id, label, model, preset, ports, position, height)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, it.RackID, it.Kind, nullable(it.DeviceID), it.Label, it.Model, it.Preset, it.Ports, it.Position, it.Height)
		if err != nil {
			return fmt.Errorf("store: add rack item: %w", err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateRackItem replaces everything about an item: where it is (also another
// rack), what it is and which device it shows.
func (s *Store) UpdateRackItem(ctx context.Context, id int64, it RackItem) error {
	if err := cleanItem(&it); err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM rack_item WHERE id = ?`, id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		if err := checkDevice(ctx, tx, it.DeviceID, id); err != nil {
			return err
		}
		if err := checkSpace(ctx, tx, it.RackID, it.Position, it.Height, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE rack_item SET rack_id = ?, kind = ?, device_id = ?, label = ?, model = ?, preset = ?,
			ports = ?, position = ?, height = ? WHERE id = ?`,
			it.RackID, it.Kind, nullable(it.DeviceID), it.Label, it.Model, it.Preset, it.Ports, it.Position, it.Height, id)
		return err
	})
}

// DeleteRackItem unmounts an item.
func (s *Store) DeleteRackItem(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM rack_item WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete rack item: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CableColors are the patch cord colors.
var CableColors = []string{"blue", "yellow", "green", "red", "orange", "purple", "pink", "aqua", "white", "grey", "black"}

// CableMedia are the cable types ("" = not said; the UI guesses from the ports).
var CableMedia = []string{"", "copper", "fiber", "dac"}

// RackCable is a cable from a drawn port (A) to another drawn port, in any
// rack, or out of the rack (B empty, Exit says where it goes). LinkID ties it
// to the discovered link it carries.
type RackCable struct {
	ID        int64  `json:"id"`
	AItem     int64  `json:"a_item"`
	APort     string `json:"a_port"`
	BItem     int64  `json:"b_item,omitempty"`
	BPort     string `json:"b_port,omitempty"`
	Exit      string `json:"exit,omitempty"`
	Color     string `json:"color"`
	Label     string `json:"label,omitempty"`
	Media     string `json:"media,omitempty"`
	SpeedMbps int    `json:"speed_mbps,omitempty"`
	LinkID    string `json:"link_id,omitempty"`
	// JackID / JackPort: the wall jack (a floor item) this cable runs to
	// when it leaves the rack (M23); Exit then names the jack.
	JackID   int64 `json:"jack_id,omitempty"`
	JackPort int   `json:"jack_port,omitempty"`
}

// RackCables returns every rack cable.
func (s *Store) RackCables(ctx context.Context) ([]RackCable, error) {
	out := []RackCable{}
	err := s.each(ctx, "rack_cable", `SELECT id, a_item, a_port, coalesce(b_item, 0), b_port, exit, color, label, media, speed_mbps, link_id,
		coalesce(jack_id, 0), jack_port FROM rack_cable ORDER BY id`, func(rows *sql.Rows) error {
		var c RackCable
		if err := rows.Scan(&c.ID, &c.AItem, &c.APort, &c.BItem, &c.BPort, &c.Exit, &c.Color, &c.Label, &c.Media, &c.SpeedMbps, &c.LinkID,
			&c.JackID, &c.JackPort); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	})
	return out, err
}

// CableLook is what can change on a cable: its looks, where it leaves to
// and, to replug it, either end's port ("" = keep).
type CableLook struct {
	Color     string `json:"color"`
	Label     string `json:"label"`
	Media     string `json:"media"`
	SpeedMbps int    `json:"speed_mbps"`
	Exit      string `json:"exit"`
	APort     string `json:"a_port,omitempty"`
	BPort     string `json:"b_port,omitempty"`
	// BItem moves the far end to another item (with BPort); Leaves unplugs it
	// there and makes the cable leave the rack (with Exit). Neither: it stays.
	BItem  int64 `json:"b_item,omitempty"`
	Leaves bool  `json:"leaves,omitempty"`
}

func (l *CableLook) clean() error {
	l.Label = strings.TrimSpace(l.Label)
	l.Exit = strings.TrimSpace(l.Exit)
	l.APort = strings.TrimSpace(l.APort)
	l.BPort = strings.TrimSpace(l.BPort)
	if l.Color == "" {
		l.Color = "blue"
	}
	switch {
	case !slices.Contains(CableColors, l.Color):
		return fmt.Errorf("%w: color must be one of %s", ErrInvalid, strings.Join(CableColors, ", "))
	case !slices.Contains(CableMedia, l.Media):
		return fmt.Errorf("%w: media must be copper, fiber or dac", ErrInvalid)
	case l.SpeedMbps < 0 || l.SpeedMbps > 1000000:
		return fmt.Errorf("%w: speed_mbps out of range", ErrInvalid)
	case utf8.RuneCountInString(l.Label) > 80 || utf8.RuneCountInString(l.Exit) > 80:
		return fmt.Errorf("%w: label and exit: at most 80 characters", ErrInvalid)
	case len(l.APort) > 64 || len(l.BPort) > 64:
		return fmt.Errorf("%w: port: at most 64 characters", ErrInvalid)
	}
	return nil
}

// portTaken reports a port that already has a cable on either end (other
// than cable except).
func portTaken(ctx context.Context, tx *sql.Tx, item int64, port string, except int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM rack_cable WHERE id != ? AND ((a_item = ? AND a_port = ?) OR (b_item = ? AND b_port = ?))`,
		except, item, port, item, port).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: port %s already has a cable", ErrConflict, port)
	}
	return nil
}

func itemExists(ctx context.Context, tx *sql.Tx, id int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM rack_item WHERE id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: no such item", ErrInvalid)
	}
	return nil
}

func addCable(ctx context.Context, tx *sql.Tx, c RackCable) (int64, error) {
	look := CableLook{Color: c.Color, Label: c.Label, Media: c.Media, SpeedMbps: c.SpeedMbps, Exit: c.Exit}
	if err := look.clean(); err != nil {
		return 0, err
	}
	c.APort, c.BPort, c.LinkID = strings.TrimSpace(c.APort), strings.TrimSpace(c.BPort), strings.TrimSpace(c.LinkID)
	switch {
	case c.APort == "" || len(c.APort) > 64 || len(c.BPort) > 64 || len(c.LinkID) > 128:
		return 0, fmt.Errorf("%w: a cable needs a port on its first end", ErrInvalid)
	case (c.BItem == 0) != (c.BPort == ""):
		return 0, fmt.Errorf("%w: the second end needs an item and a port, or neither (the cable leaves the rack)", ErrInvalid)
	case c.BItem == 0 && look.Exit == "":
		return 0, fmt.Errorf("%w: say where a cable that leaves the rack goes", ErrInvalid)
	case c.AItem == c.BItem && c.APort == c.BPort:
		return 0, fmt.Errorf("%w: a cable needs two different ports", ErrInvalid)
	}
	if err := itemExists(ctx, tx, c.AItem); err != nil {
		return 0, err
	}
	if err := portTaken(ctx, tx, c.AItem, c.APort, 0); err != nil {
		return 0, err
	}
	var b any
	if c.BItem != 0 {
		if err := itemExists(ctx, tx, c.BItem); err != nil {
			return 0, err
		}
		if err := portTaken(ctx, tx, c.BItem, c.BPort, 0); err != nil {
			return 0, err
		}
		b = c.BItem
		look.Exit = ""
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO rack_cable (a_item, a_port, b_item, b_port, exit, color, label, media, speed_mbps, link_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, c.AItem, c.APort, b, c.BPort, look.Exit, look.Color, look.Label, look.Media, look.SpeedMbps, c.LinkID)
	if err != nil {
		return 0, fmt.Errorf("store: add rack cable: %w", err)
	}
	return res.LastInsertId()
}

// AddRackCable plugs a cable. A port takes one cable; B may be another rack's
// item or nothing (the cable leaves the rack: Exit names where to).
func (s *Store) AddRackCable(ctx context.Context, c RackCable) (int64, error) {
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = addCable(ctx, tx, c)
		return err
	})
	return id, err
}

// AddRackRoute plugs every cable of a route (e.g. switch → patch panel front,
// panel back → out of the rack) in one transaction: all or none.
func (s *Store) AddRackRoute(ctx context.Context, cs []RackCable) ([]int64, error) {
	if len(cs) == 0 || len(cs) > 8 {
		return nil, fmt.Errorf("%w: a route has 1 to 8 cables", ErrInvalid)
	}
	ids := make([]int64, 0, len(cs))
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		for i, c := range cs {
			id, err := addCable(ctx, tx, c)
			if err != nil {
				return fmt.Errorf("cable %d: %w", i+1, err)
			}
			ids = append(ids, id)
		}
		return nil
	})
	return ids, err
}

// DeleteRackRoute removes every cable that carries a discovered link.
func (s *Store) DeleteRackRoute(ctx context.Context, linkID string) (int64, error) {
	if strings.TrimSpace(linkID) == "" {
		return 0, fmt.Errorf("%w: which link?", ErrInvalid)
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM rack_cable WHERE link_id = ?`, linkID)
	if err != nil {
		return 0, fmt.Errorf("store: delete rack route: %w", err)
	}
	return res.RowsAffected()
}

// UpdateRackCable changes a cable's color, label, type, speed, where it
// leaves to and, given a port, replugs that end on the same item.
func (s *Store) UpdateRackCable(ctx context.Context, id int64, l CableLook) error {
	if err := l.clean(); err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var aItem int64
		var aPort, bPort string
		var b sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT a_item, a_port, b_item, b_port FROM rack_cable WHERE id = ?`, id).Scan(&aItem, &aPort, &b, &bPort); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if l.BItem != 0 && l.Leaves {
			return fmt.Errorf("%w: the far end goes to an item or out of the rack, not both", ErrInvalid)
		}
		switch {
		case l.BItem != 0: // plug the far end in somewhere (else)
			if l.BPort == "" {
				return fmt.Errorf("%w: say which port the far end goes into", ErrInvalid)
			}
			if err := itemExists(ctx, tx, l.BItem); err != nil {
				return err
			}
			if !b.Valid || b.Int64 != l.BItem {
				bPort = "" // a different item: its port is new
			}
			b = sql.NullInt64{Int64: l.BItem, Valid: true}
		case l.Leaves:
			b, bPort, l.BPort = sql.NullInt64{}, "", ""
		}
		if b.Valid {
			l.Exit = ""
		} else if l.Exit == "" {
			return fmt.Errorf("%w: say where a cable that leaves the rack goes", ErrInvalid)
		}
		if l.APort == "" {
			l.APort = aPort
		}
		if l.BPort == "" || !b.Valid {
			l.BPort = bPort
		}
		if l.APort != aPort {
			if err := portTaken(ctx, tx, aItem, l.APort, id); err != nil {
				return err
			}
		}
		if b.Valid && l.BPort != bPort {
			if err := portTaken(ctx, tx, b.Int64, l.BPort, id); err != nil {
				return err
			}
		}
		if b.Valid && b.Int64 == aItem && l.APort == l.BPort {
			return fmt.Errorf("%w: a cable needs two different ports", ErrInvalid)
		}
		var bItem any
		if b.Valid {
			bItem = b.Int64
		}
		// A cable plugged in at both ends no longer runs to a wall jack (M23).
		_, err := tx.ExecContext(ctx, `UPDATE rack_cable SET color = ?, label = ?, media = ?, speed_mbps = ?, exit = ?, a_port = ?, b_item = ?, b_port = ?,
			jack_id = CASE WHEN ? THEN NULL ELSE jack_id END, jack_port = CASE WHEN ? THEN 0 ELSE jack_port END WHERE id = ?`,
			l.Color, l.Label, l.Media, l.SpeedMbps, l.Exit, l.APort, bItem, l.BPort, b.Valid, b.Valid, id)
		return err
	})
}

// DeleteRackCable unplugs a cable.
func (s *Store) DeleteRackCable(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM rack_cable WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete rack cable: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
