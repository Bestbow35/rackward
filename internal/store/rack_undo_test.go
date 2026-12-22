package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

// Shelves, sides and swaps (decision 0111).
func TestRackShelvesAndSides(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	r, err := s.AddRack(ctx, "R", 10, 19)
	if err != nil {
		t.Fatal(err)
	}
	add := func(it RackItem) int64 {
		t.Helper()
		it.RackID = r
		id, err := s.AddRackItem(ctx, it)
		if err != nil {
			t.Fatalf("%+v: %v", it, err)
		}
		return id
	}
	refused := func(want error, it RackItem) {
		t.Helper()
		it.RackID = r
		if _, err := s.AddRackItem(ctx, it); !errors.Is(err, want) {
			t.Errorf("%+v: %v, want %v", it, err, want)
		}
	}
	item := func(id int64) RackItem {
		t.Helper()
		racks, err := s.Racks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range racks[0].Items {
			if it.ID == id {
				return it
			}
		}
		t.Fatalf("no item %d", id)
		return RackItem{}
	}

	shelf := add(RackItem{Kind: "shelf", Position: 3, Height: 2})
	a := add(RackItem{Kind: "computer", ShelfID: shelf})
	b := add(RackItem{Kind: "computer", ShelfID: shelf, Slot: 9})
	first := add(RackItem{Kind: "computer", ShelfID: shelf, Slot: 0})
	if got := []int{item(first).Slot, item(a).Slot, item(b).Slot}; !reflect.DeepEqual(got, []int{0, 1, 2}) {
		t.Errorf("slots %v", got)
	}
	refused(ErrInvalid, RackItem{Kind: "computer", ShelfID: a}) // on something that is on a shelf
	refused(ErrInvalid, RackItem{Kind: "computer", ShelfID: 999})
	if err := s.UpdateRackItem(ctx, shelf, RackItem{RackID: r, Kind: "shelf", Position: 1, Height: 1}); err != nil {
		t.Fatal(err)
	}
	if it := item(a); it.Position != 1 || it.Height != 1 {
		t.Errorf("a shelf leaves its things behind: %+v", it)
	}
	if err := s.UpdateRackItem(ctx, shelf, RackItem{RackID: r, Kind: "patch", Position: 1, Height: 1}); !errors.Is(err, ErrConflict) {
		t.Errorf("a full shelf turned into a patch panel: %v", err)
	}

	server := add(RackItem{Kind: "server", Position: 5, Height: 2})
	patch := add(RackItem{Kind: "patch", Position: 7, Height: 1})
	refused(ErrConflict, RackItem{Kind: "pdu", Side: "rear", Position: 6, Height: 1})                // behind a server
	refused(ErrConflict, RackItem{Kind: "pdu", Side: "rear", Depth: "full", Position: 7, Height: 1}) // too deep
	if err := s.SwapRackItems(ctx, server, patch); err != nil {                                      // neighbours, 2U and 1U
		t.Fatal(err)
	}
	if item(patch).Position != 5 || item(server).Position != 6 {
		t.Errorf("swap: patch U%d, server U%d", item(patch).Position, item(server).Position)
	}
	add(RackItem{Kind: "pdu", Side: "rear", Position: 5, Height: 1}) // behind the patch panel
	if err := s.SwapRackItems(ctx, server, patch); !errors.Is(err, ErrConflict) {
		t.Errorf("swapped a server into the PDU behind: %v", err)
	}
	if err := s.DeleteRackItem(ctx, shelf); err != nil {
		t.Fatal(err)
	}
	racks, err := s.Racks(ctx)
	if err != nil || len(racks[0].Items) != 3 {
		t.Errorf("a removed shelf leaves things floating: %+v %v", racks, err)
	}
}

// An undo puts back the same IDs, with what a removal took along.
func TestRackUndo(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	if u, err := s.LastRackUndo(ctx); u != nil || err != nil {
		t.Fatalf("nothing done yet: %+v %v", u, err)
	}
	r, _ := s.AddRack(ctx, "R", 10, 19)
	patch, err := s.AddRackItem(ctx, RackItem{RackID: r, Kind: "patch", Label: "Patch A", Position: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRackCable(ctx, RackCable{AItem: patch, APort: "r1", Exit: "office"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO power_feed (feed, rack_item_id, created_at) VALUES ('ups:x', ?, ?)`, patch, time.Now().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	state := func() ([]Rack, []RackCable, int) {
		t.Helper()
		racks, err := s.Racks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		cables, err := s.RackCables(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var feeds int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM power_feed`).Scan(&feeds); err != nil {
			t.Fatal(err)
		}
		return racks, cables, feeds
	}
	undo := func(want string) {
		t.Helper()
		u, err := s.LastRackUndo(ctx)
		if err != nil || u == nil || u.What != want {
			t.Fatalf("offers %+v (%v), want %q", u, err, want)
		}
		if _, err := s.UndoRack(ctx, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	wantRacks, wantCables, wantFeeds := state()
	same := func(what string) {
		t.Helper()
		racks, cables, feeds := state()
		if !reflect.DeepEqual(racks, wantRacks) || !reflect.DeepEqual(cables, wantCables) || feeds != wantFeeds {
			t.Errorf("%s: %+v %+v %d, want %+v %+v %d", what, racks, cables, feeds, wantRacks, wantCables, wantFeeds)
		}
	}

	if err := s.DeleteRackItem(ctx, patch); err != nil {
		t.Fatal(err)
	}
	undo("Removed Patch A")
	same("an item")
	if err := s.DeleteRack(ctx, r); err != nil {
		t.Fatal(err)
	}
	undo("Removed R")
	same("a rack")

	// Typing in a form is one step.
	for _, l := range []string{"P", "Pa", "Panel"} {
		if err := s.UpdateRackItem(ctx, patch, RackItem{RackID: r, Kind: "patch", Label: l, Position: 1, Height: 1}); err != nil {
			t.Fatal(err)
		}
	}
	undo("Changed P")
	same("a form")

	// The racks changed another way: the last change can't be undone any more.
	if err := s.UpdateRackItem(ctx, patch, RackItem{RackID: r, Kind: "patch", Position: 4, Height: 1}); err != nil {
		t.Fatal(err)
	}
	u, _ := s.LastRackUndo(ctx)
	mustExec(t, s.db, `UPDATE rack_cable SET exit = 'kitchen'`)
	if now, err := s.LastRackUndo(ctx); now != nil || err != nil {
		t.Errorf("still offered: %+v %v", now, err)
	}
	if _, err := s.UndoRack(ctx, u.ID); !errors.Is(err, ErrConflict) {
		t.Errorf("undone over another change: %v", err)
	}
}
