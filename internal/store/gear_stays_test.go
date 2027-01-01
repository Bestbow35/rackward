package store

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
)

func itemByID(t *testing.T, s *Store, id int64) RackItem {
	t.Helper()
	racks, err := s.Racks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range racks {
		for _, it := range r.Items {
			if it.ID == id {
				return it
			}
		}
	}
	t.Fatalf("item %d is gone", id)
	return RackItem{}
}

// Decision 0207: whatever makes a device leave, its gear stays, with all that was known through the device.
func TestGearOutlivesItsDevice(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	state := func(present, listed bool) *diff.State {
		dev := func(id, name string, present bool) diff.Device {
			return diff.Device{Device: model.Device{ID: id, Kind: model.KindSwitch, Name: name, Vendor: "Acme", Model: "S24", Source: "unifi"},
				Present: present, FirstSeen: now, LastSeen: now}
		}
		st := &diff.State{Devices: []diff.Device{dev("dev_ctl", "ilo-01", true), dev("dev_nas", "nas-01", true)}}
		if listed {
			st.Devices = append(st.Devices, dev("dev_sw", "sw-01", present))
		}
		return st
	}
	save := func(t *testing.T, s *Store, st *diff.State) {
		t.Helper()
		if _, err := s.SaveCycle(context.Background(), st, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		manual bool
		leave  func(t *testing.T, s *Store, id string)
	}{
		"a scan drops it": {leave: func(t *testing.T, s *Store, _ string) { save(t, s, state(false, false)) }},
		"removed when gone": {leave: func(t *testing.T, s *Store, id string) {
			save(t, s, state(false, true))
			must(t, s.RemoveDevice(context.Background(), id))
		}},
		"added by hand": {manual: true, leave: func(t *testing.T, s *Store, id string) {
			must(t, s.DeleteManualDevice(context.Background(), id))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx := open(t), context.Background()
			save(t, s, state(true, true))
			sw := "dev_sw"
			if c.manual {
				var err error
				sw, err = s.AddManualDevice(ctx, ManualDevice{Name: "sw-01", Kind: model.KindSwitch, Vendor: "Acme", Model: "S24", Ports: 8})
				must(t, err)
			}
			must(t, s.SaveFaceplateOverride(ctx, faceplate.Override{DeviceID: sw, Model: "acme-s24", Parts: map[string]string{"psu": "psu-a"}}))
			s.SetGearIDs(func(m string) string { return m })

			r, _ := s.AddRack(ctx, "R", 12, 19)
			shelf, err := s.AddRackItem(ctx, RackItem{RackID: r, Kind: "shelf", Position: 3, Height: 2})
			must(t, err)
			item, err := s.AddRackItem(ctx, RackItem{RackID: r, Kind: "switch", DeviceID: sw, ShelfID: shelf})
			must(t, err)
			patch, err := s.AddRackItem(ctx, RackItem{RackID: r, Kind: "patch", Ports: 24, Position: 9, Height: 1})
			must(t, err)
			_, err = s.AddRackRoute(ctx, []RackCable{
				{AItem: item, APort: "Port 1", BItem: patch, BPort: "1", LinkID: "lnk_1"},
				{AItem: patch, APort: "r1", Exit: "desk", LinkID: "lnk_1"},
			})
			must(t, err)
			_, err = s.AddRackCable(ctx, RackCable{AItem: patch, APort: "r2", Exit: "attic", LinkID: "lnk_2"}) // another device's
			must(t, err)
			const ups = "ups:dev_nas/main"
			must(t, s.SetPowerFeeds(ctx, ups, []PowerFeed{{RackItemID: item, Outlet: "3"}}))
			must(t, s.SetBMC(ctx, BMC{DeviceID: "dev_ctl", HostItemID: item}))
			was := itemByID(t, s, item)
			cables, err := s.RackCables(ctx)
			must(t, err)

			c.leave(t, s, sw)

			got := itemByID(t, s, item)
			if got.DeviceID != "" || got.Label != "sw-01" || got.Model != "Acme S24" || got.Gear != "acme-s24" || !maps.Equal(got.Parts, map[string]string{"psu": "psu-a"}) {
				t.Errorf("item = %+v", got)
			}
			if got.RackID != was.RackID || got.Position != was.Position || got.Height != was.Height || got.ShelfID != shelf || got.Slot != was.Slot || got.Side != was.Side {
				t.Errorf("it moved: %+v, was %+v", got, was)
			}
			cables[0].LinkID, cables[1].LinkID = "", "" // the whole route; the other link stays
			after, err := s.RackCables(ctx)
			if err != nil || len(after) != 3 || after[0] != cables[0] || after[1] != cables[1] || after[2] != cables[2] {
				t.Errorf("cables = %+v, want %+v (%v)", after, cables, err)
			}
			if fs, err := s.PowerFeeds(ctx); err != nil || len(fs) != 1 || fs[0].RackItemID != item || fs[0].DeviceID != "" || fs[0].Outlet != "3" || fs[0].Feed != ups {
				t.Errorf("feeds = %+v, %v", fs, err)
			}
			if bs, err := s.BMCs(ctx); err != nil || len(bs) != 1 || bs[0] != (BMC{DeviceID: "dev_ctl", HostItemID: item}) {
				t.Errorf("controllers = %+v, %v", bs, err)
			}
			if u, err := s.LastRackUndo(ctx); err != nil || u != nil {
				t.Errorf("undo is offered over it: %+v, %v", u, err)
			}

			// It can be linked again.
			if c.manual {
				sw = "dev_nas"
			} else {
				save(t, s, state(true, true))
			}
			if got := itemByID(t, s, item); got.DeviceID != "" {
				t.Errorf("linked by itself: %+v", got)
			}
			got.DeviceID = sw
			must(t, s.UpdateRackItem(ctx, item, got))
			if got := itemByID(t, s, item); got.DeviceID != sw {
				t.Errorf("not linked: %+v", got)
			}
		})
	}
}

// What the user typed on the gear stays; a model is named as gear is.
func TestKeptGearNames(t *testing.T) {
	ctx := context.Background()
	known := func(m string) string {
		return map[string]string{"acme-s24": "acme-s24", "acme-old": "nb/acme-old"}[m]
	}
	for name, c := range map[string]struct {
		it          RackItem
		chosen      string // the device's model
		ids         func(string) string
		label, text string
		gear        string
	}{
		"its own label and model": {it: RackItem{Label: "Left switch", Model: "Painted black"}, ids: known, label: "Left switch", text: "Painted black"},
		"its own exact model":     {it: RackItem{Gear: "acme-s8"}, ids: known, label: "sw-01", text: "Acme S24", gear: "acme-s8"},
		"the device's goes first": {it: RackItem{Gear: "acme-s8"}, chosen: "acme-s24", ids: known, label: "sw-01", text: "Acme S24", gear: "acme-s24"},
		"a NetBox type":           {chosen: "acme-old", ids: known, label: "sw-01", text: "Acme S24", gear: "nb/acme-old"},
		"the same NetBox type":    {it: RackItem{Gear: "nb/acme-x"}, chosen: "acme-x", label: "sw-01", text: "Acme S24", gear: "nb/acme-x"},
		"one nobody knows":        {it: RackItem{Gear: "acme-s8"}, chosen: "acme-gone", ids: known, label: "sw-01", text: "Acme S24", gear: "acme-s8"},
		"no library":              {chosen: "acme-s24", label: "sw-01", text: "Acme S24"},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			s.SetGearIDs(c.ids)
			dev, err := s.AddManualDevice(ctx, ManualDevice{Name: "sw-01", Kind: model.KindSwitch, Vendor: "Acme", Model: "Acme S24"})
			must(t, err)
			if c.chosen != "" {
				must(t, s.SaveFaceplateOverride(ctx, faceplate.Override{DeviceID: dev, Model: c.chosen}))
			}
			r, _ := s.AddRack(ctx, "R", 12, 19)
			c.it.RackID, c.it.Kind, c.it.DeviceID, c.it.Position, c.it.Height = r, "switch", dev, 1, 1
			id, err := s.AddRackItem(ctx, c.it)
			must(t, err)
			must(t, s.DeleteManualDevice(ctx, dev))
			if got := itemByID(t, s, id); got.Label != c.label || got.Model != c.text || got.Gear != c.gear {
				t.Errorf("got %q, %q, %q", got.Label, got.Model, got.Gear)
			}
		})
	}
}

// In a media box and on a DIN rail too. A device in no rack leaves nothing behind.
func TestKeptGearPlaces(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	add := func(name string) string {
		t.Helper()
		id, err := s.AddManualDevice(ctx, ManualDevice{Name: name, Kind: model.KindSwitch})
		must(t, err)
		return id
	}
	box, err := s.AddBox(ctx, "Closet", 20)
	must(t, err)
	din, err := s.AddDIN(ctx, "Panel", 2)
	must(t, err)
	var rail int64
	racks, err := s.Racks(ctx)
	must(t, err)
	for _, r := range racks {
		if r.ID == din {
			rail = r.Items[0].ID
		}
	}
	for name, it := range map[string]RackItem{
		"box":  {RackID: box, Kind: "switch", Position: 4, Height: 3, Mount: "upright", Across: "left", Cols: 1},
		"rail": {RackID: din, Kind: "switch", ShelfID: rail},
	} {
		it.DeviceID = add(name)
		id, err := s.AddRackItem(ctx, it)
		must(t, err)
		want := itemByID(t, s, id)
		must(t, s.DeleteManualDevice(ctx, it.DeviceID))
		got := itemByID(t, s, id)
		if got.Label != name || got.DeviceID != "" {
			t.Errorf("%s: %+v", name, got)
		}
		want.DeviceID, want.Label, want.Model, got.Model = "", name, "", ""
		if got.RackID != want.RackID || got.Position != want.Position || got.Height != want.Height || got.Mount != want.Mount ||
			got.Across != want.Across || got.Cols != want.Cols || got.ShelfID != want.ShelfID || got.Slot != want.Slot {
			t.Errorf("%s moved: %+v, was %+v", name, got, want)
		}
	}

	loose := add("loose")
	must(t, s.SetPowerFeeds(ctx, "ups:dev_x/main", []PowerFeed{{DeviceID: loose}}))
	must(t, s.DeleteManualDevice(ctx, loose))
	if fs, err := s.PowerFeeds(ctx); err != nil || len(fs) != 0 {
		t.Errorf("feeds = %+v, %v", fs, err)
	}
	if err := s.DeleteManualDevice(ctx, loose); !errors.Is(err, ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
}
