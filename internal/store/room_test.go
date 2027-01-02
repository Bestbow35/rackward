package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/Bestbow35/rackward/internal/model"
)

const roomsMigration = 101

// gooseAt opens a database without the store, to migrate it to a schema that isn't the newest.
func gooseAt(t *testing.T, path string) (*sql.DB, *goose.Provider) {
	t.Helper()
	db, err := sql.Open("sqlite", dsn(path))
	must(t, err)
	t.Cleanup(func() { _ = db.Close() })
	fsys, err := fs.Sub(migrationFS, "migrations")
	must(t, err)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, fsys)
	must(t, err)
	return db, p
}

// rowsOf is every row of a table, each as "column=value" texts in the order of the columns it has now. Columns in skip are left out.
func rowsOf(t *testing.T, db *sql.DB, table string, skip ...string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT * FROM "` + table + `"`)
	must(t, err)
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	must(t, err)
	out := map[string]bool{}
	n := 0
	for rows.Next() {
		vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		must(t, rows.Scan(ptrs...))
		m := map[string]string{}
		for i, c := range cols {
			m[c] = fmt.Sprintf("%T %v", vals[i], vals[i])
		}
		for _, c := range skip {
			delete(m, c)
		}
		out[fmt.Sprint(m)] = true // fmt sorts a map's keys
		n++
	}
	must(t, rows.Err())
	if len(out) != n {
		t.Fatalf("%s: %d rows, %d of them different", table, n, len(out))
	}
	list := make([]string, 0, n)
	for r := range out {
		list = append(list, r)
	}
	return sorted(list)
}

func sorted(s []string) []string {
	slices.Sort(s)
	return s
}

func allTables(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version' ORDER BY name`)
	must(t, err)
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var n string
		must(t, rows.Scan(&n))
		out = append(out, n)
	}
	must(t, rows.Err())
	return out
}

// objects is what the schema has, by name. A table's own text is left out: a rebuilt one is written differently.
func objects(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT type, name, tbl_name, CASE WHEN type = 'table' THEN '' ELSE coalesce(sql, '') END FROM sqlite_master WHERE name != 'sqlite_sequence'`)
	must(t, err)
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var typ, name, tbl, text string
		must(t, rows.Scan(&typ, &name, &tbl, &text))
		out = append(out, strings.Join([]string{typ, name, tbl, text}, "|"))
	}
	must(t, rows.Err())
	return sorted(out)
}

// rackMigrations are those that rebuild or extend the tables of gear and cables: the columns each adds, and what must count zero after it.
var rackMigrations = []struct {
	version int64
	adds    map[string][]string
	empty   []string
}{
	{roomsMigration, map[string][]string{"rack": {"room_id"}, "rack_item": {"room_id", "spot"}, "rack_cable": {"b_room"}},
		[]string{`SELECT count(*) FROM rack WHERE room_id IS NOT NULL`, `SELECT count(*) FROM rack_item WHERE room_id IS NOT NULL OR spot != ''`,
			`SELECT count(*) FROM rack_cable WHERE b_room IS NOT NULL`}},
}

// Every row of every table must come out of each migration as it went in, on every release's database, with added to it what the demo of
// those releases lacks. One walk does them all: under the race detector, getting an old database this far is most of the time. Going back
// must give the same rows once more; every database has the same schema by then, so some of them do for that.
func TestRackMigrationsKeepEveryRow(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(releaseFixtures, "v*.db.gz"))
	must(t, err)
	if len(files) < 19 {
		t.Fatalf("%d release databases", len(files))
	}
	for i, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".db.gz"), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "rackward.db")
			unzipFixture(t, f, path)
			db, p := gooseAt(t, path)
			if at, err := p.GetDBVersion(ctx); err != nil || at >= rackMigrations[0].version {
				must(t, err)
				t.Skipf("a release that came with %d already", rackMigrations[0].version)
			}
			_, err := p.UpTo(ctx, rackMigrations[0].version-1)
			must(t, err)
			addRareRackRows(t, db)

			type state struct {
				rows   map[string][]string
				schema []string
			}
			read := func() state {
				st := state{map[string][]string{}, objects(t, db)}
				for _, table := range allTables(t, db) {
					if table != "rack_undo" { // emptied on purpose
						st.rows[table] = rowsOf(t, db, table)
					}
				}
				return st
			}
			same := func(when string, want state, adds map[string][]string) {
				t.Helper()
				for table, rows := range want.rows {
					if got := rowsOf(t, db, table, adds[table]...); !reflect.DeepEqual(got, rows) {
						t.Errorf("%s %s:\n%s\nbefore:\n%s", table, when, strings.Join(got, "\n"), strings.Join(rows, "\n"))
					}
				}
				checkKeys(t, db)
			}

			var before []state
			for _, m := range rackMigrations {
				before = append(before, read())
				mustExec(t, db, `INSERT INTO rack_undo (at, what, before, after) VALUES ('2026-12-01T00:00:00Z', 'x', '{}', 'x')`)
				_, err = p.UpTo(ctx, m.version)
				must(t, err)
				same(fmt.Sprintf("after %d", m.version), before[len(before)-1], m.adds)
				for _, q := range append([]string{`SELECT count(*) FROM rack_undo`}, m.empty...) {
					if n := count(t, db, q); n != 0 {
						t.Errorf("after %d: %s: %d", m.version, q, n)
					}
				}
			}
			if i%20 != 0 {
				return
			}
			for n, m := range slices.Backward(rackMigrations) {
				_, err = p.DownTo(ctx, m.version-1)
				must(t, err)
				same(fmt.Sprintf("after going back from %d", m.version), before[n], nil)
				if got := objects(t, db); !reflect.DeepEqual(got, before[n].schema) {
					t.Errorf("schema after going back from %d:\n%s\nbefore:\n%s", m.version, strings.Join(got, "\n"), strings.Join(before[n].schema, "\n"))
				}
			}
		})
	}
}

// addRareRackRows adds what the demo of most releases doesn't have: a shelf with two things on it, one of which has a lower id than the
// shelf, a controller and a power feed on gear, a panel on a floor plan, and a labelled jack port with a run into the rack.
func addRareRackRows(t *testing.T, db *sql.DB) {
	t.Helper()
	var dev, dev2 string
	must(t, db.QueryRow(`SELECT id FROM device WHERE id NOT IN (SELECT device_id FROM device_bmc) AND id NOT IN (SELECT host_device_id FROM device_bmc WHERE host_device_id IS NOT NULL) ORDER BY id LIMIT 1`).Scan(&dev))
	must(t, db.QueryRow(`SELECT id FROM device WHERE id != ? ORDER BY id LIMIT 1`, dev).Scan(&dev2))
	mustExec(t, db, `INSERT INTO rack (id, name, units, width) VALUES (900, 'rare', 20, 10)`)
	for _, q := range []string{
		`(902, 900, 'shelf', 'shelf', 1, 2, NULL, 0, 'front')`, `(901, 900, 'computer', 'pc-a', 1, 2, 902, 0, 'front')`,
		`(903, 900, 'computer', 'pc-b', 1, 2, 902, 1, 'front')`, `(904, 900, 'patch', 'panel', 5, 1, NULL, 0, 'rear')`,
		`(905, 900, 'server', 'srv', 7, 2, NULL, 0, 'front')`,
	} {
		mustExec(t, db, `INSERT INTO rack_item (id, rack_id, kind, label, position, height, shelf_id, slot, side) VALUES `+q)
	}
	mustExec(t, db, `UPDATE rack_item SET model = 'M', preset = 'x', ports = 24, depth = 'full', gear = 'g', parts = '{"a":"b"}', panel_id = 'B' WHERE id = 904`)
	mustExec(t, db, `UPDATE rack_item SET orientation = 'vertical' WHERE id = 901`)
	mustExec(t, db, `INSERT INTO device_bmc (device_id, host_item_id) VALUES (?, 905)`, dev)
	mustExec(t, db, `INSERT INTO power_feed (feed, outlet, rack_item_id, created_at) VALUES ('ups:rare', '3', 905, '2026-12-01T00:00:00Z')`)
	mustExec(t, db, `INSERT INTO floor (id, name, width_m, height_m, drawing, updated_at) VALUES (900, 'Rare floor', 5, 5, '{}', '2026-12-01T00:00:00Z')`)
	mustExec(t, db, `INSERT INTO floor_item (id, floor_id, kind, rack_item_id, x, y) VALUES (900, 900, 'panel', 904, 1.5, 2)`)
	mustExec(t, db, `INSERT INTO floor_item (id, floor_id, kind, rack_id, x, y) VALUES (901, 900, 'rack', 900, 1, 2)`)
	mustExec(t, db, `INSERT INTO floor_item (id, floor_id, kind, label, ports, x, y) VALUES (902, 900, 'jack', 'J', 2, 1, 2)`)
	mustExec(t, db, `INSERT INTO jack_port (item_id, port, label, device_id, iface) VALUES (902, 2, 'by the window', ?, 'eth0')`, dev2)
	mustExec(t, db, `INSERT INTO rack_cable (id, a_item, a_port, b_item, b_port, color, label, media, speed_mbps, link_id) VALUES (900, 901, 'p1', 904, '1', 'red', 'L', 'dac', 10000, 'x')`)
	mustExec(t, db, `INSERT INTO rack_cable (id, a_item, a_port, exit, jack_id, jack_port) VALUES (901, 904, 'r1', 'Rare floor · J / 1', 902, 1)`)
	mustExec(t, db, `INSERT INTO rack_cable (id, a_item, a_port, exit) VALUES (902, 905, 'p1', 'the attic')`)
	mustExec(t, db, `INSERT INTO rack_undo (at, what, before, after) VALUES ('2026-12-01T00:00:00Z', 'x', '{}', 'x')`)
}

func count(t *testing.T, db *sql.DB, q string) int {
	t.Helper()
	var n int
	must(t, db.QueryRow(q).Scan(&n))
	return n
}

// checkKeys: no row points at one that isn't there.
func checkKeys(t *testing.T, db *sql.DB) {
	t.Helper()
	if n := count(t, db, `SELECT count(*) FROM pragma_foreign_key_check`); n != 0 {
		t.Errorf("%d rows point at nothing", n)
	}
}

// Going back with rooms in use drops them and the gear in them; the racks' side of a cable stays.
func TestRoomsMigrationDownWithRooms(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "rackward.db")
	db, p := gooseAt(t, path)
	_, err := p.UpTo(ctx, roomsMigration)
	must(t, err)
	mustExec(t, db, `INSERT INTO room (id, name) VALUES (1, 'Kitchen')`)
	mustExec(t, db, `INSERT INTO rack (id, name, units, room_id) VALUES (1, 'R', 10, 1)`)
	mustExec(t, db, `INSERT INTO rack_item (id, rack_id, kind, position, height) VALUES (1, 1, 'switch', 1, 1)`)
	mustExec(t, db, `INSERT INTO rack_item (id, room_id, kind) VALUES (2, 1, 'computer'), (3, 1, 'computer')`)
	mustExec(t, db, `INSERT INTO rack_cable (id, a_item, a_port, b_item, b_port, b_room, exit) VALUES
		(1, 1, 'p1', 2, 'p1', NULL, ''), (2, 3, 'p1', 1, 'p2', NULL, ''), (3, 2, 'p2', 3, 'p2', NULL, ''), (4, 1, 'p3', NULL, '', 1, 'Kitchen'), (5, 2, 'p3', NULL, '', NULL, 'attic')`)
	_, err = p.DownTo(ctx, roomsMigration-1)
	must(t, err)
	if n := count(t, db, `SELECT count(*) FROM rack_item`); n != 1 {
		t.Errorf("%d items left", n)
	}
	if n := count(t, db, `SELECT count(*) FROM rack_cable WHERE a_item = 1 AND a_port = 'p' || id AND b_item IS NULL AND exit = 'Kitchen'`); n != 2 {
		t.Errorf("%d cables to the kitchen kept on their own port, want 1 and 4's", n)
	}
	if n := count(t, db, `SELECT count(*) FROM rack_cable`); n != 3 {
		t.Errorf("%d cables left, want 3", n)
	}
	checkKeys(t, db)
}

// testDevices puts devices in the inventory without a collector.
func testDevices(t *testing.T, s *Store, ids ...string) {
	t.Helper()
	for _, id := range ids {
		mustExec(t, s.db, `INSERT INTO device (id, name, kind, source, first_seen, last_seen) VALUES (?, ?, 'pc', 'manual', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`, id, id)
	}
}

type roomFixture struct {
	s                  *Store
	rack, other        int64
	living, attic      int64
	sw, patch          int64
	screen, pc, lonely int64
}

// newRooms is a rack with a switch and a patch panel, and two rooms; the living room has a linked PC and a hand-entered TV.
func newRooms(t *testing.T) roomFixture {
	t.Helper()
	ctx := context.Background()
	s := open(t)
	testDevices(t, s, "pc", "sw", "bmc")
	f := roomFixture{s: s}
	id := func(n int64, err error) int64 { t.Helper(); must(t, err); return n }
	f.living = id(s.AddRoom(ctx, "Living room", ""))
	f.attic = id(s.AddRoom(ctx, "Attic", "Upstairs"))
	f.rack = id(s.NewRack(ctx, Rack{Name: "R", Units: 12, Width: 19, RoomID: f.living}))
	f.other = id(s.NewRack(ctx, Rack{Name: "Box", Units: 20, Form: BoxForm}))
	f.sw = id(s.AddRackItem(ctx, RackItem{RackID: f.rack, Kind: "switch", DeviceID: "sw", Position: 1, Height: 1}))
	f.patch = id(s.AddRackItem(ctx, RackItem{RackID: f.rack, Kind: "patch", Label: "panel", Ports: 24, Position: 2, Height: 1}))
	f.pc = id(s.AddRackItem(ctx, RackItem{RoomID: f.living, Kind: "computer", DeviceID: "pc", Spot: " TV stand "}))
	f.screen = id(s.AddRackItem(ctx, RackItem{RoomID: f.living, Kind: "other", Label: "tv", Ports: 1, Position: 7, Height: 3, Side: "rear", Cols: 2}))
	f.lonely = id(s.AddRackItem(ctx, RackItem{RoomID: f.attic, Kind: "other", Label: "lamp"}))
	return f
}

func (f roomFixture) gear(t *testing.T, id int64) RackItem {
	t.Helper()
	racks, err := f.s.Racks(context.Background())
	must(t, err)
	rooms, err := f.s.Rooms(context.Background())
	must(t, err)
	var found []RackItem
	for _, r := range racks {
		for _, it := range r.Items {
			if it.ID == id {
				found = append(found, it)
			}
		}
	}
	for _, r := range rooms {
		for _, it := range r.Items {
			if it.ID == id {
				found = append(found, it)
			}
		}
	}
	if len(found) != 1 {
		t.Fatalf("gear %d is in %d places", id, len(found))
	}
	return found[0]
}

func (f roomFixture) cable(t *testing.T, id int64) RackCable {
	t.Helper()
	cs, err := f.s.RackCables(context.Background())
	must(t, err)
	for _, c := range cs {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no cable %d", id)
	return RackCable{}
}

func TestRooms(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRooms(t)
	s := f.s
	for _, bad := range []struct {
		name, group string
		want        error
	}{
		{" ", "", ErrInvalid}, {strings.Repeat("x", 81), "", ErrInvalid}, {"x", strings.Repeat("x", 81), ErrInvalid},
		{"living ROOM", "", ErrConflict}, {"attic", "UPSTAIRS", ErrConflict},
	} {
		if _, err := s.AddRoom(ctx, bad.name, bad.group); !errors.Is(err, bad.want) {
			t.Errorf("AddRoom(%q, %q): %v", bad.name, bad.group, err)
		}
	}
	if _, err := s.AddRoom(ctx, "Café", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRoom(ctx, "CAFÉ", ""); !errors.Is(err, ErrConflict) {
		t.Errorf("same name, other case, not plain letters: %v", err)
	}
	if _, err := s.AddRoom(ctx, "Living room", "Upstairs"); err != nil {
		t.Errorf("the same name in another group: %v", err)
	}
	if err := s.UpdateRoom(ctx, f.attic, "living room", "upstairs"); !errors.Is(err, ErrConflict) {
		t.Errorf("renamed to a taken name: %v", err)
	}
	if err := s.UpdateRoom(ctx, f.attic, "ATTIC", "Upstairs"); err != nil {
		t.Errorf("its own name in capitals: %v", err)
	}
	if err := s.UpdateRoom(ctx, 999, "x", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such room: %v", err)
	}

	// Gear in a room has a note, and nothing only a rack has.
	if it := f.gear(t, f.pc); it.Spot != "TV stand" || it.RoomID != f.living || it.RackID != 0 {
		t.Errorf("pc: %+v", it)
	}
	if it := f.gear(t, f.screen); it.Position != 0 || it.Side != "front" || it.Cols != 0 || it.Height != 3 {
		t.Errorf("tv: %+v", it)
	}
	racks, err := s.Racks(ctx)
	must(t, err)
	if len(racks) != 2 || racks[0].RoomID != f.living || racks[1].RoomID != 0 || len(racks[0].Items) != 2 {
		t.Errorf("racks: %+v", racks)
	}

	refused := func(what string, err, want error, words string) {
		t.Helper()
		if !errors.Is(err, want) || !strings.Contains(err.Error(), words) {
			t.Errorf("%s: %v", what, err)
		}
	}
	add := func(it RackItem) error { _, err := s.AddRackItem(ctx, it); return err }
	refused("both", add(RackItem{RoomID: f.living, RackID: f.rack, Kind: "other"}), ErrInvalid, "not both")
	refused("neither", add(RackItem{Kind: "other", Position: 1, Height: 1}), ErrInvalid, "a rack or a room")
	refused("no such room", add(RackItem{RoomID: 999, Kind: "other"}), ErrInvalid, "no such room")
	refused("kind", add(RackItem{RoomID: f.living, Kind: "sofa"}), ErrInvalid, "kind")
	refused("long note", add(RackItem{RoomID: f.living, Kind: "other", Spot: strings.Repeat("x", 81)}), ErrInvalid, "80")
	// A device is in one place, and the message says which.
	refused("room, then rack", add(RackItem{RackID: f.rack, Kind: "computer", DeviceID: "pc", Position: 9, Height: 1}), ErrConflict, "Living room")
	refused("room, then another", add(RackItem{RoomID: f.attic, Kind: "computer", DeviceID: "pc"}), ErrConflict, "Living room")
	refused("rack, then room", add(RackItem{RoomID: f.attic, Kind: "switch", DeviceID: "sw"}), ErrConflict, "mounted in R")
	refused("swap", s.SwapRackItems(ctx, f.sw, f.screen), ErrInvalid, "mounted in a rack")
	refused("on gear in a room", add(RackItem{ShelfID: f.screen, Kind: "computer"}), ErrInvalid, "nothing can stand")

	// Controllers and guests.
	refused("a controller out of placed gear", s.SetBMC(ctx, BMC{DeviceID: "pc", HostDeviceID: "sw"}), ErrConflict, "unlink this device")
	must(t, s.SetBMC(ctx, BMC{DeviceID: "bmc", HostItemID: f.screen}))
	refused("a controller in a room", add(RackItem{RoomID: f.attic, Kind: "other", DeviceID: "bmc"}), ErrConflict, "management controller")
	mustExec(t, s.db, `INSERT INTO device (id, name, kind, guest_kind, source, first_seen, last_seen) VALUES ('vm', 'vm', 'vm', 'vm', 'manual', '', '')`)
	refused("a guest in a room", add(RackItem{RoomID: f.attic, Kind: "other", DeviceID: "vm"}), ErrConflict, "guest")

	// To a rack and back; a shelf with something on it stays.
	must(t, s.UpdateRackItem(ctx, f.screen, RackItem{RackID: f.rack, Kind: "shelf", Label: "tv", Spot: "gone", Position: 5, Height: 1}))
	if it := f.gear(t, f.screen); it.RackID != f.rack || it.RoomID != 0 || it.Spot != "" {
		t.Errorf("moved to the rack: %+v", it)
	}
	must(t, add(RackItem{ShelfID: f.screen, Kind: "computer"}))
	refused("full shelf to a room", s.UpdateRackItem(ctx, f.screen, RackItem{RoomID: f.attic, Kind: "shelf"}), ErrConflict, "take what stands on it off")

	// A rack's room stays when nobody says otherwise.
	must(t, s.UpdateRack(ctx, f.rack, "R", 12, 19, nil))
	if racks, _ = s.Racks(ctx); racks[0].RoomID != f.living {
		t.Error("a rack lost its room")
	}
	none, nowhere := int64(0), int64(999)
	refused("rack in no such room", s.UpdateRack(ctx, f.rack, "R", 12, 19, &nowhere), ErrInvalid, "no such room")
	must(t, s.UpdateRack(ctx, f.rack, "R", 12, 19, &none))
	if racks, _ = s.Racks(ctx); racks[0].RoomID != 0 {
		t.Error("a rack is still in the room")
	}
	if _, err := s.NewRack(ctx, Rack{Name: "N", Units: 3, Width: 19, RoomID: 999}); !errors.Is(err, ErrInvalid) {
		t.Errorf("new rack in no such room: %v", err)
	}
}

func TestRoomCables(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRooms(t)
	s := f.s
	id := func(n int64, err error) int64 { t.Helper(); must(t, err); return n }
	toRoom := id(s.AddRackCable(ctx, RackCable{AItem: f.sw, APort: "p1", BRoom: f.living, Exit: "ignored"}))
	toTV := id(s.AddRackCable(ctx, RackCable{AItem: f.sw, APort: "p2", BItem: f.screen, BPort: "p1"}))
	typed := id(s.AddRackCable(ctx, RackCable{AItem: f.sw, APort: "p3", Exit: "Living room"}))
	if c := f.cable(t, toRoom); c.BRoom != f.living || c.Exit != "Living room" {
		t.Errorf("to the room: %+v", c)
	}
	for _, bad := range []RackCable{
		{AItem: f.sw, APort: "p4", BRoom: 999},
		{AItem: f.sw, APort: "p4", BRoom: f.living, BItem: f.screen, BPort: "p9"},
		{AItem: f.sw, BRoom: f.living},
	} {
		if _, err := s.AddRackCable(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	// The one-cable-per-port rule is the store's own now.
	if _, err := s.AddRackCable(ctx, RackCable{AItem: f.pc, APort: "x", BItem: f.screen, BPort: "p1"}); !errors.Is(err, ErrConflict) {
		t.Errorf("a second cable in a port: %v", err)
	}
	if _, err := s.AddRackCable(ctx, RackCable{AItem: f.sw, APort: "p1", Exit: "x"}); !errors.Is(err, ErrConflict) {
		t.Errorf("a second cable in a port: %v", err)
	}

	// A new name follows the cables that end there, not what was typed.
	must(t, s.UpdateRoom(ctx, f.living, "Lounge", "Downstairs"))
	if c := f.cable(t, toRoom); c.Exit != "Lounge" {
		t.Errorf("after the rename: %+v", c)
	}
	if c := f.cable(t, typed); c.Exit != "Living room" || c.BRoom != 0 {
		t.Errorf("typed text: %+v", c)
	}

	look := func(c int64, l CableLook) RackCable {
		t.Helper()
		must(t, s.UpdateRackCable(ctx, c, l))
		return f.cable(t, c)
	}
	if c := look(toRoom, CableLook{Color: "red", Exit: "Lounge"}); c.BRoom != f.living {
		t.Errorf("another color: %+v", c)
	}
	if c := look(toRoom, CableLook{Exit: "shed"}); c.BRoom != 0 || c.Exit != "shed" {
		t.Errorf("sent somewhere else: %+v", c)
	}
	if c := look(typed, CableLook{BRoom: f.living}); c.BRoom != f.living || c.Exit != "Lounge" {
		t.Errorf("linked to the room: %+v", c)
	}
	if c := look(typed, CableLook{BItem: f.pc, BPort: "eth0"}); c.BRoom != 0 || c.BItem != f.pc || c.Exit != "" {
		t.Errorf("narrowed to gear: %+v", c)
	}
	if c := look(typed, CableLook{BRoom: f.attic}); c.BRoom != f.attic || c.BItem != 0 || c.BPort != "" {
		t.Errorf("unplugged, to a room: %+v", c)
	}
	if err := s.UpdateRackCable(ctx, typed, CableLook{BRoom: f.attic, BItem: f.pc, BPort: "x"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("two far ends: %v", err)
	}

	// Gear keeps its cables from rack to room and between rooms.
	must(t, s.UpdateRackItem(ctx, f.sw, RackItem{RoomID: f.attic, Kind: "switch", DeviceID: "sw"}))
	must(t, s.UpdateRackItem(ctx, f.screen, RackItem{RackID: f.rack, Kind: "other", Label: "tv", Position: 9, Height: 2}))
	if c := f.cable(t, toTV); c.AItem != f.sw || c.BItem != f.screen {
		t.Errorf("after moving both ends: %+v", c)
	}

	// A wall jack takes over the run to the room.
	floor := id(s.AddFloor(ctx, "Ground", 5, 5))
	jack := id(s.AddFloorItem(ctx, FloorItem{FloorID: floor, Kind: "jack", Label: "J", X: 1, Y: 1}))
	must(t, s.SetJackPort(ctx, jack, 1, JackWire{RackItem: f.sw, RackPort: "p3"}))
	if c := f.cable(t, typed); c.JackID != jack || c.BRoom != 0 {
		t.Errorf("run to a jack: %+v", c)
	}
	if c := look(typed, CableLook{BRoom: f.living}); c.JackID != 0 || c.JackPort != 0 || c.BRoom != f.living {
		t.Errorf("from the jack to a room: %+v", c)
	}
}

// Deleting a room with everything in it, and undoing that, gives the same rows with the same ids.
func TestDeleteRoom(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRooms(t)
	s := f.s
	id := func(n int64, err error) int64 { t.Helper(); must(t, err); return n }
	toRoom := id(s.AddRackCable(ctx, RackCable{AItem: f.sw, APort: "p1", BRoom: f.living}))
	toTV := id(s.AddRackCable(ctx, RackCable{AItem: f.sw, APort: "p2", BItem: f.screen, BPort: "p1", Label: "W-1"}))
	fromPC := id(s.AddRackCable(ctx, RackCable{AItem: f.pc, APort: "eth0", BItem: f.patch, BPort: "3"}))
	inside := id(s.AddRackCable(ctx, RackCable{AItem: f.pc, APort: "hdmi", BItem: f.screen, BPort: "hdmi1"}))
	away := id(s.AddRackCable(ctx, RackCable{AItem: f.pc, APort: "usb", Exit: "garden"}))
	otherRoom := id(s.AddRackCable(ctx, RackCable{AItem: f.pc, APort: "usb2", BItem: f.lonely, BPort: "p1"}))
	must(t, s.SetBMC(ctx, BMC{DeviceID: "bmc", HostItemID: f.screen}))
	must(t, s.SetPowerFeeds(ctx, "ups:x", []PowerFeed{{RackItemID: f.screen}, {DeviceID: "pc"}}))
	tables := append(append([]string{}, rackTables...), rackRefTables...)
	dump := func() map[string][]string {
		t.Helper()
		out := map[string][]string{}
		for _, table := range tables {
			out[table] = rowsOf(t, s.db, table)
		}
		return out
	}
	before := dump()

	if err := s.DeleteRoom(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such room: %v", err)
	}
	must(t, s.DeleteRoom(ctx, f.living))
	rooms, err := s.Rooms(ctx)
	must(t, err)
	if len(rooms) != 1 || len(rooms[0].Items) != 1 {
		t.Errorf("rooms left: %+v", rooms)
	}
	racks, err := s.Racks(ctx)
	must(t, err)
	if len(racks) != 2 || racks[0].RoomID != 0 || len(racks[0].Items) != 2 {
		t.Errorf("the rack in it: %+v", racks)
	}
	if n := count(t, s.db, `SELECT count(*) FROM device WHERE id = 'pc'`); n != 1 {
		t.Error("the device left the inventory")
	}
	for _, c := range []struct {
		id, item int64
		port     string
	}{{toRoom, f.sw, "p1"}, {toTV, f.sw, "p2"}, {fromPC, f.patch, "3"}, {otherRoom, f.lonely, "p1"}} {
		got := f.cable(t, c.id)
		if got.AItem != c.item || got.APort != c.port || got.BItem != 0 || got.BPort != "" || got.BRoom != 0 || got.Exit != "Living room" {
			t.Errorf("cable %d: %+v", c.id, got)
		}
	}
	cables, err := s.RackCables(ctx)
	must(t, err)
	if len(cables) != 4 {
		t.Errorf("%d cables left: %d and %d should be gone", len(cables), inside, away)
	}
	checkKeys(t, s.db)

	u, err := s.LastRackUndo(ctx)
	must(t, err)
	if u == nil || u.What != "Removed Living room" {
		t.Fatalf("undo offered: %+v", u)
	}
	if _, err := s.UndoRack(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	after := dump()
	for _, table := range tables {
		if !reflect.DeepEqual(after[table], before[table]) {
			t.Errorf("%s after undo:\n%s\nbefore:\n%s", table, strings.Join(after[table], "\n"), strings.Join(before[table], "\n"))
		}
	}
	checkKeys(t, s.db)
}

// Every change to rooms can be undone, one after the other, down to nothing.
func TestRoomUndo(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newRooms(t)
	s := f.s
	// Two rooms that trade names, and a new one under the name of a renamed one.
	must(t, s.UpdateRoom(ctx, f.attic, "Spare", ""))
	must(t, s.UpdateRoom(ctx, f.living, "Attic", "Upstairs"))
	must(t, s.UpdateRoom(ctx, f.attic, "Living room", ""))
	extra, err := s.AddRoom(ctx, "Extra", "")
	must(t, err)
	must(t, s.UpdateRackItem(ctx, f.lonely, RackItem{RoomID: extra, Kind: "other", Label: "lamp"}))
	for i := 0; ; i++ {
		u, err := s.LastRackUndo(ctx)
		must(t, err)
		if u == nil {
			if i < 10 {
				t.Errorf("only %d steps to undo", i)
			}
			break
		}
		if _, err := s.UndoRack(ctx, u.ID); err != nil {
			t.Fatalf("%s: %v", u.What, err)
		}
		if i == 1 {
			if it := f.gear(t, f.lonely); it.RoomID != f.attic {
				t.Errorf("the lamp: %+v", it)
			}
		}
	}
	rooms, err := s.Rooms(ctx)
	must(t, err)
	racks, err := s.Racks(ctx)
	must(t, err)
	if len(rooms) != 0 || len(racks) != 0 {
		t.Errorf("left: %+v %+v", rooms, racks)
	}
}

// Gear in a room outlives its device, like gear in a rack (decision 0207).
func TestRoomGearStays(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := open(t)
	room, err := s.AddRoom(ctx, "Den", "")
	must(t, err)
	d, err := s.AddManualDevice(ctx, ManualDevice{Name: "box", Kind: model.DeviceKind("server")})
	must(t, err)
	item, err := s.AddRackItem(ctx, RackItem{RoomID: room, Kind: "computer", DeviceID: d, Spot: "shelf"})
	must(t, err)
	must(t, s.DeleteManualDevice(ctx, d))
	rooms, err := s.Rooms(ctx)
	must(t, err)
	if len(rooms[0].Items) != 1 || rooms[0].Items[0].ID != item || rooms[0].Items[0].DeviceID != "" || rooms[0].Items[0].Label != "box" || rooms[0].Items[0].Spot != "shelf" {
		t.Errorf("gear: %+v", rooms[0].Items)
	}
}
