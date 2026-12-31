package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestPowerRoundTripAndRollups(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 26, 12, 10, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	var devID, other string
	for _, d := range next.Devices {
		if d.IsGuest() {
			continue
		}
		if d.Kind == model.KindSwitch {
			other = d.ID
		} else {
			devID = d.ID
		}
	}
	if devID == "" || other == "" {
		t.Fatal("need a physical device and a switch")
	}
	ups := diff.PowerState{PowerInfo: model.PowerInfo{DeviceID: devID, Source: "snmp", Kind: model.PowerUPS, Name: "ups",
		LoadPct: model.F(20), State: model.UPSOnline}, ReadAt: now, Fresh: true}
	plug := diff.PowerState{PowerInfo: model.PowerInfo{DeviceID: devID, Source: "p", Kind: model.PowerPlug, Name: "plug",
		Watts: model.F(10)}, ReadAt: now, Fresh: true}
	next.Power = []diff.PowerState{plug, ups}
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	// A second read in the same hour adds to it; a kept (not fresh) one doesn't.
	plug.Watts, plug.ReadAt = model.F(30), now.Add(5*time.Minute)
	ups.Fresh = false
	next.Power = []diff.PowerState{plug, ups}
	if _, err := s.SaveCycle(ctx, next, nil, nil); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Power) != 2 || *got.Power[0].Watts != 30 || got.Power[0].Fresh {
		t.Errorf("power = %+v", got.Power)
	}
	rs, err := s.PowerRollups(ctx, now.Add(-time.Hour))
	if err != nil || len(rs) != 2 {
		t.Fatalf("rollups %+v %v", rs, err)
	}
	for _, r := range rs {
		switch r.Subject {
		case plug.Key():
			if r.Samples != 2 || r.WSamples != 2 || r.SumW != 40 || *r.MaxW != 30 || !r.Hour.Equal(now.Truncate(time.Hour)) {
				t.Errorf("plug rollup %+v", r)
			}
		case ups.Key():
			if r.Samples != 1 || r.WSamples != 0 || r.MaxW != nil || r.LSamples != 1 || r.SumLoad != 20 {
				t.Errorf("ups rollup %+v", r)
			}
		}
	}
	if _, n, err := s.PruneChecks(ctx, now, now.Add(2*time.Hour)); err != nil || n != 2 {
		t.Errorf("prune: %d %v", n, err)
	}

	// Feeds: a device and an unlinked rack item on the UPS; a linked rack
	// item is stored as its device; the UPS can't power itself.
	rackID, err := s.AddRack(ctx, "Rack", 42, 19)
	if err != nil {
		t.Fatal(err)
	}
	item, err := s.AddRackItem(ctx, RackItem{RackID: rackID, Kind: "server", Label: "old box", Position: 1, Height: 2})
	if err != nil {
		t.Fatal(err)
	}
	linked, err := s.AddRackItem(ctx, RackItem{RackID: rackID, Kind: "switch", DeviceID: other, Position: 5, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	feed := ups.Key()
	if err := s.SetPowerFeeds(ctx, feed, []PowerFeed{{RackItemID: item}, {RackItemID: linked, Outlet: "2"}}); err != nil {
		t.Fatal(err)
	}
	fs, err := s.PowerFeeds(ctx)
	if err != nil || len(fs) != 2 {
		t.Fatalf("feeds %+v %v", fs, err)
	}
	if fs[0].RackItemID != item || fs[1].DeviceID != other || fs[1].Outlet != "2" {
		t.Errorf("feeds %+v", fs)
	}
	if err := s.SetPowerFeeds(ctx, feed, []PowerFeed{{DeviceID: devID}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("feeding itself: %v", err)
	}
	if err := s.SetPowerFeeds(ctx, "server:x/1", nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("a server isn't a feed: %v", err)
	}
	if err := s.DeleteRackItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	if fs, _ := s.PowerFeeds(ctx); len(fs) != 1 {
		t.Errorf("a removed rack item leaves its feed: %+v", fs)
	}
}
