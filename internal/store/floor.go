package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Floor plans (M23, decision 0038): drawn by the user, never discovered.
// Coordinates are metres from a floor's top-left corner. Written only by the
// API; discovery never reads or writes these tables.

// Floor plan limits.
const (
	MaxFloorM       = 500
	MaxFloorImage   = 10 << 20
	MaxFloorWalls   = 2000
	MaxFloorRooms   = 200
	MaxRoomPoints   = 64
	MaxJackPorts    = 24
	maxFloorName    = 80
	maxFloorLabel   = 80
	maxRoomNameLen  = 60
	minScaleFactor  = 0.01
	maxScaleFactor  = 100.0
	floorCoordSlack = 0.001 // rounding on a resize
)

// FloorItemKinds are what can be placed on a floor.
var FloorItemKinds = []string{"device", "jack", "rack", "panel", "other"}

// WallMaterials are what a wall can be made of (the coverage estimate's
// losses per material are in internal/floorplan).
var WallMaterials = []string{"drywall", "wood", "glass", "brick", "concrete", "metal"}

// FloorIcons are the looks an "other" item may take.
var FloorIcons = []string{"", "ap", "camera", "computer", "phone", "printer", "tv", "speaker", "sensor", "server", "switch", "other"}

// FloorImageTypes are the image types a floor plan may be (raster only: an
// SVG could carry script).
var FloorImageTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// Wall is a straight wall from (X1, Y1) to (X2, Y2).
type Wall struct {
	X1       float64 `json:"x1"`
	Y1       float64 `json:"y1"`
	X2       float64 `json:"x2"`
	Y2       float64 `json:"y2"`
	Material string  `json:"material"`
}

// Room is a named area (a polygon), drawn under everything else.
type Room struct {
	Name   string       `json:"name"`
	Points [][2]float64 `json:"points"`
}

// Drawing is what the user drew on a floor.
type Drawing struct {
	Walls []Wall `json:"walls"`
	Rooms []Room `json:"rooms"`
}

// Floor is a floor plan with what is placed on it.
type Floor struct {
	ID        int64       `json:"id"`
	Name      string      `json:"name"`
	WidthM    float64     `json:"width_m"`
	HeightM   float64     `json:"height_m"`
	Drawing   Drawing     `json:"drawing"`
	ImageType string      `json:"image_type,omitempty"`
	ImageSHA  string      `json:"image_sha,omitempty"` // "" = no image
	UpdatedAt time.Time   `json:"updated_at"`
	Items     []FloorItem `json:"items"`
}

// FloorItem is one thing placed on a floor.
type FloorItem struct {
	ID         int64   `json:"id"`
	FloorID    int64   `json:"floor_id"`
	Kind       string  `json:"kind"`
	DeviceID   string  `json:"device_id,omitempty"`
	RackID     int64   `json:"rack_id,omitempty"`
	RackItemID int64   `json:"rack_item_id,omitempty"`
	Label      string  `json:"label,omitempty"`
	Icon       string  `json:"icon,omitempty"`
	Ports      int     `json:"ports,omitempty"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	// JackPorts are a jack's ports 1..Ports and where each is wired.
	JackPorts []JackPort `json:"jack_ports,omitempty"`
}

// JackPort is one port of a wall jack: its label and its wiring, either the
// in-wall rack cable that ends here (CableID, at RackItem's RackPort) or a
// device port it's wired straight to (DeviceID + Iface). Neither: not wired.
type JackPort struct {
	Port     int    `json:"port"`
	Label    string `json:"label,omitempty"`
	CableID  int64  `json:"cable_id,omitempty"`
	RackItem int64  `json:"rack_item,omitempty"`
	RackPort string `json:"rack_port,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
	Iface    string `json:"iface,omitempty"`
}

func finite(vs ...float64) bool {
	for _, v := range vs {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func cleanFloor(name string, w, h float64) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", fmt.Errorf("%w: a floor needs a name", ErrInvalid)
	case utf8.RuneCountInString(name) > maxFloorName:
		return "", fmt.Errorf("%w: floor name: at most %d characters", ErrInvalid, maxFloorName)
	case !finite(w, h) || w <= 0 || h <= 0 || w > MaxFloorM || h > MaxFloorM:
		return "", fmt.Errorf("%w: a floor is between 0 and %d m on each side", ErrInvalid, MaxFloorM)
	}
	return name, nil
}

func inside(x, y, w, h float64) bool {
	return finite(x, y) && x >= -floorCoordSlack && y >= -floorCoordSlack && x <= w+floorCoordSlack && y <= h+floorCoordSlack
}

// clean checks a drawing against a floor of w × h metres.
func (d *Drawing) clean(w, h float64) error {
	if d.Walls == nil {
		d.Walls = []Wall{}
	}
	if d.Rooms == nil {
		d.Rooms = []Room{}
	}
	switch {
	case len(d.Walls) > MaxFloorWalls:
		return fmt.Errorf("%w: at most %d walls", ErrInvalid, MaxFloorWalls)
	case len(d.Rooms) > MaxFloorRooms:
		return fmt.Errorf("%w: at most %d rooms", ErrInvalid, MaxFloorRooms)
	}
	for i := range d.Walls {
		wl := &d.Walls[i]
		if wl.Material == "" {
			wl.Material = "drywall"
		}
		switch {
		case !slices.Contains(WallMaterials, wl.Material):
			return fmt.Errorf("%w: wall %d: material must be one of %s", ErrInvalid, i+1, strings.Join(WallMaterials, ", "))
		case !inside(wl.X1, wl.Y1, w, h) || !inside(wl.X2, wl.Y2, w, h):
			return fmt.Errorf("%w: wall %d is outside the floor", ErrInvalid, i+1)
		case wl.X1 == wl.X2 && wl.Y1 == wl.Y2:
			return fmt.Errorf("%w: wall %d has no length", ErrInvalid, i+1)
		}
	}
	for i := range d.Rooms {
		r := &d.Rooms[i]
		r.Name = strings.TrimSpace(r.Name)
		switch {
		case utf8.RuneCountInString(r.Name) > maxRoomNameLen:
			return fmt.Errorf("%w: room %d: name at most %d characters", ErrInvalid, i+1, maxRoomNameLen)
		case len(r.Points) < 3 || len(r.Points) > MaxRoomPoints:
			return fmt.Errorf("%w: room %d needs 3 to %d corners", ErrInvalid, i+1, MaxRoomPoints)
		}
		for _, p := range r.Points {
			if !inside(p[0], p[1], w, h) {
				return fmt.Errorf("%w: room %d is outside the floor", ErrInvalid, i+1)
			}
		}
	}
	return nil
}

// Floors returns every floor (oldest first) with its items; jacks with their ports.
func (s *Store) Floors(ctx context.Context) ([]Floor, error) {
	out := []Floor{}
	idx := map[int64]int{}
	err := s.each(ctx, "floor", `SELECT id, name, width_m, height_m, drawing, image_type, image_sha, updated_at FROM floor ORDER BY id`,
		func(rows *sql.Rows) error {
			var f Floor
			var drawing, updated string
			if err := rows.Scan(&f.ID, &f.Name, &f.WidthM, &f.HeightM, &drawing, &f.ImageType, &f.ImageSHA, &updated); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(drawing), &f.Drawing); err != nil {
				return err
			}
			_ = f.Drawing.clean(math.Inf(1), math.Inf(1)) // non-nil lists
			f.UpdatedAt = parseTS(updated)
			f.Items = []FloorItem{}
			idx[f.ID] = len(out)
			out = append(out, f)
			return nil
		})
	if err != nil {
		return nil, err
	}
	ports, err := s.jackPorts(ctx)
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "floor_item", `SELECT id, floor_id, kind, coalesce(device_id, ''), coalesce(rack_id, 0), coalesce(rack_item_id, 0),
		label, icon, ports, x, y FROM floor_item ORDER BY floor_id, id`, func(rows *sql.Rows) error {
		var it FloorItem
		if err := rows.Scan(&it.ID, &it.FloorID, &it.Kind, &it.DeviceID, &it.RackID, &it.RackItemID, &it.Label, &it.Icon, &it.Ports, &it.X, &it.Y); err != nil {
			return err
		}
		if it.Kind == "jack" {
			for p := 1; p <= it.Ports; p++ {
				jp := ports[jackKey{it.ID, p}]
				jp.Port = p
				it.JackPorts = append(it.JackPorts, jp)
			}
		}
		if i, ok := idx[it.FloorID]; ok {
			out[i].Items = append(out[i].Items, it)
		}
		return nil
	})
	return out, err
}

type jackKey struct {
	item int64
	port int
}

func (s *Store) jackPorts(ctx context.Context) (map[jackKey]JackPort, error) {
	out := map[jackKey]JackPort{}
	err := s.each(ctx, "jack_port", `SELECT item_id, port, label, coalesce(device_id, ''), iface FROM jack_port`, func(rows *sql.Rows) error {
		var k jackKey
		var jp JackPort
		if err := rows.Scan(&k.item, &k.port, &jp.Label, &jp.DeviceID, &jp.Iface); err != nil {
			return err
		}
		out[k] = jp
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = s.each(ctx, "jack runs", `SELECT jack_id, jack_port, id, a_item, a_port FROM rack_cable WHERE jack_id IS NOT NULL`, func(rows *sql.Rows) error {
		var k jackKey
		var id, item int64
		var port string
		if err := rows.Scan(&k.item, &k.port, &id, &item, &port); err != nil {
			return err
		}
		jp := out[k]
		jp.CableID, jp.RackItem, jp.RackPort = id, item, port
		out[k] = jp
		return nil
	})
	return out, err
}

func floorConflict(err error, name string) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: floor.name") {
		return fmt.Errorf("%w: there is already a floor called %q", ErrConflict, name)
	}
	return err
}

// AddFloor draws a new, empty floor of w × h metres.
func (s *Store) AddFloor(ctx context.Context, name string, w, h float64) (int64, error) {
	name, err := cleanFloor(name, w, h)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO floor (name, width_m, height_m, updated_at) VALUES (?, ?, ?, ?)`,
		name, w, h, ts(time.Now()))
	if err != nil {
		return 0, floorConflict(fmt.Errorf("store: add floor: %w", err), name)
	}
	return res.LastInsertId()
}

// FloorEdit is a floor's name, size and (when not nil) its drawing.
type FloorEdit struct {
	Name    string   `json:"name"`
	WidthM  float64  `json:"width_m"`
	HeightM float64  `json:"height_m"`
	Drawing *Drawing `json:"drawing,omitempty"`
}

// UpdateFloor renames or resizes a floor, and replaces its drawing when one
// is given. It can't shrink below what is placed or drawn on it.
func (s *Store) UpdateFloor(ctx context.Context, id int64, e FloorEdit) error {
	name, err := cleanFloor(e.Name, e.WidthM, e.HeightM)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var cur string
		if err := tx.QueryRowContext(ctx, `SELECT drawing FROM floor WHERE id = ?`, id).Scan(&cur); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		d := e.Drawing
		if d == nil {
			d = &Drawing{}
			if err := json.Unmarshal([]byte(cur), d); err != nil {
				return err
			}
		}
		if err := d.clean(e.WidthM, e.HeightM); err != nil {
			if e.Drawing == nil {
				return fmt.Errorf("%w: something is drawn outside %g × %g m; move it first", ErrConflict, e.WidthM, e.HeightM)
			}
			return err
		}
		var label string
		err := tx.QueryRowContext(ctx, `SELECT CASE WHEN label != '' THEN label ELSE kind END FROM floor_item
			WHERE floor_id = ? AND (x > ? OR y > ?) LIMIT 1`, id, e.WidthM+floorCoordSlack, e.HeightM+floorCoordSlack).Scan(&label)
		if err == nil {
			return fmt.Errorf("%w: %s is outside %g × %g m; move it first", ErrConflict, label, e.WidthM, e.HeightM)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE floor SET name = ?, width_m = ?, height_m = ?, drawing = ?, updated_at = ? WHERE id = ?`,
			name, e.WidthM, e.HeightM, js(d), ts(time.Now()), id); err != nil {
			return floorConflict(fmt.Errorf("store: update floor: %w", err), name)
		}
		return syncJackExits(ctx, tx, id)
	})
}

// ScaleFloor multiplies a floor's size and everything on it by factor: the
// plan was drawn or uploaded at the wrong scale.
func (s *Store) ScaleFloor(ctx context.Context, id int64, factor float64) error {
	if !finite(factor) || factor < minScaleFactor || factor > maxScaleFactor {
		return fmt.Errorf("%w: scale by %g to %g", ErrInvalid, minScaleFactor, maxScaleFactor)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var w, h float64
		var cur string
		if err := tx.QueryRowContext(ctx, `SELECT width_m, height_m, drawing FROM floor WHERE id = ?`, id).Scan(&w, &h, &cur); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		w, h = w*factor, h*factor
		if w > MaxFloorM || h > MaxFloorM {
			return fmt.Errorf("%w: the floor would be %.0f × %.0f m (at most %d)", ErrInvalid, w, h, MaxFloorM)
		}
		var d Drawing
		if err := json.Unmarshal([]byte(cur), &d); err != nil {
			return err
		}
		for i := range d.Walls {
			wl := &d.Walls[i]
			wl.X1, wl.Y1, wl.X2, wl.Y2 = wl.X1*factor, wl.Y1*factor, wl.X2*factor, wl.Y2*factor
		}
		for i := range d.Rooms {
			for j := range d.Rooms[i].Points {
				p := &d.Rooms[i].Points[j]
				p[0], p[1] = p[0]*factor, p[1]*factor
			}
		}
		if err := d.clean(w, h); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE floor SET width_m = ?, height_m = ?, drawing = ?, updated_at = ? WHERE id = ?`,
			w, h, js(d), ts(time.Now()), id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE floor_item SET x = x * ?, y = y * ? WHERE floor_id = ?`, factor, factor, id)
		return err
	})
}

// DeleteFloor removes a floor and everything placed on it. In-wall runs to
// its jacks stay in their racks, leaving to the jack's old name.
func (s *Store) DeleteFloor(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM floor WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete floor: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// FloorImageType returns the type of an image a floor plan may use, or an
// error: PNG, JPEG, GIF or WebP, by content (never by what the upload says).
func FloorImageType(data []byte) (string, error) {
	switch {
	case len(data) == 0:
		return "", fmt.Errorf("%w: the image is empty", ErrInvalid)
	case len(data) > MaxFloorImage:
		return "", fmt.Errorf("%w: the image is larger than %d MB", ErrInvalid, MaxFloorImage>>20)
	}
	t := http.DetectContentType(data)
	if !slices.Contains(FloorImageTypes, t) {
		return "", fmt.Errorf("%w: a floor plan image is PNG, JPEG, GIF or WebP (this is %s)", ErrInvalid, t)
	}
	return t, nil
}

// SetFloorImage puts an image under a floor (nil data removes it).
func (s *Store) SetFloorImage(ctx context.Context, id int64, data []byte) error {
	var typ, sha string
	var blob any
	if data != nil {
		t, err := FloorImageType(data)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		typ, sha, blob = t, hex.EncodeToString(sum[:]), data
	}
	res, err := s.db.ExecContext(ctx, `UPDATE floor SET image = ?, image_type = ?, image_sha = ?, updated_at = ? WHERE id = ?`,
		blob, typ, sha, ts(time.Now()), id)
	if err != nil {
		return fmt.Errorf("store: floor image: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// FloorImage returns a floor's image, its type and hash (ErrNotFound when it
// has none).
func (s *Store) FloorImage(ctx context.Context, id int64) (data []byte, typ, sha string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT image, image_type, image_sha FROM floor WHERE id = ? AND image IS NOT NULL`, id).Scan(&data, &typ, &sha)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", "", ErrNotFound
	}
	return data, typ, sha, err
}

func (it *FloorItem) clean() error {
	it.Label, it.Icon, it.DeviceID = strings.TrimSpace(it.Label), strings.TrimSpace(it.Icon), strings.TrimSpace(it.DeviceID)
	if !slices.Contains(FloorItemKinds, it.Kind) {
		return fmt.Errorf("%w: kind must be one of %s", ErrInvalid, strings.Join(FloorItemKinds, ", "))
	}
	if utf8.RuneCountInString(it.Label) > maxFloorLabel {
		return fmt.Errorf("%w: label: at most %d characters", ErrInvalid, maxFloorLabel)
	}
	if !slices.Contains(FloorIcons, it.Icon) {
		return fmt.Errorf("%w: unknown icon %q", ErrInvalid, it.Icon)
	}
	switch it.Kind {
	case "device":
		if it.DeviceID == "" {
			return fmt.Errorf("%w: which device?", ErrInvalid)
		}
		it.RackID, it.RackItemID, it.Ports = 0, 0, 0
	case "jack":
		if it.Label == "" {
			return fmt.Errorf("%w: a wall jack needs a label (\"office 2\")", ErrInvalid)
		}
		if it.Ports == 0 {
			it.Ports = 1
		}
		if it.Ports < 1 || it.Ports > MaxJackPorts {
			return fmt.Errorf("%w: a wall jack has 1 to %d ports", ErrInvalid, MaxJackPorts)
		}
		it.DeviceID, it.RackID, it.RackItemID = "", 0, 0
	case "rack":
		if it.RackID == 0 {
			return fmt.Errorf("%w: which rack?", ErrInvalid)
		}
		it.DeviceID, it.RackItemID, it.Ports = "", 0, 0
	case "panel":
		if it.RackItemID == 0 {
			return fmt.Errorf("%w: which patch panel?", ErrInvalid)
		}
		it.DeviceID, it.RackID, it.Ports = "", 0, 0
	case "other":
		if it.Label == "" && it.DeviceID == "" {
			return fmt.Errorf("%w: give it a label", ErrInvalid)
		}
		it.RackID, it.RackItemID, it.Ports = 0, 0, 0
	}
	return nil
}

// checkItem validates an item against its floor and what it links to.
func checkItem(ctx context.Context, tx *sql.Tx, it *FloorItem, except int64) error {
	var w, h float64
	if err := tx.QueryRowContext(ctx, `SELECT width_m, height_m FROM floor WHERE id = ?`, it.FloorID).Scan(&w, &h); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: no such floor", ErrInvalid)
		}
		return err
	}
	if !inside(it.X, it.Y, w, h) {
		return fmt.Errorf("%w: (%.1f, %.1f) is outside the floor (%g × %g m)", ErrInvalid, it.X, it.Y, w, h)
	}
	exists := func(q string, arg any, what string) error {
		var n int
		if err := tx.QueryRowContext(ctx, q, arg).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: no such %s", ErrInvalid, what)
		}
		return nil
	}
	placed := func(col string, arg any, what string) error {
		var floor string
		err := tx.QueryRowContext(ctx, `SELECT f.name FROM floor_item i JOIN floor f ON f.id = i.floor_id WHERE i.`+col+` = ? AND i.id != ?`,
			arg, except).Scan(&floor)
		if err == nil {
			return fmt.Errorf("%w: that %s is already on %s", ErrConflict, what, floor)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return nil
	}
	switch {
	case it.DeviceID != "":
		if err := exists(`SELECT count(*) FROM device WHERE id = ?`, it.DeviceID, "device"); err != nil {
			return err
		}
		return placed("device_id", it.DeviceID, "device")
	case it.RackID != 0:
		if err := exists(`SELECT count(*) FROM rack WHERE id = ?`, it.RackID, "rack"); err != nil {
			return err
		}
		return placed("rack_id", it.RackID, "rack")
	case it.RackItemID != 0:
		if err := exists(`SELECT count(*) FROM rack_item WHERE id = ? AND kind = 'patch'`, it.RackItemID, "patch panel"); err != nil {
			return err
		}
		return placed("rack_item_id", it.RackItemID, "patch panel")
	case it.Kind == "jack":
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM floor_item WHERE floor_id = ? AND kind = 'jack' AND label = ? AND id != ?`,
			it.FloorID, it.Label, except).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: there is already a jack called %q on this floor", ErrConflict, it.Label)
		}
	}
	return nil
}

// AddFloorItem places something on a floor.
func (s *Store) AddFloorItem(ctx context.Context, it FloorItem) (int64, error) {
	if err := it.clean(); err != nil {
		return 0, err
	}
	var id int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := checkItem(ctx, tx, &it, 0); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO floor_item (floor_id, kind, device_id, rack_id, rack_item_id, label, icon, ports, x, y)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, it.FloorID, it.Kind, nullStr(it.DeviceID), nullID(it.RackID), nullID(it.RackItemID),
			it.Label, it.Icon, it.Ports, it.X, it.Y)
		if err != nil {
			return fmt.Errorf("store: add floor item: %w", err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateFloorItem replaces an item's fields: move (also to another floor),
// relabel, relink. A jack can't lose ports that are wired.
func (s *Store) UpdateFloorItem(ctx context.Context, id int64, it FloorItem) error {
	if err := it.clean(); err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var kind string
		var oldFloor int64
		if err := tx.QueryRowContext(ctx, `SELECT kind, floor_id FROM floor_item WHERE id = ?`, id).Scan(&kind, &oldFloor); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if kind != it.Kind {
			return fmt.Errorf("%w: an item's kind can't change; place a new one", ErrInvalid)
		}
		if err := checkItem(ctx, tx, &it, id); err != nil {
			return err
		}
		if kind == "jack" {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM rack_cable WHERE jack_id = ? AND jack_port > ?)
				+ (SELECT count(*) FROM jack_port WHERE item_id = ? AND port > ? AND device_id IS NOT NULL)`,
				id, it.Ports, id, it.Ports).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return fmt.Errorf("%w: a port above %d is wired; unwire it first", ErrConflict, it.Ports)
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM jack_port WHERE item_id = ? AND port > ?`, id, it.Ports); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE floor_item SET floor_id = ?, device_id = ?, rack_id = ?, rack_item_id = ?, label = ?,
			icon = ?, ports = ?, x = ?, y = ? WHERE id = ?`, it.FloorID, nullStr(it.DeviceID), nullID(it.RackID), nullID(it.RackItemID),
			it.Label, it.Icon, it.Ports, it.X, it.Y, id); err != nil {
			return fmt.Errorf("store: update floor item: %w", err)
		}
		if kind == "jack" {
			return syncJackExits(ctx, tx, it.FloorID)
		}
		return nil
	})
}

// DeleteFloorItem removes an item. A jack's in-wall runs stay in their
// racks, leaving to its old name.
func (s *Store) DeleteFloorItem(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM floor_item WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete floor item: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// JackWire is where a wall jack's port goes: a port in a rack (RackItem +
// RackPort: a patch panel's back "r7", a switch port), or a device's port
// (DeviceID + Iface) when no rack is in between, or nowhere (both empty).
type JackWire struct {
	Label    string `json:"label"`
	RackItem int64  `json:"rack_item,omitempty"`
	RackPort string `json:"rack_port,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
	Iface    string `json:"iface,omitempty"`
}

// JackExit is how a rack cable that ends at a jack names where it goes.
func JackExit(floor, jack string, port, ports int) string {
	s := floor + " · " + jack
	if ports > 1 {
		s += " / " + strconv.Itoa(port)
	}
	if utf8.RuneCountInString(s) > 80 {
		r := []rune(s)
		s = string(r[:79]) + "…"
	}
	return s
}

// syncJackExits renames the in-wall runs to a floor's jacks after the floor
// or a jack was renamed.
func syncJackExits(ctx context.Context, tx *sql.Tx, floorID int64) error {
	type up struct {
		id   int64
		exit string
	}
	ups, err := func() ([]up, error) {
		rows, err := tx.QueryContext(ctx, `SELECT c.id, f.name, i.label, c.jack_port, i.ports FROM rack_cable c
			JOIN floor_item i ON i.id = c.jack_id JOIN floor f ON f.id = i.floor_id WHERE i.floor_id = ?`, floorID)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()
		var out []up
		for rows.Next() {
			var id int64
			var floor, jack string
			var port, ports int
			if err := rows.Scan(&id, &floor, &jack, &port, &ports); err != nil {
				return nil, err
			}
			out = append(out, up{id, JackExit(floor, jack, port, ports)})
		}
		return out, rows.Err()
	}()
	if err != nil {
		return err
	}
	for _, u := range ups {
		if _, err := tx.ExecContext(ctx, `UPDATE rack_cable SET exit = ? WHERE id = ?`, u.exit, u.id); err != nil {
			return err
		}
	}
	return nil
}

// SetJackPort labels a wall jack's port and wires it. Wiring it into a rack
// makes the in-wall run a rack cable that leaves the rack at that port and
// ends here: an existing cable that leaves the rack there is taken over, else
// a new one is laid. Rewiring or unwiring removes the old run (a cable that
// carries a routed link is only detached). One transaction.
func (s *Store) SetJackPort(ctx context.Context, itemID int64, port int, wire JackWire) error {
	wire.Label, wire.RackPort = strings.TrimSpace(wire.Label), strings.TrimSpace(wire.RackPort)
	wire.DeviceID, wire.Iface = strings.TrimSpace(wire.DeviceID), strings.TrimSpace(wire.Iface)
	switch {
	case utf8.RuneCountInString(wire.Label) > maxFloorLabel:
		return fmt.Errorf("%w: label: at most %d characters", ErrInvalid, maxFloorLabel)
	case wire.RackItem != 0 && wire.DeviceID != "":
		return fmt.Errorf("%w: a jack port goes to a rack port or a device's port, not both", ErrInvalid)
	case (wire.RackItem != 0) != (wire.RackPort != ""):
		return fmt.Errorf("%w: say which rack item and which of its ports", ErrInvalid)
	case wire.DeviceID == "" && wire.Iface != "":
		return fmt.Errorf("%w: which device is that port on?", ErrInvalid)
	case len(wire.RackPort) > 64 || len(wire.Iface) > 64:
		return fmt.Errorf("%w: port: at most 64 characters", ErrInvalid)
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var kind, label, floor string
		var ports int
		if err := tx.QueryRowContext(ctx, `SELECT i.kind, i.label, i.ports, f.name FROM floor_item i JOIN floor f ON f.id = i.floor_id
			WHERE i.id = ?`, itemID).Scan(&kind, &label, &ports, &floor); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if kind != "jack" {
			return fmt.Errorf("%w: only wall jacks have ports here", ErrInvalid)
		}
		if port < 1 || port > ports {
			return fmt.Errorf("%w: %s has ports 1 to %d", ErrInvalid, label, ports)
		}
		// The old run: kept as it is when it's already the one asked for.
		var oldID int64
		var oldItem int64
		var oldPort, oldLink string
		err := tx.QueryRowContext(ctx, `SELECT id, a_item, a_port, link_id FROM rack_cable WHERE jack_id = ? AND jack_port = ?`,
			itemID, port).Scan(&oldID, &oldItem, &oldPort, &oldLink)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		keep := oldID != 0 && oldItem == wire.RackItem && oldPort == wire.RackPort
		if oldID != 0 && !keep {
			q := `DELETE FROM rack_cable WHERE id = ?`
			if oldLink != "" {
				q = `UPDATE rack_cable SET jack_id = NULL, jack_port = 0 WHERE id = ?`
			}
			if _, err := tx.ExecContext(ctx, q, oldID); err != nil {
				return err
			}
		}
		exit := JackExit(floor, label, port, ports)
		if wire.RackItem != 0 && !keep {
			if err := itemExists(ctx, tx, wire.RackItem); err != nil {
				return err
			}
			var id int64
			var b sql.NullInt64
			var jack sql.NullInt64
			err := tx.QueryRowContext(ctx, `SELECT id, b_item, jack_id FROM rack_cable WHERE (a_item = ? AND a_port = ?) OR (b_item = ? AND b_port = ?)`,
				wire.RackItem, wire.RackPort, wire.RackItem, wire.RackPort).Scan(&id, &b, &jack)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				if _, err := tx.ExecContext(ctx, `INSERT INTO rack_cable (a_item, a_port, exit, color, media, jack_id, jack_port)
					VALUES (?, ?, ?, 'white', 'copper', ?, ?)`, wire.RackItem, wire.RackPort, exit, itemID, port); err != nil {
					return fmt.Errorf("store: jack run: %w", err)
				}
			case err != nil:
				return err
			case b.Valid:
				return fmt.Errorf("%w: port %s already has a cable to another port in the racks", ErrConflict, wire.RackPort)
			case jack.Valid:
				return fmt.Errorf("%w: port %s already runs to another wall jack", ErrConflict, wire.RackPort)
			default: // a cable that leaves the rack there: it's this run
				if _, err := tx.ExecContext(ctx, `UPDATE rack_cable SET jack_id = ?, jack_port = ?, b_room = NULL, exit = ? WHERE id = ?`,
					itemID, port, exit, id); err != nil {
					return err
				}
			}
		}
		if wire.DeviceID != "" {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM device WHERE id = ?`, wire.DeviceID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("%w: no such device", ErrInvalid)
			}
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM jack_port WHERE device_id = ? AND iface = ? AND NOT (item_id = ? AND port = ?)`,
				wire.DeviceID, wire.Iface, itemID, port).Scan(&n); err != nil {
				return err
			}
			if n > 0 {
				return fmt.Errorf("%w: that port is already wired to another wall jack", ErrConflict)
			}
		}
		if wire.Label == "" && wire.DeviceID == "" {
			_, err := tx.ExecContext(ctx, `DELETE FROM jack_port WHERE item_id = ? AND port = ?`, itemID, port)
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO jack_port (item_id, port, label, device_id, iface) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (item_id, port) DO UPDATE SET label = excluded.label, device_id = excluded.device_id, iface = excluded.iface`,
			itemID, port, wire.Label, nullStr(wire.DeviceID), wire.Iface)
		return err
	})
}
