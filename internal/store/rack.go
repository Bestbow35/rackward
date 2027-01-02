package store

import (
	"cmp"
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
//
// A media box (decision 0154) is a rack of the form "box": its units are the
// numbered holes of the backboard, hole 1 lowest. An item there lies flat or
// stands upright, at the left, middle or right, and takes one to three thirds of
// the box's width: what takes different thirds can share holes.
//
// DIN rails on a wall or in a control panel (decision 0195) are a rack of the
// form "din": its units are the rails, rail 1 lowest. Each rail is there from the
// start as an item of the kind "shelf" that can't be moved away or removed, and
// what is clipped on it stands on that shelf.

// MaxRackUnits is the tallest rack that can be drawn.
const MaxRackUnits = 60

// RackWidths are the rack widths in inches: a standard rack or a 10" mini rack.
var RackWidths = []int{19, 10}

// RackItemKinds are the hardware types a rack item can be. Any of them may
// link to an inventory device.
var RackItemKinds = []string{"server", "storage", "switch", "router", "patch", "ups", "battery", "pdu",
	"kvm", "console", "shelf", "cable", "blank", "fan", "computer", "other"}

// BoxForm is the Form of a media box. Its Units are holes, at most MaxRackUnits.
const BoxForm = "box"

// DINForm is the Form of DIN rails. Its Units are rails, at most MaxRails.
const DINForm = "din"

// MaxRails is the most DIN rails one drawing has.
const MaxRails = 12

// railPreset is how a DIN rail is drawn (web/src/hardware.ts).
const railPreset = "din-rail"

// BoxMounts are the ways an item sits in a media box: lying flat, or upright.
var BoxMounts = []string{"", "upright"}

// BoxAcross are the places across a media box; "" is the middle.
var BoxAcross = []string{"", "left", "right"}

// columns are the thirds of a box's width an item takes, as bits from the left.
// Two thirds in the middle reach into all three.
func (it RackItem) columns() int {
	switch {
	case it.Cols >= 3 || (it.Cols == 2 && it.Across == ""):
		return 0b111
	case it.Cols == 2 && it.Across == "left":
		return 0b011
	case it.Cols == 2:
		return 0b110
	case it.Across == "left":
		return 0b001
	case it.Across == "right":
		return 0b100
	}
	return 0b010
}

// Rack is a rack and everything mounted in it, bottom first.
type Rack struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Units int    `json:"units"`
	Width int    `json:"width"`          // of a rack; a box ignores it
	Form  string `json:"form,omitempty"` // "" = a rack, "box" = a media box, "din" = DIN rails
	// RoomID is the room it stands in (decision 0215), 0 = not said.
	RoomID int64      `json:"room_id,omitempty"`
	Items  []RackItem `json:"items"`
}

// Box reports a media box.
func (r Rack) Box() bool { return r.Form == BoxForm }

// DIN reports DIN rails.
func (r Rack) DIN() bool { return r.Form == DINForm }

// Spot is where an item is in short: "U4", or as Where says it when that isn't counted in U.
func (r Rack) Spot(it RackItem) string {
	if r.Form == "" {
		return fmt.Sprintf("U%d", it.Position)
	}
	return r.Where(it)
}

// Where says where an item is: "U4", "U4–U5", in a box "holes 1–9, left side", or on DIN rails "rail 2".
func (r Rack) Where(it RackItem) string {
	if r.DIN() {
		return fmt.Sprintf("rail %d", it.Position)
	}
	top := it.Position + it.Height - 1
	if !r.Box() {
		if it.Height > 1 {
			return fmt.Sprintf("U%d–U%d", it.Position, top)
		}
		return fmt.Sprintf("U%d", it.Position)
	}
	out := fmt.Sprintf("hole %d", it.Position)
	if it.Height > 1 {
		out = fmt.Sprintf("holes %d–%d", it.Position, top)
	}
	switch {
	case it.Kind == "shelf": // from side to side
	case it.Across != "":
		out += ", " + it.Across + " side"
	case it.Cols == 1:
		out += ", middle"
	}
	return out
}

// RackSides are the rails an item can be screwed to.
var RackSides = []string{"front", "rear"}

// halfDepth are the kinds that leave the other side of the rack free, unless
// the item says otherwise.
var halfDepth = []string{"switch", "router", "patch", "pdu", "kvm", "cable", "blank", "fan", "other"}

// shelfKinds can hold other items: a shelf, a mini PC shelf, a Raspberry Pi mount.
var shelfKinds = []string{"shelf", "computer", "other"}

// MaxOnShelf is the most things one shelf holds.
const MaxOnShelf = 12

// RackItem is one thing in a rack, filling Position .. Position+Height-1. One
// that stands on a shelf (ShelfID) has the shelf's rack, position, height and
// side, so whoever asks where it is gets the right answer; it takes no room of
// its own: skip it when counting units.
//
// Gear in a room (decision 0215) has a RoomID instead of a RackID, and no
// position, side or shelf; Spot says where in the room ("TV stand").
type RackItem struct {
	ID       int64  `json:"id"`
	RackID   int64  `json:"rack_id"`
	RoomID   int64  `json:"room_id,omitempty"`
	Spot     string `json:"spot,omitempty"`
	Kind     string `json:"kind"`
	DeviceID string `json:"device_id,omitempty"`
	Label    string `json:"label,omitempty"`
	PanelID  string `json:"panel_id,omitempty"` // printed before each patch panel port number
	Model    string `json:"model,omitempty"`
	Preset   string `json:"preset,omitempty"`
	Ports    int    `json:"ports,omitempty"`
	Position int    `json:"position"`
	Height   int    `json:"height"`
	ShelfID  int64  `json:"shelf_id,omitempty"`
	Slot     int    `json:"slot,omitempty"`  // its place on the shelf, 0 = left
	Side     string `json:"side,omitempty"`  // front (or "") or rear
	Depth    string `json:"depth,omitempty"` // full, half or "" = by kind
	// Orientation is a display override for items on shelves in 10- or 19-inch racks.
	Orientation string `json:"orientation,omitempty"`
	// A media box's (decision 0154). Mount: "" = lying flat, or "upright". Across: "left", "right" or "" = the
	// middle. Cols: the thirds of the width it takes, 1–3 (0 = the usual: two flat, one upright). Edge: where its
	// ports face, "" = the usual (up, or toward the middle when upright).
	Mount  string `json:"mount,omitempty"`
	Across string `json:"across,omitempty"`
	Cols   int    `json:"cols,omitempty"`
	Edge   string `json:"edge,omitempty"`
	// Gear is the exact model (decision 0119); a linked device's own model goes first. Parts are its add-ons, slot → part.
	Gear  string            `json:"gear,omitempty"`
	Parts map[string]string `json:"parts,omitempty"`
}

// FullDepth reports an item that also blocks the other side of the rack.
func (it RackItem) FullDepth() bool {
	if it.Depth != "" {
		return it.Depth == "full"
	}
	return !slices.Contains(halfDepth, it.Kind)
}

func (it RackItem) name() string {
	return cmp.Or(it.Label, it.Model, it.Kind)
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
	err := s.each(ctx, "rack", `SELECT id, name, units, width, form, coalesce(room_id, 0) FROM rack ORDER BY id`, func(rows *sql.Rows) error {
		var r Rack
		if err := rows.Scan(&r.ID, &r.Name, &r.Units, &r.Width, &r.Form, &r.RoomID); err != nil {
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
	err = s.eachItem(ctx, `rack_id IS NOT NULL ORDER BY rack_id, position, shelf_id IS NOT NULL, shelf_id, slot, id`, func(it RackItem) {
		if i, ok := idx[it.RackID]; ok {
			out[i].Items = append(out[i].Items, it)
		}
	})
	return out, err
}

// eachItem reads the rack items that match a WHERE clause (a constant).
func (s *Store) eachItem(ctx context.Context, where string, f func(RackItem)) error {
	return s.each(ctx, "rack_item", `SELECT id, coalesce(rack_id, 0), coalesce(room_id, 0), spot, kind, coalesce(device_id, ''), label, model, preset, ports, position, height,
		coalesce(shelf_id, 0), slot, side, depth, gear, parts, mount, across, cols, edge, orientation, panel_id FROM rack_item WHERE `+where, func(rows *sql.Rows) error {
		var it RackItem
		var parts string
		if err := rows.Scan(&it.ID, &it.RackID, &it.RoomID, &it.Spot, &it.Kind, &it.DeviceID, &it.Label, &it.Model, &it.Preset, &it.Ports, &it.Position, &it.Height,
			&it.ShelfID, &it.Slot, &it.Side, &it.Depth, &it.Gear, &parts, &it.Mount, &it.Across, &it.Cols, &it.Edge, &it.Orientation, &it.PanelID); err != nil {
			return err
		}
		it.Parts = readParts(parts)
		f(it)
		return nil
	})
}

func rackConflict(err error, name string) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: rack.name") {
		return fmt.Errorf("%w: there is already a rack called %q", ErrConflict, name)
	}
	return err
}

// AddRack draws a new, empty rack and returns its ID.
func (s *Store) AddRack(ctx context.Context, name string, units, width int) (int64, error) {
	return s.NewRack(ctx, Rack{Name: name, Units: units, Width: width})
}

// AddBox draws a new, empty media box with that many holes and returns its ID.
func (s *Store) AddBox(ctx context.Context, name string, holes int) (int64, error) {
	return s.NewRack(ctx, Rack{Name: name, Units: holes, Form: BoxForm})
}

// AddDIN draws a wall or control panel with that many empty DIN rails and returns its ID.
func (s *Store) AddDIN(ctx context.Context, name string, rails int) (int64, error) {
	return s.NewRack(ctx, Rack{Name: name, Units: rails, Form: DINForm})
}

var errRails = fmt.Errorf("%w: 1 to %d rails", ErrInvalid, MaxRails)

// layRails gives a DIN drawing its rails: it adds the missing ones and takes away the empty ones past the last.
func layRails(ctx context.Context, tx *sql.Tx, id int64, units int) error {
	var full sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT max(position) FROM rack_item WHERE rack_id = ? AND shelf_id IS NOT NULL`, id).Scan(&full); err != nil {
		return err
	}
	if full.Valid && int(full.Int64) > units {
		return fmt.Errorf("%w: something is clipped on rail %d; move it before removing that rail", ErrConflict, full.Int64)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM rack_item WHERE rack_id = ? AND position > ?`, id, units); err != nil {
		return err
	}
	for rail := 1; rail <= units; rail++ {
		if _, err := tx.ExecContext(ctx, `INSERT INTO rack_item (rack_id, kind, label, model, preset, ports, position, height, slot, side, depth)
			SELECT ?, 'shelf', '', '', ?, 0, ?, 1, 0, 'front', '' WHERE NOT EXISTS (SELECT 1 FROM rack_item WHERE rack_id = ? AND shelf_id IS NULL AND position = ?)`,
			id, railPreset, rail, id, rail); err != nil {
			return fmt.Errorf("store: add rail: %w", err)
		}
	}
	return nil
}

func rackForm(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	var form string
	err := tx.QueryRowContext(ctx, `SELECT form FROM rack WHERE id = ?`, id).Scan(&form)
	return form, err
}

// NewRack draws a new, empty rack, media box or DIN rails (its Form), in a room or not, and returns its ID.
func (s *Store) NewRack(ctx context.Context, r Rack) (int64, error) {
	switch r.Form {
	case "":
	case DINForm, BoxForm:
		if r.Form == DINForm && (r.Units < 1 || r.Units > MaxRails) {
			return 0, errRails
		}
		r.Width = RackWidths[0] // neither has 19" or 10" rails: the column holds the default
	default:
		return 0, fmt.Errorf("%w: form must be empty, box or din", ErrInvalid)
	}
	name, err := cleanRack(r.Name, r.Units, r.Width)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		if r.RoomID != 0 {
			if _, err := roomName(ctx, tx, r.RoomID); err != nil {
				return "", "", err
			}
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO rack (name, units, width, form, room_id) VALUES (?, ?, ?, ?, ?)`, name, r.Units, r.Width, r.Form, nullID(r.RoomID))
		if err != nil {
			return "", "", rackConflict(fmt.Errorf("store: add rack: %w", err), name)
		}
		if id, err = res.LastInsertId(); err == nil && r.Form == DINForm {
			err = layRails(ctx, tx, id, r.Units)
		}
		return "Added " + name, "", err
	})
	return id, err
}

// UpdateRack renames or resizes a rack, and says which room it stands in (0 = none, nil = as it was). It can't shrink
// below what's mounted.
func (s *Store) UpdateRack(ctx context.Context, id int64, name string, units, width int, room *int64) error {
	name, err := cleanRack(name, units, width)
	if err != nil {
		return err
	}
	return s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		var form string
		if err := tx.QueryRowContext(ctx, `SELECT form FROM rack WHERE id = ?`, id).Scan(&form); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", "", ErrNotFound
			}
			return "", "", err
		}
		if form == DINForm {
			if units > MaxRails {
				return "", "", errRails
			}
			if err := layRails(ctx, tx, id, units); err != nil {
				return "", "", err
			}
		}
		var top sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT max(position + height - 1) FROM rack_item WHERE rack_id = ?`, id).Scan(&top); err != nil {
			return "", "", err
		}
		if top.Valid && int(top.Int64) > units {
			if form == BoxForm {
				return "", "", fmt.Errorf("%w: something is mounted at hole %d; move it before making the box %d holes", ErrConflict, top.Int64, units)
			}
			return "", "", fmt.Errorf("%w: something is mounted at U%d; move it before making the rack %dU", ErrConflict, top.Int64, units)
		}
		res, err := tx.ExecContext(ctx, `UPDATE rack SET name = ?, units = ?, width = ? WHERE id = ?`, name, units, width, id)
		if err != nil {
			return "", "", rackConflict(fmt.Errorf("store: update rack: %w", err), name)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "", "", ErrNotFound
		}
		if room != nil {
			if *room != 0 {
				if _, err := roomName(ctx, tx, *room); err != nil {
					return "", "", err
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE rack SET room_id = ? WHERE id = ?`, nullID(*room), id); err != nil {
				return "", "", err
			}
		}
		return "Changed " + name, fmt.Sprintf("rack %d", id), nil
	})
}

// DeleteRack removes a rack and unmounts everything in it.
func (s *Store) DeleteRack(ctx context.Context, id int64) error {
	return s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		var name string
		if err := tx.QueryRowContext(ctx, `DELETE FROM rack WHERE id = ? RETURNING name`, id).Scan(&name); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return "", "", ErrNotFound
			}
			return "", "", fmt.Errorf("store: delete rack: %w", err)
		}
		return "Removed " + name, "", nil
	})
}

// checkSpace returns an error unless the item fits in its rack: inside it, and
// clear of everything on the same side, and of full-depth gear on either. In a
// media box it must be clear of what takes the same third of the width.
func checkSpace(ctx context.Context, tx *sql.Tx, id int64, it *RackItem) error {
	r := Rack{ID: it.RackID}
	if err := tx.QueryRowContext(ctx, `SELECT units, name, form FROM rack WHERE id = ?`, it.RackID).Scan(&r.Units, &r.Name, &r.Form); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if it.RackID == 0 {
				return fmt.Errorf("%w: choose a rack or a room for it", ErrInvalid)
			}
			return fmt.Errorf("%w: no such rack", ErrInvalid)
		}
		return err
	}
	if r.DIN() && (it.Kind != "shelf" || it.Preset != railPreset || it.Height != 1) {
		return fmt.Errorf("%w: in %s things are clipped on a rail: choose which one", ErrInvalid, r.Name)
	}
	if err := settleForm(r, it); err != nil {
		return err
	}
	if it.Height < 1 || it.Height > MaxRackUnits {
		if r.Box() {
			return fmt.Errorf("%w: it must cover 1 to %d holes", ErrInvalid, MaxRackUnits)
		}
		return fmt.Errorf("%w: height must be 1 to %d U", ErrInvalid, MaxRackUnits)
	}
	if it.Position < 1 || it.Position+it.Height-1 > r.Units {
		size := fmt.Sprintf("%dU", r.Units)
		if r.Box() {
			size = fmt.Sprintf("%d holes", r.Units)
		}
		holes := *it
		holes.Across, holes.Cols = "", 0
		return fmt.Errorf("%w: %s doesn't fit in %s (%s)", ErrInvalid, r.Where(holes), r.Name, size)
	}
	rows, err := tx.QueryContext(ctx, `SELECT i.position, i.height, i.label, i.model, i.kind, i.side, i.depth, i.mount, i.across, i.cols, coalesce(d.name, '')
		FROM rack_item i LEFT JOIN device d ON d.id = i.device_id
		WHERE i.rack_id = ? AND i.id != ? AND i.shelf_id IS NULL AND i.position <= ? AND i.position + i.height - 1 >= ?
		ORDER BY i.position`, it.RackID, id, it.Position+it.Height-1, it.Position)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var o RackItem
		var dev string
		if err := rows.Scan(&o.Position, &o.Height, &o.Label, &o.Model, &o.Kind, &o.Side, &o.Depth, &o.Mount, &o.Across, &o.Cols, &dev); err != nil {
			return err
		}
		if r.Box() {
			if o.columns()&it.columns() == 0 {
				continue
			}
		} else if o.Side != it.Side && !o.FullDepth() && !it.FullDepth() {
			continue
		}
		where := ""
		if o.Side != it.Side {
			where = " from the other side"
		}
		return fmt.Errorf("%w: %s already fills %s%s", ErrConflict, cmp.Or(o.Label, dev, o.Model, o.Kind), r.Where(o), where)
	}
	return rows.Err()
}

// settleForm drops what doesn't apply to the kind of rack the item is in: a box
// has no rear or depth, a rack no places across. In a box the ports of something
// lying flat face up or down, those of something upright left or right, and a
// shelf spans it.
func settleForm(r Rack, it *RackItem) error {
	if !r.Box() {
		it.Mount, it.Across, it.Cols, it.Edge = "", "", 0, ""
		return nil
	}
	it.Side, it.Depth = "front", ""
	switch {
	case it.Kind == "shelf":
		it.Mount, it.Across, it.Cols = "", "", 3
	case it.Cols == 0 && it.Mount == "":
		it.Cols = 2
	case it.Cols == 0:
		it.Cols = 1
	}
	ends := []string{"", "top", "bottom"}
	if it.Mount != "" {
		ends = []string{"", "left", "right"}
	}
	if !slices.Contains(ends, it.Edge) {
		return fmt.Errorf("%w: ports of something %s face %s or %s", ErrInvalid, map[bool]string{true: "upright", false: "lying flat"}[it.Mount != ""], ends[1], ends[2])
	}
	return nil
}

// onShelf gives an item its shelf's place, or refuses the shelf.
func onShelf(ctx context.Context, tx *sql.Tx, id int64, it *RackItem) error {
	var sh RackItem
	var above sql.NullInt64
	var form string
	err := tx.QueryRowContext(ctx, `SELECT coalesce(i.rack_id, 0), i.kind, i.label, i.model, i.position, i.height, i.side, i.shelf_id, i.mount, coalesce(r.form, '')
		FROM rack_item i LEFT JOIN rack r ON r.id = i.rack_id WHERE i.id = ?`, it.ShelfID).
		Scan(&sh.RackID, &sh.Kind, &sh.Label, &sh.Model, &sh.Position, &sh.Height, &sh.Side, &above, &sh.Mount, &form)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: no such shelf", ErrInvalid)
	case err != nil:
		return err
	case it.ShelfID == id || sh.RackID == 0 || above.Valid || sh.Mount != "" || !slices.Contains(shelfKinds, sh.Kind):
		return fmt.Errorf("%w: nothing can stand on %s", ErrInvalid, sh.name())
	}
	var on, own int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE shelf_id = ? AND id != ?), count(*) FILTER (WHERE shelf_id = ?) FROM rack_item`,
		it.ShelfID, id, id).Scan(&on, &own); err != nil {
		return err
	}
	if own > 0 {
		return fmt.Errorf("%w: a shelf with things on it can't go on another shelf", ErrInvalid)
	}
	if on >= MaxOnShelf {
		return fmt.Errorf("%w: a shelf holds at most %d things", ErrConflict, MaxOnShelf)
	}
	it.RackID, it.Position, it.Height, it.Side = sh.RackID, sh.Position, sh.Height, sh.Side
	it.Mount, it.Across, it.Cols, it.Edge = "", "", 0, "" // it stands on the shelf, not against the backboard
	if form != "" {
		it.Orientation = "" // DIN rails and media boxes have their own mounting rules
	}
	return nil
}

// settleShelf numbers what is on a shelf 0, 1, 2… in order; id wins its slot.
func settleShelf(ctx context.Context, tx *sql.Tx, shelf, id int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE rack_item SET slot = o.n FROM
		(SELECT id, row_number() OVER (ORDER BY slot, id != ?, id) - 1 AS n FROM rack_item WHERE shelf_id = ?) AS o
		WHERE rack_item.id = o.id AND rack_item.slot != o.n`, id, shelf)
	return err
}

var (
	presetSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	panelID    = regexp.MustCompile(`^[A-Za-z]{1,2}$`)
)

func cleanItem(it *RackItem) error {
	it.PanelID = strings.TrimSpace(it.PanelID)
	it.Label = strings.TrimSpace(it.Label)
	it.Model = strings.TrimSpace(it.Model)
	it.Spot = strings.TrimSpace(it.Spot)
	switch {
	case utf8.RuneCountInString(it.Spot) > 80:
		return fmt.Errorf("%w: where in the room: at most 80 characters", ErrInvalid)
	case utf8.RuneCountInString(it.Label) > 80:
		return fmt.Errorf("%w: label: at most 80 characters", ErrInvalid)
	case utf8.RuneCountInString(it.Model) > 120:
		return fmt.Errorf("%w: model: at most 120 characters", ErrInvalid)
	case !slices.Contains(RackItemKinds, it.Kind):
		return fmt.Errorf("%w: kind must be one of %s", ErrInvalid, strings.Join(RackItemKinds, ", "))
	case it.PanelID != "" && it.Kind != "patch":
		return fmt.Errorf("%w: only patch panels can have a panel ID", ErrInvalid)
	case it.PanelID != "" && !panelID.MatchString(it.PanelID):
		return fmt.Errorf("%w: panel ID must be one or two letters (A-Z)", ErrInvalid)
	case it.Preset != "" && !presetSlug.MatchString(it.Preset):
		return fmt.Errorf("%w: preset: lowercase letters, digits and dashes", ErrInvalid)
	case it.Ports < 0 || it.Ports > 96:
		return fmt.Errorf("%w: ports: 0 to 96", ErrInvalid)
	case it.Side != "" && !slices.Contains(RackSides, it.Side):
		return fmt.Errorf("%w: side must be front or rear", ErrInvalid)
	case it.Depth != "" && it.Depth != "full" && it.Depth != "half":
		return fmt.Errorf("%w: depth must be full or half", ErrInvalid)
	case !slices.Contains([]string{"", "horizontal", "vertical"}, it.Orientation):
		return fmt.Errorf("%w: orientation must be horizontal, vertical or empty", ErrInvalid)
	case !slices.Contains(BoxMounts, it.Mount):
		return fmt.Errorf("%w: mount must be upright or empty", ErrInvalid)
	case !slices.Contains(BoxAcross, it.Across):
		return fmt.Errorf("%w: across must be left, right or empty (the middle)", ErrInvalid)
	case it.Cols < 0 || it.Cols > 3:
		return fmt.Errorf("%w: cols: 1 to 3 thirds of the box", ErrInvalid)
	case !slices.Contains([]string{"", "top", "bottom", "left", "right"}, it.Edge):
		return fmt.Errorf("%w: edge must be top, bottom, left, right or empty", ErrInvalid)
	case it.ShelfID < 0 || it.Slot < 0 || it.Slot > MaxOnShelf:
		return fmt.Errorf("%w: no such place on a shelf", ErrInvalid)
	}
	it.PanelID = strings.ToUpper(it.PanelID)
	it.Side = cmp.Or(it.Side, "front")
	return cleanGear(it.Gear, it.Parts)
}

// A new link must point to physical hardware. Keep existing links editable
// even if a device has since been identified as a guest or controller.
func checkDevice(ctx context.Context, tx *sql.Tx, deviceID string, except int64) error {
	if deviceID == "" {
		return nil
	}
	var rack, room string
	var item int64
	var guest, controller bool
	err := tx.QueryRowContext(ctx, `SELECT coalesce(i.id, 0), coalesce(r.name, ''), coalesce(m.name, ''), d.guest_kind != '', b.device_id IS NOT NULL
		FROM device d LEFT JOIN rack_item i ON i.device_id = d.id LEFT JOIN rack r ON r.id = i.rack_id LEFT JOIN room m ON m.id = i.room_id
		LEFT JOIN device_bmc b ON b.device_id = d.id WHERE d.id = ?`, deviceID).Scan(&item, &rack, &room, &guest, &controller)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("%w: no such device", ErrInvalid)
	case err != nil:
		return err
	case item != 0 && item == except:
		return nil
	case item != 0 && room != "":
		return fmt.Errorf("%w: that device is already in the room %s", ErrConflict, room)
	case item != 0:
		return fmt.Errorf("%w: that device is already mounted in %s", ErrConflict, rack)
	case guest:
		return fmt.Errorf("%w: mount the host instead of its guest", ErrConflict)
	case controller:
		return fmt.Errorf("%w: mount the server instead of its management controller", ErrConflict)
	}
	return nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// place checks where an item goes: in a room, on its shelf, or in the rack.
func place(ctx context.Context, tx *sql.Tx, id int64, it *RackItem) error {
	if it.RoomID != 0 {
		return inRoom(ctx, tx, it)
	}
	it.Spot = ""
	if it.ShelfID != 0 {
		return onShelf(ctx, tx, id, it)
	}
	it.Slot, it.Orientation = 0, ""
	return checkSpace(ctx, tx, id, it)
}

// itemName is what an item is called in "Removed …".
func itemName(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	var name string
	err := tx.QueryRowContext(ctx, `SELECT coalesce(nullif(i.label, ''), nullif(d.name, ''), nullif(i.model, ''), i.kind)
		FROM rack_item i LEFT JOIN device d ON d.id = i.device_id WHERE i.id = ?`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return name, err
}

// AddRackItem mounts a piece of hardware and returns its ID.
func (s *Store) AddRackItem(ctx context.Context, it RackItem) (int64, error) {
	if err := cleanItem(&it); err != nil {
		return 0, err
	}
	var id int64
	err := s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		if err := checkDevice(ctx, tx, it.DeviceID, 0); err != nil {
			return "", "", err
		}
		if err := oneMoreRail(ctx, tx, it); err != nil {
			return "", "", err
		}
		if err := place(ctx, tx, 0, &it); err != nil {
			return "", "", err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO rack_item (rack_id, room_id, spot, kind, device_id, label, model, preset, ports, position, height, shelf_id, slot, side, depth, gear, parts, mount, across, cols, edge, orientation, panel_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, nullID(it.RackID), nullID(it.RoomID), it.Spot, it.Kind, nullable(it.DeviceID), it.Label, it.Model, it.Preset, it.Ports, it.Position, it.Height,
			nullID(it.ShelfID), it.Slot, it.Side, it.Depth, it.Gear, partsText(it.Parts), it.Mount, it.Across, it.Cols, it.Edge, it.Orientation, it.PanelID)
		if err != nil {
			return "", "", fmt.Errorf("store: add rack item: %w", err)
		}
		if id, err = res.LastInsertId(); err != nil {
			return "", "", err
		}
		if it.ShelfID != 0 {
			if err := settleShelf(ctx, tx, it.ShelfID, id); err != nil {
				return "", "", err
			}
		}
		name, err := itemName(ctx, tx, id)
		if it.RoomID != 0 {
			return "Added " + name, "", err
		}
		return "Mounted " + name, "", err
	})
	return id, err
}

// UpdateRackItem replaces everything about an item: where it is (also another
// rack, a shelf or a room), what it is and which device it shows. What stands on
// a shelf moves with it, except into a room. Its cables stay.
func (s *Store) UpdateRackItem(ctx context.Context, id int64, it RackItem) error {
	if err := cleanItem(&it); err != nil {
		return err
	}
	return s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		was, err := rackItem(ctx, tx, id)
		if err != nil {
			return "", "", err
		}
		if err := checkDevice(ctx, tx, it.DeviceID, id); err != nil {
			return "", "", err
		}
		if err := keepsRail(ctx, tx, was, it); err != nil {
			return "", "", err
		}
		if err := place(ctx, tx, id, &it); err != nil {
			return "", "", err
		}
		var on int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM rack_item WHERE shelf_id = ?`, id).Scan(&on); err != nil {
			return "", "", err
		}
		if on > 0 && (it.RoomID != 0 || it.Mount != "" || !slices.Contains(shelfKinds, it.Kind)) {
			return "", "", fmt.Errorf("%w: take what stands on it off first", ErrConflict)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE rack_item SET rack_id = ?, room_id = ?, spot = ?, kind = ?, device_id = ?, label = ?, model = ?, preset = ?,
			ports = ?, position = ?, height = ?, shelf_id = ?, slot = ?, side = ?, depth = ?, gear = ?, parts = ?, mount = ?, across = ?, cols = ?, edge = ?, orientation = ?, panel_id = ? WHERE id = ?`,
			nullID(it.RackID), nullID(it.RoomID), it.Spot, it.Kind, nullable(it.DeviceID), it.Label, it.Model, it.Preset, it.Ports, it.Position, it.Height,
			nullID(it.ShelfID), it.Slot, it.Side, it.Depth, it.Gear, partsText(it.Parts), it.Mount, it.Across, it.Cols, it.Edge, it.Orientation, it.PanelID, id); err != nil {
			return "", "", err
		}
		if err := carryShelf(ctx, tx, id, it); err != nil {
			return "", "", err
		}
		for _, sh := range []int64{was.ShelfID, it.ShelfID} {
			if sh != 0 {
				if err := settleShelf(ctx, tx, sh, id); err != nil {
					return "", "", err
				}
			}
		}
		name, err := itemName(ctx, tx, id)
		if was.RackID != it.RackID || was.RoomID != it.RoomID || was.Position != it.Position || was.ShelfID != it.ShelfID || was.Slot != it.Slot || was.Side != it.Side || was.Mount != it.Mount || was.Across != it.Across {
			return "Moved " + name, "", err
		}
		if was.Orientation != it.Orientation {
			return "Changed " + name, "", err
		}
		return "Changed " + name, fmt.Sprintf("item %d", id), err // a form that saves as you type is one step
	})
}

func rackItem(ctx context.Context, tx *sql.Tx, id int64) (RackItem, error) {
	it := RackItem{ID: id}
	err := tx.QueryRowContext(ctx, `SELECT coalesce(rack_id, 0), coalesce(room_id, 0), kind, preset, position, height, coalesce(shelf_id, 0), slot, side, depth, mount, across, cols, edge, orientation FROM rack_item WHERE id = ?`, id).
		Scan(&it.RackID, &it.RoomID, &it.Kind, &it.Preset, &it.Position, &it.Height, &it.ShelfID, &it.Slot, &it.Side, &it.Depth, &it.Mount, &it.Across, &it.Cols, &it.Edge, &it.Orientation)
	if errors.Is(err, sql.ErrNoRows) {
		return it, ErrNotFound
	}
	return it, err
}

// oneMoreRail refuses a rail added by hand to DIN rails: how many there are is said by the drawing itself.
func oneMoreRail(ctx context.Context, tx *sql.Tx, it RackItem) error {
	if it.ShelfID != 0 || it.RoomID != 0 || it.Preset != railPreset {
		return nil
	}
	form, err := rackForm(ctx, tx, it.RackID)
	switch {
	case errors.Is(err, sql.ErrNoRows): // checkSpace says so
		return nil
	case err == nil && form == DINForm:
		return errRailStays
	}
	return err
}

var errRailStays = fmt.Errorf("%w: a wall's rails are part of it: change how many rails it has instead", ErrInvalid)

// keepsRail refuses to move a wall's rail away, or to make something else of it.
func keepsRail(ctx context.Context, tx *sql.Tx, was, it RackItem) error {
	if was.ShelfID != 0 || was.RoomID != 0 {
		return nil
	}
	form, err := rackForm(ctx, tx, was.RackID)
	if err != nil || form != DINForm {
		return err
	}
	if it.ShelfID != 0 || it.RackID != was.RackID || it.Position != was.Position || it.Kind != was.Kind || it.Preset != was.Preset {
		return errRailStays
	}
	return nil
}

// carryShelf gives everything on a shelf the shelf's place.
func carryShelf(ctx context.Context, tx *sql.Tx, shelf int64, it RackItem) error {
	_, err := tx.ExecContext(ctx, `UPDATE rack_item SET rack_id = ?, position = ?, height = ?, side = ?,
		orientation = CASE WHEN (SELECT form FROM rack WHERE id = ?) = '' THEN orientation ELSE '' END WHERE shelf_id = ?`,
		it.RackID, it.Position, it.Height, it.Side, it.RackID, shelf)
	return err
}

// SwapRackItems exchanges two items' places. Neighbours of different heights
// change order within the units they share; otherwise each must fit where the
// other was.
func (s *Store) SwapRackItems(ctx context.Context, a, b int64) error {
	return s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		x, err := rackItem(ctx, tx, a)
		if err != nil {
			return "", "", err
		}
		y, err := rackItem(ctx, tx, b)
		if err != nil {
			return "", "", err
		}
		if a == b || x.ShelfID != 0 || y.ShelfID != 0 || x.RoomID != 0 || y.RoomID != 0 {
			return "", "", fmt.Errorf("%w: only two things mounted in a rack can swap places", ErrInvalid)
		}
		lo, hi := &x, &y
		if lo.Position > hi.Position {
			lo, hi = hi, lo
		}
		fx, err := rackForm(ctx, tx, x.RackID)
		if err != nil {
			return "", "", err
		}
		fy, err := rackForm(ctx, tx, y.RackID)
		if err != nil {
			return "", "", err
		}
		switch {
		case x.RackID != y.RackID && (fx == DINForm || fy == DINForm):
			return "", "", errRailStays
		case fx != fy:
			return "", "", fmt.Errorf("%w: a media box is counted in holes, a rack in U: move them one at a time", ErrInvalid)
		}
		if x.RackID == y.RackID && x.Side == y.Side && x.Across == y.Across && lo.Position+lo.Height == hi.Position {
			lo.Position, hi.Position = lo.Position+hi.Height, lo.Position
		} else {
			x.RackID, y.RackID = y.RackID, x.RackID
			x.Position, y.Position = y.Position, x.Position
			x.Side, y.Side = y.Side, x.Side
			x.Across, y.Across = y.Across, x.Across // the place trades; each stays the way up it was
		}
		for _, it := range []RackItem{x, y} {
			if it.Kind == "shelf" {
				it.Across = "" // it spans the box
			}
			if _, err := tx.ExecContext(ctx, `UPDATE rack_item SET rack_id = ?, position = ?, side = ?, across = ? WHERE id = ?`, it.RackID, it.Position, it.Side, it.Across, it.ID); err != nil {
				return "", "", err
			}
			if err := carryShelf(ctx, tx, it.ID, it); err != nil {
				return "", "", err
			}
		}
		for _, it := range []RackItem{x, y} {
			if err := checkSpace(ctx, tx, it.ID, &it); err != nil {
				return "", "", err
			}
		}
		na, err := itemName(ctx, tx, a)
		if err != nil {
			return "", "", err
		}
		nb, err := itemName(ctx, tx, b)
		return "Swapped " + na + " and " + nb, "", err
	})
}

// DeleteRackItem unmounts an item, with whatever stands on it.
func (s *Store) DeleteRackItem(ctx context.Context, id int64) error {
	return s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		was, err := rackItem(ctx, tx, id)
		if err != nil {
			return "", "", err
		}
		if was.RoomID == 0 && was.ShelfID == 0 {
			if form, err := rackForm(ctx, tx, was.RackID); err != nil {
				return "", "", err
			} else if form == DINForm {
				return "", "", errRailStays
			}
		}
		name, err := itemName(ctx, tx, id)
		if err != nil {
			return "", "", err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM rack_item WHERE id = ?`, id); err != nil {
			return "", "", fmt.Errorf("store: delete rack item: %w", err)
		}
		if was.ShelfID != 0 {
			err = settleShelf(ctx, tx, was.ShelfID, 0)
		}
		return "Removed " + name, "", err
	})
}

// CableColors are the patch cord colors.
var CableColors = []string{"blue", "yellow", "green", "red", "orange", "purple", "pink", "aqua", "white", "grey", "black"}

// CableMedia are the cable types ("" = not said; the UI guesses from the ports).
var CableMedia = []string{"", "copper", "fiber", "dac"}

// RackCable is a cable from a drawn port (A) to another drawn port, in any
// rack or room, or out of the rack (B empty, Exit says where it goes): to a
// room (BRoom; Exit is then the room's name) or anywhere. LinkID ties it to the
// discovered link it carries.
type RackCable struct {
	ID        int64  `json:"id"`
	AItem     int64  `json:"a_item"`
	APort     string `json:"a_port"`
	BItem     int64  `json:"b_item,omitempty"`
	BPort     string `json:"b_port,omitempty"`
	BRoom     int64  `json:"b_room,omitempty"`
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
	err := s.each(ctx, "rack_cable", `SELECT id, coalesce(a_item, 0), a_port, coalesce(b_item, 0), b_port, coalesce(b_room, 0), exit, color, label, media, speed_mbps, link_id,
		coalesce(jack_id, 0), jack_port FROM rack_cable ORDER BY id`, func(rows *sql.Rows) error {
		var c RackCable
		if err := rows.Scan(&c.ID, &c.AItem, &c.APort, &c.BItem, &c.BPort, &c.BRoom, &c.Exit, &c.Color, &c.Label, &c.Media, &c.SpeedMbps, &c.LinkID,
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
	// there and makes the cable leave the rack (with Exit, or BRoom: to that
	// room). Neither: it stays.
	BItem  int64 `json:"b_item,omitempty"`
	BRoom  int64 `json:"b_room,omitempty"`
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

var errTwoEnds = fmt.Errorf("%w: the far end goes to one place: an item, a room or out of the rack", ErrInvalid)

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
	case c.BItem != 0 && c.BRoom != 0:
		return 0, errTwoEnds
	case c.BItem == 0 && c.BRoom == 0 && look.Exit == "":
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
	if c.BRoom != 0 {
		var err error
		if look.Exit, err = roomName(ctx, tx, c.BRoom); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO rack_cable (a_item, a_port, b_item, b_port, b_room, exit, color, label, media, speed_mbps, link_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, c.AItem, c.APort, b, c.BPort, nullID(c.BRoom), look.Exit, look.Color, look.Label, look.Media, look.SpeedMbps, c.LinkID)
	if err != nil {
		return 0, fmt.Errorf("store: add rack cable: %w", err)
	}
	return res.LastInsertId()
}

// AddRackCable plugs a cable. A port takes one cable; B may be another rack's
// item or nothing (the cable leaves the rack: Exit names where to).
func (s *Store) AddRackCable(ctx context.Context, c RackCable) (int64, error) {
	var id int64
	err := s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		var err error
		id, err = addCable(ctx, tx, c)
		return "Added a cable", "", err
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
	err := s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		for i, c := range cs {
			id, err := addCable(ctx, tx, c)
			if err != nil {
				return "", "", fmt.Errorf("cable %d: %w", i+1, err)
			}
			ids = append(ids, id)
		}
		return "Added a cable route", "", nil
	})
	return ids, err
}

// DeleteRackRoute removes every cable that carries a discovered link.
func (s *Store) DeleteRackRoute(ctx context.Context, linkID string) (int64, error) {
	if strings.TrimSpace(linkID) == "" {
		return 0, fmt.Errorf("%w: which link?", ErrInvalid)
	}
	var n int64
	err := s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		res, err := tx.ExecContext(ctx, `DELETE FROM rack_cable WHERE link_id = ?`, linkID)
		if err != nil {
			return "", "", fmt.Errorf("store: delete rack route: %w", err)
		}
		n, err = res.RowsAffected()
		return "Removed a cable route", "", err
	})
	return n, err
}

// UpdateRackCable changes a cable's color, label, type, speed, where it
// leaves to and, given a port, replugs that end on the same item.
func (s *Store) UpdateRackCable(ctx context.Context, id int64, l CableLook) error {
	if err := l.clean(); err != nil {
		return err
	}
	return s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		err := updateCable(ctx, tx, id, l)
		return "Changed a cable", fmt.Sprintf("cable %d", id), err
	})
}

func updateCable(ctx context.Context, tx *sql.Tx, id int64, l CableLook) error {
	var aItem, room int64
	var aPort, bPort, exit string
	var b sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(a_item, 0), a_port, b_item, b_port, coalesce(b_room, 0), exit FROM rack_cable WHERE id = ?`, id).
		Scan(&aItem, &aPort, &b, &bPort, &room, &exit); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if l.BItem != 0 && (l.Leaves || l.BRoom != 0) {
		return errTwoEnds
	}
	toRoom := false
	switch {
	case l.BRoom != 0:
		b, bPort, l.BPort = sql.NullInt64{}, "", ""
		toRoom = l.BRoom != room
		room = l.BRoom
	case l.BItem != 0 || l.Leaves || l.Exit != "" && l.Exit != exit: // plugged in or sent somewhere else
		room = 0
	}
	switch {
	case l.BRoom != 0:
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
	} else if room != 0 {
		var err error
		if l.Exit, err = roomName(ctx, tx, room); err != nil {
			return err
		}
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
	// A cable plugged in at both ends, or sent to a room, no longer runs to a wall jack (M23).
	offJack := b.Valid || toRoom
	_, err := tx.ExecContext(ctx, `UPDATE rack_cable SET color = ?, label = ?, media = ?, speed_mbps = ?, exit = ?, a_port = ?, b_item = ?, b_port = ?, b_room = ?,
			jack_id = CASE WHEN ? THEN NULL ELSE jack_id END, jack_port = CASE WHEN ? THEN 0 ELSE jack_port END WHERE id = ?`,
		l.Color, l.Label, l.Media, l.SpeedMbps, l.Exit, l.APort, bItem, l.BPort, nullID(room), offJack, offJack, id)
	return err
}

// DeleteRackCable unplugs a cable.
func (s *Store) DeleteRackCable(ctx context.Context, id int64) error {
	return s.rackChange(ctx, func(tx *sql.Tx) (string, string, error) {
		res, err := tx.ExecContext(ctx, `DELETE FROM rack_cable WHERE id = ?`, id)
		if err != nil {
			return "", "", fmt.Errorf("store: delete rack cable: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return "", "", ErrNotFound
		}
		return "Removed a cable", "", nil
	})
}
