package store

import (
	"errors"
	"io/fs"
	"reflect"
	"testing"

	"github.com/pressly/goose/v3"
)

func TestRackPanelIDs(t *testing.T) {
	ctx, s := t.Context(), open(t)
	left, _ := s.AddRack(ctx, "Left", 12, 19)
	right, _ := s.AddRack(ctx, "Right", 12, 19)
	add := func(it RackItem) int64 {
		t.Helper()
		id, err := s.AddRackItem(ctx, it)
		if err != nil {
			t.Fatal(it, err)
		}
		return id
	}
	for _, bad := range []string{"ABC", "A1", "A-B", "A B", "é", "ı", "ſ"} {
		if _, err := s.AddRackItem(ctx, RackItem{RackID: left, Kind: "patch", PanelID: bad, Position: 1, Height: 1}); !errors.Is(err, ErrInvalid) {
			t.Errorf("panel ID %q: %v", bad, err)
		}
	}
	if _, err := s.AddRackItem(ctx, RackItem{RackID: left, Kind: "switch", PanelID: "A", Position: 1, Height: 1}); !errors.Is(err, ErrInvalid) {
		t.Errorf("ID on a switch: %v", err)
	}

	shelf := add(RackItem{RackID: left, Kind: "shelf", Position: 1, Height: 1})
	add(RackItem{ShelfID: shelf, Kind: "patch", PanelID: " a "})
	xy := add(RackItem{RackID: left, Kind: "patch", PanelID: "xy", Position: 2, Height: 1})
	a := add(RackItem{RackID: right, Kind: "patch", PanelID: "A", Position: 3, Height: 1})
	add(RackItem{RackID: right, Kind: "patch", Position: 4, Height: 1})
	add(RackItem{RackID: right, Kind: "patch", PanelID: " ", Position: 5, Height: 1})
	before, err := s.Racks(ctx)
	if err != nil || len(before) != 2 || len(before[0].Items) != 3 || before[0].Items[1].PanelID != "A" || before[0].Items[2].PanelID != "XY" {
		t.Fatal(before, err)
	}
	for _, it := range []RackItem{
		{RackID: left, Kind: "patch", PanelID: "a", Position: 6, Height: 1},
		{RackID: right, Kind: "patch", PanelID: "A", ShelfID: shelf},
	} {
		if _, err := s.AddRackItem(ctx, it); !errors.Is(err, ErrConflict) {
			t.Errorf("duplicate %v: %v", it, err)
		}
	}
	if err := s.UpdateRackItem(ctx, xy, RackItem{RackID: left, Kind: "patch", PanelID: "A", Position: 2, Height: 1}); !errors.Is(err, ErrConflict) {
		t.Errorf("renamed to a duplicate: %v", err)
	}
	if err := s.UpdateRackItem(ctx, shelf, RackItem{RackID: right, Kind: "shelf", Position: 1, Height: 1}); !errors.Is(err, ErrConflict) {
		t.Errorf("carried a duplicate on a shelf: %v", err)
	}
	if err := s.UpdateRackItem(ctx, a, RackItem{RackID: left, Kind: "patch", PanelID: "A", Position: 3, Height: 1}); !errors.Is(err, ErrConflict) {
		t.Errorf("moved a duplicate: %v", err)
	}
	if err := s.SwapRackItems(ctx, xy, a); !errors.Is(err, ErrConflict) {
		t.Errorf("swapped in a duplicate: %v", err)
	}
	if got, err := s.Racks(ctx); err != nil || !reflect.DeepEqual(got, before) {
		t.Fatal("refused changes must roll back", got, err)
	}
	// The shelf takes its A to the right as the other A goes left.
	if err := s.SwapRackItems(ctx, shelf, a); err != nil {
		t.Fatal("valid swap", err)
	}
	undoPanelEdit(t, s)
	if got, err := s.Racks(ctx); err != nil || !reflect.DeepEqual(got, before) {
		t.Fatal("undo swap", got, err)
	}
}

func undoPanelEdit(t *testing.T, s *Store) {
	t.Helper()
	u, err := s.LastRackUndo(t.Context())
	if err != nil || u == nil {
		t.Fatal("missing undo", err)
	}
	if _, err := s.UndoRack(t.Context(), u.ID); err != nil {
		t.Fatal(err)
	}
}

// A panel cabled before migration keeps both ends and the pending undo step.
func TestRackMigration100(t *testing.T) {
	ctx, s := t.Context(), open(t)
	fsys, err := fs.Sub(migrationFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, s.db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 99); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s.db, `INSERT INTO rack (id, name, units) VALUES (1, 'R', 12)`)
	mustExec(t, s.db, `INSERT INTO rack_item (id, rack_id, kind, label, position, height, ports) VALUES (1, 1, 'patch', 'Office', 5, 1, 24)`)
	if _, err := s.AddRackRoute(ctx, []RackCable{{AItem: 1, APort: "24", Exit: "Switch"}, {AItem: 1, APort: "r24", Exit: "Desk"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	check := func(id string, cables int) RackItem {
		t.Helper()
		rs, err := s.Racks(ctx)
		if err != nil || len(rs) != 1 || len(rs[0].Items) != 1 {
			t.Fatal(rs, err)
		}
		it := rs[0].Items[0]
		if it.PanelID != id || it.Label != "Office" || it.Ports != 24 {
			t.Fatalf("want panel ID %q, got %+v", id, it)
		}
		if cs, err := s.RackCables(ctx); err != nil || len(cs) != cables || cables > 0 && (cs[0].APort != "24" || cs[1].APort != "r24") {
			t.Fatal("cables", cs, err)
		}
		return it
	}
	it := check("", 2)
	it.PanelID = "a"
	if err := s.UpdateRackItem(ctx, it.ID, it); err != nil {
		t.Fatal(err)
	}
	check("A", 2)
	undoPanelEdit(t, s)
	check("", 2)
	undoPanelEdit(t, s)
	check("", 0)
}
