package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// DIN rails on a wall (decision 0195): the rails are there from the start and stay; gear is clipped on them.
func TestDINRails(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	cycle(t, s, dumbLab(), time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	for _, n := range []int{0, -1, MaxRails + 1} {
		if _, err := s.AddDIN(ctx, "bad", n); !errors.Is(err, ErrInvalid) {
			t.Errorf("AddDIN(%d): %v", n, err)
		}
	}
	wall, err := s.AddDIN(ctx, "Plant wall", 2)
	if err != nil {
		t.Fatal(err)
	}
	rack, err := s.AddRack(ctx, "Rack", 12, 19)
	if err != nil {
		t.Fatal(err)
	}
	get := func(id int64) Rack {
		t.Helper()
		racks, err := s.Racks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range racks {
			if r.ID == id {
				return r
			}
		}
		t.Fatalf("no rack %d", id)
		return Rack{}
	}
	want := func(err, is error, what string) {
		t.Helper()
		if !errors.Is(err, is) {
			t.Errorf("%s: %v, want %v", what, err, is)
		}
	}
	r := get(wall)
	if !r.DIN() || r.Units != 2 || len(r.Items) != 2 || r.Items[0].Kind != "shelf" || r.Items[0].Preset != "din-rail" || r.Items[1].Position != 2 {
		t.Fatalf("wall %+v", r)
	}
	low, high := r.Items[0], r.Items[1]

	// Things go on a rail, not beside it.
	_, err = s.AddRackItem(ctx, RackItem{RackID: wall, Kind: "switch", Position: 1, Height: 1})
	want(err, ErrInvalid, "a switch without a rail")
	_, err = s.AddRackItem(ctx, RackItem{RackID: wall, Kind: "shelf", Preset: "din-rail", Position: 1, Height: 1})
	want(err, ErrInvalid, "a rail by hand")
	sw, err := s.AddRackItem(ctx, RackItem{Kind: "switch", Label: "sw-line-01", Gear: "fortinet-fsr-112f-poe", ShelfID: high.ID, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	psu, err := s.AddRackItem(ctx, RackItem{Kind: "other", Label: "24 V supply", Orientation: "vertical", ShelfID: high.ID, Slot: 0, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	r = get(wall)
	if n := len(r.Items); n != 4 || r.Items[2].ID != psu || r.Items[2].Orientation != "" || r.Items[3].ID != sw || r.Items[3].Slot != 1 {
		t.Errorf("on the rail %+v", r.Items)
	}
	if got := r.Where(r.Items[3]) + ", " + r.Spot(r.Items[3]); got != "rail 2, rail 2" {
		t.Errorf("where: %s", got)
	}

	// The rails stay: not removed, moved off, swapped with another rack's gear or made something else. A name is fine.
	want(s.DeleteRackItem(ctx, low.ID), ErrInvalid, "remove a rail")
	other, err := s.AddRackItem(ctx, RackItem{RackID: rack, Kind: "shelf", Position: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	for what, change := range map[string]func(*RackItem){
		"to another rack": func(it *RackItem) { it.RackID, it.Position = rack, 5 },
		"on a shelf":      func(it *RackItem) { it.ShelfID = other },
		"another kind":    func(it *RackItem) { it.Kind = "switch" },
	} {
		it := low
		change(&it)
		want(s.UpdateRackItem(ctx, low.ID, it), ErrInvalid, "rail "+what)
	}
	want(s.SwapRackItems(ctx, low.ID, other), ErrInvalid, "swap a rail with a shelf")
	named := low
	named.Label = "Feed rail"
	if err := s.UpdateRackItem(ctx, low.ID, named); err != nil {
		t.Errorf("name a rail: %v", err)
	}

	// Two rails trade places with what is on them.
	if err := s.SwapRackItems(ctx, low.ID, high.ID); err != nil {
		t.Fatal(err)
	}
	if r = get(wall); r.Items[0].ID != high.ID || r.Items[1].Position != 1 || r.Items[1].ShelfID != high.ID {
		t.Errorf("swapped %+v", r.Items)
	}
	if err := s.SwapRackItems(ctx, low.ID, high.ID); err != nil {
		t.Fatal(err)
	}

	// More rails, and fewer as long as nothing is on the ones that go.
	if err := s.UpdateRack(ctx, wall, "Plant wall", 4, 19, nil); err != nil {
		t.Fatal(err)
	}
	if r = get(wall); r.Units != 4 || len(r.Items) != 6 {
		t.Errorf("grown %+v", r)
	}
	want(s.UpdateRack(ctx, wall, "Plant wall", MaxRails+1, 19, nil), ErrInvalid, "too many rails")
	want(s.UpdateRack(ctx, wall, "Plant wall", 1, 19, nil), ErrConflict, "a rail in use goes")
	if err := s.UpdateRack(ctx, wall, "Plant wall", 2, 19, nil); err != nil {
		t.Fatal(err)
	}
	if r = get(wall); len(r.Items) != 4 {
		t.Errorf("shrunk %+v", r.Items)
	}

	// Off the rail and into a rack like anything else, and undo.
	if err := s.UpdateRackItem(ctx, sw, RackItem{RackID: rack, Kind: "switch", Label: "sw-line-01", Position: 8, Height: 3}); err != nil {
		t.Fatal(err)
	}
	u, err := s.LastRackUndo(ctx)
	if err != nil || u == nil {
		t.Fatalf("undo: %v %v", u, err)
	}
	if _, err := s.UndoRack(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if r = get(wall); len(r.Items) != 4 {
		t.Errorf("after undo %+v", r.Items)
	}
	if err := s.DeleteRack(ctx, wall); err != nil {
		t.Fatal(err)
	}
}
