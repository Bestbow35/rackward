package store

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// How a card looks (decision 0123): kept beside its place, gone when it looks as usual again.
func TestMapCards(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC), GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	id := next.Devices[0].ID
	save := func(c MapCard) error {
		c.DeviceID = id
		return s.SaveMapCards(ctx, []MapCard{c, {DeviceID: "dev_nope", W: 300}})
	}
	if err := save(MapCard{W: 400, Look: []string{"all", "no-drives"}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.MapCards(ctx)
	if c := got[id]; err != nil || len(got) != 1 || c.W != 400 || c.H != 0 || len(c.Look) != 2 || c.Look[1] != "no-drives" {
		t.Fatalf("cards %+v, %v", got, err)
	}
	for _, bad := range []MapCard{{W: 20}, {H: 1e6}, {Look: []string{"x"}}, {Look: []string{"all", "all"}}} {
		if save(bad) == nil {
			t.Errorf("saved %+v", bad)
		}
	}
	if err := save(MapCard{}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.MapCards(ctx); err != nil || len(got) != 0 {
		t.Errorf("as usual again: %+v, %v", got, err)
	}
}

func TestLayoutRoundTripAndSkipsUnknownDevices(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	id := next.Devices[0].ID
	skipped, err := s.SaveLayout(ctx, []Position{{DeviceID: id, X: 10, Y: 20}, {DeviceID: "dev_nope", X: 1, Y: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(skipped) != 1 || skipped[0] != "dev_nope" {
		t.Errorf("skipped = %v", skipped)
	}
	if _, err := s.SaveLayout(ctx, []Position{{DeviceID: id, X: 30.5, Y: -4}}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Layout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[id].X != 30.5 || got[id].Y != -4 {
		t.Errorf("layout = %+v", got)
	}
	if _, err := s.SaveLayout(ctx, []Position{{DeviceID: id, X: math.NaN()}}); err == nil {
		t.Error("NaN position must be refused")
	}

	// A pinned Wi-Fi device remembers its access point; a plain save forgets it; Clear drops the position.
	ap := next.Devices[1].ID
	if _, err := s.SaveLayout(ctx, []Position{{DeviceID: id, X: 1, Y: 2, Anchor: ap}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Layout(ctx); got[id].Anchor != ap || got[id].X != 1 {
		t.Errorf("anchor = %+v", got[id])
	}
	if _, err := s.SaveLayout(ctx, []Position{{DeviceID: id, X: 3, Y: 4}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Layout(ctx); got[id].Anchor != "" {
		t.Errorf("a save without an anchor keeps %q", got[id].Anchor)
	}
	if err := s.ClearLayout(ctx, []string{id, "dev_nope"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Layout(ctx); len(got) != 0 {
		t.Errorf("after clear: %+v", got)
	}
	if _, err := s.SaveLayout(ctx, []Position{{DeviceID: id, X: 30.5, Y: -4}}); err != nil {
		t.Fatal(err)
	}

	// A cycle that keeps the device keeps its position.
	next2, evs2 := diff.Diff(next, labResult(t), diff.Options{Now: now.Add(time.Minute), GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next2, evs2, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Layout(ctx); len(got) != 1 {
		t.Errorf("layout lost after a cycle: %+v", got)
	}
}

func TestEventFilters(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	next, _ := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	id := next.Devices[0].ID
	evs := []model.Event{
		{TS: now, Kind: model.EventDeviceDown, DeviceID: id, Summary: "a"},
		{TS: now, Kind: model.EventLinkDown, Summary: "b"},
		{TS: now, Kind: model.EventDeviceUp, DeviceID: id, Summary: "c"},
	}
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.Events(ctx, EventQuery{DeviceID: id})
	if err != nil || len(got) != 2 || got[0].Summary != "c" {
		t.Errorf("by device: %+v %v", got, err)
	}
	got, err = s.Events(ctx, EventQuery{Kinds: []string{"link_down", "device_up"}})
	if err != nil || len(got) != 2 {
		t.Errorf("by kind: %+v %v", got, err)
	}
}
