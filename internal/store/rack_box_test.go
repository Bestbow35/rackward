package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

// A media box (decision 0154): positions are holes, gear lies flat or stands upright, in thirds of the width.
func TestMediaBox(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	cycle(t, s, dumbLab(), time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC))

	for _, holes := range []int{0, MaxRackUnits + 1} {
		if _, err := s.AddBox(ctx, "bad", holes); !errors.Is(err, ErrInvalid) {
			t.Errorf("AddBox(%d): %v", holes, err)
		}
	}
	box, err := s.AddBox(ctx, "Closet", 52)
	if err != nil {
		t.Fatal(err)
	}
	rack, err := s.AddRack(ctx, "Rack", 12, 19)
	if err != nil {
		t.Fatal(err)
	}
	add := func(it RackItem) int64 {
		t.Helper()
		it.RackID = box
		id, err := s.AddRackItem(ctx, it)
		if err != nil {
			t.Fatalf("%+v: %v", it, err)
		}
		return id
	}
	refused := func(it RackItem, want error) {
		t.Helper()
		if it.RackID == 0 {
			it.RackID = box
		}
		if _, err := s.AddRackItem(ctx, it); !errors.Is(err, want) {
			t.Errorf("%+v: %v, want %v", it, err, want)
		}
	}
	get := func(id int64) (Rack, RackItem) {
		t.Helper()
		racks, err := s.Racks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range racks {
			for _, it := range r.Items {
				if it.ID == id {
					return r, it
				}
			}
		}
		t.Fatalf("no item %d", id)
		return Rack{}, RackItem{}
	}

	// A switch strapped flat across the bottom; side and depth mean nothing in a box.
	sw := add(RackItem{Kind: "switch", Label: "sw", Position: 1, Height: 9, Side: "rear", Depth: "half", Edge: "top"})
	r, it := get(sw)
	if !r.Box() || r.Units != 52 || it.Side != "front" || it.Depth != "" || it.Edge != "top" || r.Where(it) != "holes 1–9" {
		t.Errorf("flat switch: %+v in %+v", it, r)
	}
	refused(RackItem{Kind: "other", Position: 9, Height: 2}, ErrConflict)
	refused(RackItem{Kind: "other", Position: 9, Height: 2, Mount: "upright", Across: "left"}, ErrConflict)
	refused(RackItem{Kind: "other", Position: 50, Height: 4}, ErrInvalid)
	refused(RackItem{Kind: "other", Position: 20, Height: 4, Mount: "sideways"}, ErrInvalid)
	refused(RackItem{Kind: "other", Position: 20, Height: 4, Edge: "left"}, ErrInvalid)
	refused(RackItem{Kind: "other", Position: 20, Height: 4, Mount: "upright", Across: "left", Edge: "top"}, ErrInvalid)

	// Two upright things share holes, one on each side; nothing lies across them.
	left := add(RackItem{Kind: "other", Label: "modem", Position: 10, Height: 19, Mount: "upright", Across: "left", Edge: "right"})
	right := add(RackItem{Kind: "other", Label: "ont", Position: 14, Height: 10, Mount: "upright", Across: "right"})
	refused(RackItem{Kind: "other", Position: 28, Height: 2, Mount: "upright", Across: "left"}, ErrConflict)
	refused(RackItem{Kind: "shelf", Position: 25, Height: 4}, ErrConflict)
	r, it = get(left)
	if r.Where(it) != "holes 10–28, left side" {
		t.Errorf("left: %q", r.Where(it))
	}

	// Three upright things fit side by side; a wide flat one leaves a third free beside it.
	middle := add(RackItem{Kind: "other", Label: "hub", Position: 14, Height: 8, Mount: "upright"})
	if r, it = get(middle); it.Cols != 1 || r.Where(it) != "holes 14–21, middle" {
		t.Errorf("middle: %q %+v", r.Where(it), it)
	}
	if err := s.DeleteRackItem(ctx, middle); err != nil {
		t.Fatal(err)
	}
	wide := add(RackItem{Kind: "switch", Label: "wide", Position: 30, Height: 8, Across: "left"})
	beside := add(RackItem{Kind: "other", Position: 30, Height: 8, Mount: "upright", Across: "right"})
	refused(RackItem{Kind: "other", Position: 30, Height: 8, Mount: "upright"}, ErrConflict) // the middle is taken
	refused(RackItem{Kind: "other", Position: 30, Height: 2, Cols: 4}, ErrInvalid)
	refused(RackItem{Kind: "other", Position: 30, Height: 2, Across: "top"}, ErrInvalid)
	for _, id := range []int64{wide, beside} {
		if err := s.DeleteRackItem(ctx, id); err != nil {
			t.Fatal(err)
		}
	}

	// Two things trade places; each keeps the way it is turned.
	if err := s.SwapRackItems(ctx, left, right); err != nil {
		t.Fatal(err)
	}
	if _, it = get(left); it.Across != "right" || it.Position != 14 || it.Edge != "right" {
		t.Errorf("swapped: %+v", it)
	}
	if _, it = get(right); it.Across != "left" || it.Position != 10 || it.Edge != "" {
		t.Errorf("swapped: %+v", it)
	}

	// A shelf lies across; what stands on it is neither upright nor edged.
	shelf := add(RackItem{Kind: "shelf", Position: 40, Height: 6})
	on := add(RackItem{Kind: "computer", ShelfID: shelf, Mount: "upright", Across: "left"})
	if _, it = get(on); it.Mount != "" || it.Position != 40 || it.Height != 6 {
		t.Errorf("on the shelf: %+v", it)
	}
	refused(RackItem{Kind: "computer", ShelfID: right}, ErrInvalid) // upright: nothing stands on it

	// The box can't shrink below what is in it, and undo keeps its form.
	if err := s.UpdateRack(ctx, box, "Closet", 30, 19, nil); !errors.Is(err, ErrConflict) {
		t.Errorf("shrink: %v", err)
	}
	if err := s.DeleteRack(ctx, box); err != nil {
		t.Fatal(err)
	}
	u, err := s.LastRackUndo(ctx)
	if err != nil || u == nil {
		t.Fatal(u, err)
	}
	if _, err := s.UndoRack(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if r, it = get(right); !r.Box() || it.Across != "left" || it.Edge != "" {
		t.Errorf("after undo: %+v in %+v", it, r)
	}

	// Moved to a rack, the box's words are dropped; holes and U don't swap.
	ru, err := s.AddRackItem(ctx, RackItem{RackID: rack, Kind: "switch", Position: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SwapRackItems(ctx, ru, sw); !errors.Is(err, ErrInvalid) {
		t.Errorf("swap across: %v", err)
	}
	_, it = get(right)
	it.RackID, it.Position, it.Height = rack, 5, 1
	if err := s.UpdateRackItem(ctx, right, it); err != nil {
		t.Fatal(err)
	}
	if r, it = get(right); it.Mount != "" || it.Edge != "" || r.Where(it) != "U5" {
		t.Errorf("in the rack: %+v", it)
	}
}

// Undo puts back everything about an item in a media box, and the steps before it stay (the racks are what they were).
func TestMediaBoxUndo(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	box, err := s.AddBox(ctx, "Closet", 52)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.AddRackItem(ctx, RackItem{RackID: box, Kind: "other", Position: 10, Height: 8, Mount: "upright", Across: "left", Edge: "right"})
	if err != nil {
		t.Fatal(err)
	}
	get := func() RackItem {
		t.Helper()
		racks, err := s.Racks(ctx)
		if err != nil || len(racks) != 1 || len(racks[0].Items) != 1 {
			t.Fatal(racks, err)
		}
		return racks[0].Items[0]
	}
	steps := []RackItem{get()}
	for _, change := range []func(*RackItem){
		func(it *RackItem) { it.Across = "right" },
		func(it *RackItem) { it.Mount, it.Edge, it.Cols, it.Height = "", "bottom", 2, 5 },
		func(it *RackItem) { it.Across, it.Cols, it.Edge = "", 3, "" },
	} {
		it := get()
		change(&it)
		if err := s.UpdateRackItem(ctx, id, it); err != nil {
			t.Fatal(err)
		}
		steps = append(steps, get())
	}
	for i := len(steps) - 2; i >= 0; i-- {
		u, err := s.LastRackUndo(ctx)
		if err != nil || u == nil {
			t.Fatalf("step %d: nothing to undo (%v)", i, err)
		}
		if _, err := s.UndoRack(ctx, u.ID); err != nil {
			t.Fatal(err)
		}
		if got := get(); !reflect.DeepEqual(got, steps[i]) {
			t.Errorf("undone to step %d: %+v, want %+v", i, got, steps[i])
		}
	}
}

// What holds other things isn't turned upright under them, and a shelf that trades places has no side.
func TestMediaBoxShelves(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	box, err := s.AddBox(ctx, "Closet", 52)
	if err != nil {
		t.Fatal(err)
	}
	add := func(it RackItem) RackItem {
		t.Helper()
		it.RackID = box
		id, err := s.AddRackItem(ctx, it)
		if err != nil {
			t.Fatal(err)
		}
		it.ID = id
		return it
	}
	pi := add(RackItem{Kind: "computer", Position: 1, Height: 6})
	on := add(RackItem{Kind: "computer", ShelfID: pi.ID})
	pi.Mount = "upright"
	if err := s.UpdateRackItem(ctx, pi.ID, pi); !errors.Is(err, ErrConflict) {
		t.Errorf("turned with something on it: %v", err)
	}
	if err := s.DeleteRackItem(ctx, on.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateRackItem(ctx, pi.ID, pi); err != nil {
		t.Errorf("turned when empty: %v", err)
	}

	shelf := add(RackItem{Kind: "shelf", Position: 20, Height: 6})
	side := add(RackItem{Kind: "other", Position: 30, Height: 6, Mount: "upright", Across: "left"})
	if err := s.SwapRackItems(ctx, shelf.ID, side.ID); err != nil {
		t.Fatal(err)
	}
	racks, err := s.Racks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range racks[0].Items {
		if it.ID == shelf.ID && (it.Across != "" || racks[0].Where(it) != "holes 30–35") {
			t.Errorf("swapped shelf: %q %+v", racks[0].Where(it), it)
		}
	}
}
