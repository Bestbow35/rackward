package store

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// The cable can move and the browser and server can restart without moving
// the device out of the rack. Children need not be sent after their parents.
func TestMapZonesSurviveRediscovery(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "map.db")
	s, err := Open(ctx, path, quiet())
	must(t, err)
	now := time.Now()
	snaps := dumbLab()
	cycle(t, s, snaps, now)
	st, err := s.LoadState(ctx)
	must(t, err)
	var id string
	for _, d := range st.Devices {
		if d.Name == "c5" {
			id = d.ID
		}
	}
	if id == "" || !slices.Contains(linkSet(t, s), "sw-core:Port18-c5: fdb") {
		t.Fatal("expected c5 on port 18")
	}
	zones := []MapZone{
		{ID: "rack-1", Name: "Rack 01", Color: "teal", Parent: "dc", X: -10, Y: 40, W: 320, H: 190, Locked: true, Members: []string{id}},
		{ID: "dc", Name: "Data center", Color: "blue", X: -60, Y: -30, W: 500, H: 400, Follow: true, Members: []string{}},
	}
	_, err = s.EditLayout(ctx, LayoutEdit{Zones: zones, Positions: []Position{{DeviceID: id, X: 15, Y: 80}}})
	must(t, err)
	must(t, s.Close())
	s, err = Open(ctx, path, quiet())
	must(t, err)
	defer s.Close()
	// Two successful scans miss c5. The user moves its zone while it is away.
	cycle(t, s, nil, now.Add(time.Minute))
	cycle(t, s, nil, now.Add(2*time.Minute))
	checkPlace := func(present bool, x, y float64) {
		t.Helper()
		state, err := s.LoadState(ctx)
		must(t, err)
		found := false
		for _, d := range state.Devices {
			if d.ID == id {
				found = d.Present == present
			}
		}
		if !found {
			t.Fatalf("expected c5 with original ID and present=%v", present)
		}
		got, err := s.MapZones(ctx)
		must(t, err)
		if !reflect.DeepEqual(got, zones) {
			t.Errorf("zones: %+v", got)
		}
		if at, err := s.Layout(ctx); err != nil || at[id].X != x || at[id].Y != y {
			t.Errorf("position for c5: %+v, %v", at, err)
		}
	}
	checkPlace(false, 15, 80)
	zones[0].X += 60
	_, err = s.EditLayout(ctx, LayoutEdit{Zones: zones, Positions: []Position{{DeviceID: id, X: 75, Y: 80}}})
	must(t, err)
	for i := range snaps[0].FDB {
		e := &snaps[0].FDB[i]
		if e.Port == "Port18" {
			e.Port = "Port17"
		} else {
			e.Port = "Port18"
		}
	}
	cycle(t, s, snaps, now.Add(3*time.Minute))
	if links := linkSet(t, s); !slices.Contains(links, "sw-core:Port17-c5: fdb") {
		t.Fatalf("c5 should have moved to port 17: %v", links)
	}
	checkPlace(true, 75, 80)
}

func TestMapZoneMovesWiFiPins(t *testing.T) {
	ctx := t.Context()
	s := open(t)
	ap, err := s.AddManualDevice(ctx, ManualDevice{Name: "ap-hall"})
	must(t, err)
	client, err := s.AddManualDevice(ctx, ManualDevice{Name: "phone"})
	must(t, err)
	_, err = s.SaveLayout(ctx, []Position{{DeviceID: client, Anchor: ap, X: 90, Y: 150}})
	must(t, err)
	zones := []MapZone{{ID: "hall", Name: "Hall", Color: "blue", W: 320, H: 240, Members: []string{ap}}}
	move := func(zs []MapZone, x, y, wantX, wantY float64) {
		t.Helper()
		_, err := s.EditLayout(ctx, LayoutEdit{Zones: zs, Positions: []Position{{DeviceID: ap, X: x, Y: y}}})
		must(t, err)
		at, err := s.Layout(ctx)
		must(t, err)
		if p := at[client]; p.Anchor != ap || p.X != wantX || p.Y != wantY {
			t.Fatalf("pinned client after moving AP to %v, %v: %+v", x, y, p)
		}
	}
	move(zones, 10, 10, 90, 150) // no previous AP place
	move(nil, 50, 30, 90, 150)   // an ordinary position save
	move(zones, 75, 10, 115, 130)
	move(zones, 50, 30, 90, 150) // undo
}

func TestMapZoneEditAtomic(t *testing.T) {
	ctx := t.Context()
	s := open(t)
	id, err := s.AddManualDevice(ctx, ManualDevice{Name: "sw-core"})
	must(t, err)
	z := MapZone{ID: "rack", Name: "Rack", Color: "slate", W: 200, H: 96, Members: []string{id, "dev_gone"}}
	_, err = s.EditLayout(ctx, LayoutEdit{Positions: []Position{{DeviceID: id, X: 15}}, Zones: []MapZone{z}})
	must(t, err)
	z.Parent = z.ID
	_, err = s.EditLayout(ctx, LayoutEdit{
		Clear: []string{id}, Positions: []Position{{DeviceID: id, X: 20}},
		Cards: []MapCard{{DeviceID: id, W: 300}}, Zones: []MapZone{z}, NoZone: []string{id},
	})
	if err == nil {
		t.Fatal("accepted a circular parent")
	}
	if at, err := s.Layout(ctx); err != nil || at[id].X != 15 {
		t.Errorf("failed edit changed positions: %+v, %v", at, err)
	}
	if cards, err := s.MapCards(ctx); err != nil || len(cards) != 0 {
		t.Errorf("failed edit changed cards: %+v, %v", cards, err)
	}
	if zones, err := s.MapZones(ctx); err != nil || len(zones) != 1 || zones[0].Parent != "" || !slices.Equal(zones[0].Members, []string{id}) {
		t.Fatalf("zone after failed edit: %+v, %v", zones, err)
	}
	if none, err := s.NoZone(ctx); err != nil || none != nil {
		t.Errorf("failed edit changed who is in no zone: %v, %v", none, err)
	}
	_, err = s.EditLayout(ctx, LayoutEdit{NoZone: []string{id, id, "dev_gone"}})
	must(t, err)
	if none, err := s.NoZone(ctx); err != nil || !slices.Equal(none, []string{id}) {
		t.Errorf("in no zone: %v, %v", none, err)
	}
	must(t, s.DeleteManualDevice(ctx, id))
	if none, err := s.NoZone(ctx); err != nil || none != nil {
		t.Errorf("in no zone after device deletion: %v, %v", none, err)
	}
	if at, err := s.Layout(ctx); err != nil || len(at) != 0 {
		t.Errorf("positions after device deletion: %+v, %v", at, err)
	}
	if zones, err := s.MapZones(ctx); err != nil || len(zones) != 1 || zones[0].Members == nil || len(zones[0].Members) != 0 {
		t.Errorf("zone after device deletion: %+v, %v", zones, err)
	}
}

func TestMapZoneValidation(t *testing.T) {
	a := MapZone{ID: "a", Name: strings.Repeat("É", 64), Color: "amber", W: 200, H: 96, Members: []string{"dev_one"}}
	b := MapZone{ID: "b", Name: "Lab", Parent: "a", Color: "purple", W: 300, H: 160}
	if err := checkZones([]MapZone{a, b}); err != nil {
		t.Fatal(err)
	}
	for name, modify := range map[string]func(*MapZone){
		"id":        func(z *MapZone) { z.ID = "bad id" },
		"duplicate": func(z *MapZone) { z.ID = "b" },
		"name":      func(z *MapZone) { z.Name = " " },
		"too long":  func(z *MapZone) { z.Name += "x" },
		"control":   func(z *MapZone) { z.Name = "x\ny" },
		"color":     func(z *MapZone) { z.Color = "other" },
		"small":     func(z *MapZone) { z.W-- },
		"large":     func(z *MapZone) { z.H = 1_000_001 },
		"position":  func(z *MapZone) { z.X = -1_000_001 },
		"orphan":    func(z *MapZone) { z.Parent = "missing" },
		"cycle":     func(z *MapZone) { z.Parent = "b" },
	} {
		z := a
		modify(&z)
		if checkZones([]MapZone{z, b}) == nil {
			t.Errorf("accepted %s", name)
		}
	}
	b.Members = a.Members
	if checkZones([]MapZone{a, b}) == nil {
		t.Error("device assigned twice")
	}
}
