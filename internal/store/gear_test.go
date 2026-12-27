package store

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/Bestbow35/rackward/internal/faceplate"
)

// Migration 00058 adds the exact model and changes nothing else: racks, looks
// and cables saved before it read the same, up and down (decision 0119).
func TestGearMigrationKeepsRacks(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "p.db"), quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	cycle(t, s, dumbLab(), time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	fsys, err := fs.Sub(migrationFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, s.db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 57); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s.db, `INSERT INTO rack (id, name, units) VALUES (1, 'R', 12)`)
	mustExec(t, s.db, `INSERT INTO rack_item (id, rack_id, kind, label, model, preset, ports, position, height) VALUES (1, 1, 'router', 'gw', 'Dream Machine', 'unifi-udm-pro', 9, 12, 1)`)
	mustExec(t, s.db, `INSERT INTO rack_item (id, rack_id, kind, label, preset, ports, position, height) VALUES (2, 1, 'patch', 'panel', 'patch-24', 24, 11, 1)`)
	mustExec(t, s.db, `INSERT INTO rack_cable (a_item, a_port, b_item, b_port, color) VALUES (1, 'p3', 2, '3', 'blue')`)
	mustExec(t, s.db, `INSERT INTO rack_undo (at, what, before, after) VALUES ('2026-11-21T12:00:00Z', 'Added panel', '{}', 'x')`)
	mustExec(t, s.db, `INSERT INTO faceplate_override (device_id, model) SELECT id, 'mikrotik-hex-s' FROM device WHERE name = 'sw-core'`)
	if _, err := p.Up(ctx); err != nil { // to the latest: Racks reads every column
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		racks, err := s.Racks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		cables, err := s.RackCables(ctx)
		if err != nil {
			t.Fatal(err)
		}
		it := racks[0].Items
		if len(it) != 2 || it[1].Preset != "unifi-udm-pro" || it[1].Ports != 9 || it[1].Model != "Dream Machine" || it[1].Gear != "" || it[1].Parts != nil || it[0].Preset != "patch-24" {
			t.Errorf("%s: items %+v", when, it)
		}
		if len(cables) != 1 || cables[0].APort != "p3" || cables[0].BPort != "3" {
			t.Errorf("%s: cables %+v", when, cables)
		}
	}
	check("after 00058")
	if u, err := s.LastRackUndo(ctx); u != nil || err != nil {
		t.Errorf("an undo step from before is still offered: %+v %v", u, err)
	}
	var dev string
	if err := s.db.QueryRowContext(ctx, `SELECT device_id FROM faceplate_override`).Scan(&dev); err != nil {
		t.Fatal(err)
	}
	if o, err := s.FaceplateOverride(ctx, dev); err != nil || o.Model != "mikrotik-hex-s" || o.Parts != nil {
		t.Errorf("the chosen model: %+v %v", o, err)
	}
	// Going back loses only what 00058 added.
	mustExec(t, s.db, `UPDATE rack_item SET gear = 'ubiquiti-udm-pro' WHERE id = 1`)
	if _, err := p.DownTo(ctx, 57); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	check("down and up again")
}

func TestGearOnRackItems(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	r, _ := s.AddRack(ctx, "R", 10, 19)
	it := RackItem{RackID: r, Kind: "server", Position: 1, Height: 2, Preset: "dell-r730-lff", Gear: "dell-r730", Parts: map[string]string{"pcie1": "intel-x520-da2", "bays": "sff16", "psu2": ""}}
	id, err := s.AddRackItem(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	get := func() RackItem {
		t.Helper()
		racks, err := s.Racks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return racks[0].Items[0]
	}
	if g := get(); g.Gear != it.Gear || !reflect.DeepEqual(g.Parts, it.Parts) {
		t.Errorf("saved %q %v", g.Gear, g.Parts)
	}
	it.Gear, it.Parts = "", nil
	if err := s.UpdateRackItem(ctx, id, it); err != nil {
		t.Fatal(err)
	}
	if g := get(); g.Gear != "" || g.Parts != nil {
		t.Errorf("after taking it off: %q %v", g.Gear, g.Parts)
	}
	u, err := s.LastRackUndo(ctx)
	if err != nil || u == nil {
		t.Fatalf("nothing to undo: %v", err)
	}
	if _, err := s.UndoRack(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if g := get(); g.Gear != "dell-r730" || g.Parts["pcie1"] != "intel-x520-da2" {
		t.Errorf("after undo: %q %v", g.Gear, g.Parts)
	}
	for _, bad := range []RackItem{{Gear: "No Such Id!"}, {Gear: "../x"}, {Parts: map[string]string{"a": "b"}}, {Gear: "dell-r730", Parts: map[string]string{"A b": "c"}}} {
		bad.RackID, bad.Kind, bad.Position, bad.Height = r, "server", 5, 1
		if _, err := s.AddRackItem(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q %v: %v", bad.Gear, bad.Parts, err)
		}
	}
}

func TestOwnGear(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	if err := s.SaveCustomGear(ctx, CustomGear{ID: "dell-r730", Data: []byte(`{}`)}); !errors.Is(err, ErrInvalid) {
		t.Errorf("took a built-in id: %v", err)
	}
	if err := s.SaveCustomGear(ctx, CustomGear{ID: "my/box", Data: []byte(`{"brand":"Me"}`)}); err != nil {
		t.Fatal(err)
	}
	r, _ := s.AddRack(ctx, "R", 10, 19)
	id, err := s.AddRackItem(ctx, RackItem{RackID: r, Kind: "other", Position: 1, Height: 1, Gear: "my/box"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCustomGear(ctx, "my/box"); !errors.Is(err, ErrConflict) {
		t.Errorf("removed a model in use: %v", err)
	}
	if err := s.DeleteRackItem(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCustomGear(ctx, "my/box"); err != nil {
		t.Error(err)
	}
	if err := s.DeleteCustomGear(ctx, "my/box"); !errors.Is(err, ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}
	if err := s.SaveFaceplateOverride(ctx, faceplate.Override{DeviceID: "x", Model: "dell-r730", Parts: map[string]string{"ndc": "BAD ID"}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad part: %v", err)
	}
}
