package store

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestFloors(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	cycle(t, s, dumbLab(), time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC))
	st, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sw, client := "", ""
	for _, d := range st.Devices {
		switch d.Name {
		case "sw-core":
			sw = d.ID
		case "c3":
			client = d.ID
		}
	}
	if sw == "" || client == "" {
		t.Fatal("lab devices missing")
	}

	for _, bad := range []struct {
		name string
		w, h float64
	}{{"", 10, 10}, {"f", 0, 10}, {"f", 10, MaxFloorM + 1}, {strings.Repeat("x", 81), 10, 10}} {
		if _, err := s.AddFloor(ctx, bad.name, bad.w, bad.h); !errors.Is(err, ErrInvalid) {
			t.Errorf("AddFloor(%q, %g, %g): %v", bad.name, bad.w, bad.h, err)
		}
	}
	f, err := s.AddFloor(ctx, " Ground ", 12, 8)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFloor(ctx, "Ground", 5, 5); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate floor: %v", err)
	}
	up, err := s.AddFloor(ctx, "Upstairs", 12, 8)
	if err != nil {
		t.Fatal(err)
	}

	// Drawing: checked against the floor.
	walls := Drawing{Walls: []Wall{{X1: 0, Y1: 4, X2: 12, Y2: 4}}, Rooms: []Room{{Name: "Office", Points: [][2]float64{{0, 0}, {6, 0}, {6, 4}}}}}
	if err := s.UpdateFloor(ctx, f, FloorEdit{Name: "Ground", WidthM: 12, HeightM: 8, Drawing: &walls}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Drawing{
		{Walls: []Wall{{X1: 0, Y1: 0, X2: 13, Y2: 0}}},
		{Walls: []Wall{{X1: 1, Y1: 1, X2: 1, Y2: 1}}},
		{Walls: []Wall{{X1: 0, Y1: 0, X2: 1, Y2: 0, Material: "cheese"}}},
		{Rooms: []Room{{Points: [][2]float64{{0, 0}, {1, 1}}}}},
	} {
		if err := s.UpdateFloor(ctx, f, FloorEdit{Name: "Ground", WidthM: 12, HeightM: 8, Drawing: &bad}); !errors.Is(err, ErrInvalid) {
			t.Errorf("drawing %+v: %v", bad, err)
		}
	}
	// Shrinking under the wall keeps nothing outside.
	if err := s.UpdateFloor(ctx, f, FloorEdit{Name: "Ground", WidthM: 10, HeightM: 8}); !errors.Is(err, ErrConflict) {
		t.Errorf("shrink below the drawing: %v", err)
	}

	// Items.
	ap, err := s.AddFloorItem(ctx, FloorItem{FloorID: f, Kind: "device", DeviceID: sw, X: 3, Y: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFloorItem(ctx, FloorItem{FloorID: up, Kind: "device", DeviceID: sw, X: 1, Y: 1}); !errors.Is(err, ErrConflict) {
		t.Errorf("a device placed twice: %v", err)
	}
	for _, bad := range []FloorItem{
		{FloorID: f, Kind: "device", X: 1, Y: 1},
		{FloorID: f, Kind: "device", DeviceID: "nope", X: 1, Y: 1},
		{FloorID: f, Kind: "device", DeviceID: client, X: 13, Y: 1},
		{FloorID: f, Kind: "jack", X: 1, Y: 1},
		{FloorID: f, Kind: "jack", Label: "j", Ports: MaxJackPorts + 1, X: 1, Y: 1},
		{FloorID: f, Kind: "rack", X: 1, Y: 1},
		{FloorID: f, Kind: "lamp", Label: "x", X: 1, Y: 1},
		{FloorID: f, Kind: "other", X: 1, Y: 1},
		{FloorID: f, Kind: "other", Label: "x", Icon: "dragon", X: 1, Y: 1},
	} {
		if _, err := s.AddFloorItem(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("AddFloorItem(%+v): %v", bad, err)
		}
	}
	jack, err := s.AddFloorItem(ctx, FloorItem{FloorID: f, Kind: "jack", Label: "office 1", Ports: 2, X: 0.2, Y: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFloorItem(ctx, FloorItem{FloorID: f, Kind: "jack", Label: "office 1", X: 1, Y: 1}); !errors.Is(err, ErrConflict) {
		t.Errorf("duplicate jack label: %v", err)
	}
	if _, err := s.AddFloorItem(ctx, FloorItem{FloorID: up, Kind: "jack", Label: "office 1", X: 1, Y: 1}); err != nil {
		t.Errorf("same jack label on another floor: %v", err)
	}

	// A rack with a patch panel cabled to a switch.
	rack, err := s.AddRack(ctx, "rack", 6, 19)
	if err != nil {
		t.Fatal(err)
	}
	panel, err := s.AddRackItem(ctx, RackItem{RackID: rack, Kind: "patch", Ports: 24, Position: 2, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	swItem, err := s.AddRackItem(ctx, RackItem{RackID: rack, Kind: "switch", DeviceID: sw, Position: 1, Height: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddRackCable(ctx, RackCable{AItem: panel, APort: "3", BItem: swItem, BPort: "Port 3"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFloorItem(ctx, FloorItem{FloorID: f, Kind: "panel", RackItemID: swItem, X: 1, Y: 1}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a switch placed as a patch panel: %v", err)
	}
	if _, err := s.AddFloorItem(ctx, FloorItem{FloorID: f, Kind: "rack", RackID: rack, X: 6, Y: 6}); err != nil {
		t.Fatal(err)
	}

	// Wiring: a new run, then taking over a cable that already leaves the rack.
	if err := s.SetJackPort(ctx, jack, 1, JackWire{RackItem: panel, RackPort: "r3", Label: "data"}); err != nil {
		t.Fatal(err)
	}
	exitID, err := s.AddRackCable(ctx, RackCable{AItem: panel, APort: "r4", Exit: "office"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetJackPort(ctx, jack, 2, JackWire{RackItem: panel, RackPort: "r4"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		port int
		w    JackWire
		want error
	}{
		{3, JackWire{RackItem: panel, RackPort: "r5"}, ErrInvalid},                           // no port 3
		{1, JackWire{RackItem: panel, RackPort: "3"}, ErrConflict},                           // cabled to the switch
		{1, JackWire{RackItem: panel, RackPort: "r4"}, ErrConflict},                          // runs to port 2
		{1, JackWire{RackItem: panel, RackPort: "r5", DeviceID: sw, Iface: "x"}, ErrInvalid}, // both
		{1, JackWire{RackItem: panel}, ErrInvalid},
		{1, JackWire{DeviceID: "nope", Iface: "eth0"}, ErrInvalid},
	} {
		if err := s.SetJackPort(ctx, jack, bad.port, bad.w); !errors.Is(err, bad.want) {
			t.Errorf("SetJackPort(%d, %+v) = %v, want %v", bad.port, bad.w, err, bad.want)
		}
	}
	if err := s.SetJackPort(ctx, ap, 1, JackWire{}); !errors.Is(err, ErrInvalid) {
		t.Errorf("wiring a device item: %v", err)
	}
	floors, err := s.Floors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var j FloorItem
	for _, it := range floors[0].Items {
		if it.ID == jack {
			j = it
		}
	}
	if len(j.JackPorts) != 2 || j.JackPorts[0].RackPort != "r3" || j.JackPorts[0].Label != "data" ||
		j.JackPorts[1].CableID != exitID {
		t.Fatalf("jack ports = %+v", j.JackPorts)
	}
	exits := func() map[int64]RackCable {
		cs, err := s.RackCables(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m := map[int64]RackCable{}
		for _, c := range cs {
			m[c.ID] = c
		}
		return m
	}
	if c := exits()[exitID]; c.Exit != "Ground · office 1 / 2" || c.JackID != jack || c.JackPort != 2 {
		t.Errorf("taken over cable = %+v", c)
	}

	// Renaming the floor or the jack renames the runs.
	if err := s.UpdateFloorItem(ctx, jack, FloorItem{FloorID: f, Kind: "jack", Label: "study 1", Ports: 2, X: 0.2, Y: 2}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateFloor(ctx, f, FloorEdit{Name: "Ground floor", WidthM: 12, HeightM: 8}); err != nil {
		t.Fatal(err)
	}
	if c := exits()[exitID]; c.Exit != "Ground floor · study 1 / 2" {
		t.Errorf("renamed run = %q", c.Exit)
	}
	if err := s.UpdateFloorItem(ctx, jack, FloorItem{FloorID: f, Kind: "jack", Label: "study 1", Ports: 1, X: 0.2, Y: 2}); !errors.Is(err, ErrConflict) {
		t.Errorf("dropping a wired port: %v", err)
	}
	if err := s.UpdateFloorItem(ctx, jack, FloorItem{FloorID: f, Kind: "device", DeviceID: client, X: 0.2, Y: 2}); !errors.Is(err, ErrInvalid) {
		t.Errorf("changing an item's kind: %v", err)
	}

	// Rewiring port 1 straight to a device removes its run; unwiring port 2
	// removes the cable it took over.
	if err := s.SetJackPort(ctx, jack, 1, JackWire{DeviceID: sw, Iface: "Port 9"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetJackPort(ctx, jack, 2, JackWire{}); err != nil {
		t.Fatal(err)
	}
	cs := exits()
	for _, c := range cs {
		if c.JackID != 0 || c.APort == "r3" || c.APort == "r4" {
			t.Errorf("run left over: %+v", c)
		}
	}
	jack2, err := s.AddFloorItem(ctx, FloorItem{FloorID: up, Kind: "jack", Label: "bed 1", X: 2, Y: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetJackPort(ctx, jack2, 1, JackWire{DeviceID: sw, Iface: "Port 9"}); !errors.Is(err, ErrConflict) {
		t.Errorf("a device port wired to two jacks: %v", err)
	}

	// A cable carrying a routed link is only detached, and plugging the far
	// end of a run into another port ends the run.
	routed, err := s.AddRackCable(ctx, RackCable{AItem: panel, APort: "r7", Exit: "x", LinkID: "link-1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetJackPort(ctx, jack2, 1, JackWire{RackItem: panel, RackPort: "r7"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetJackPort(ctx, jack2, 1, JackWire{}); err != nil {
		t.Fatal(err)
	}
	if c, ok := exits()[routed]; !ok || c.JackID != 0 {
		t.Errorf("routed cable after unwiring = %+v (kept %v)", c, ok)
	}
	if err := s.SetJackPort(ctx, jack2, 1, JackWire{RackItem: panel, RackPort: "r7"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateRackCable(ctx, routed, CableLook{BItem: swItem, BPort: "Port 7"}); err != nil {
		t.Fatal(err)
	}
	if c := exits()[routed]; c.JackID != 0 || c.BItem != swItem {
		t.Errorf("replugged run = %+v", c)
	}

	// Scale: everything grows together.
	if err := s.ScaleFloor(ctx, f, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.ScaleFloor(ctx, f, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("scale by 0: %v", err)
	}
	if err := s.ScaleFloor(ctx, f, 100); !errors.Is(err, ErrInvalid) {
		t.Errorf("scale past the limit: %v", err)
	}
	floors, err = s.Floors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	g := floors[0]
	if g.WidthM != 24 || g.HeightM != 16 || g.Drawing.Walls[0].X2 != 24 || g.Drawing.Rooms[0].Points[1][0] != 12 {
		t.Errorf("scaled floor = %g × %g, %+v", g.WidthM, g.HeightM, g.Drawing)
	}
	for _, it := range g.Items {
		if it.ID == ap && (it.X != 6 || it.Y != 4) {
			t.Errorf("scaled item at %g, %g", it.X, it.Y)
		}
	}

	// Images: raster only, by content.
	if err := s.SetFloorImage(ctx, f, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)); !errors.Is(err, ErrInvalid) {
		t.Errorf("SVG accepted: %v", err)
	}
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	img.Set(1, 1, color.White)
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFloorImage(ctx, f, buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	data, typ, sha, err := s.FloorImage(ctx, f)
	if err != nil || typ != "image/png" || len(sha) != 64 || !bytes.Equal(data, buf.Bytes()) {
		t.Errorf("image = %d bytes %q %q %v", len(data), typ, sha, err)
	}
	if err := s.SetFloorImage(ctx, f, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.FloorImage(ctx, f); !errors.Is(err, ErrNotFound) {
		t.Errorf("removed image: %v", err)
	}

	// Deleting a floor keeps the runs to its jacks, leaving to the old name.
	if err := s.SetJackPort(ctx, jack2, 1, JackWire{}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetJackPort(ctx, jack2, 1, JackWire{RackItem: panel, RackPort: "r9"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteFloor(ctx, up); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range exits() {
		if c.APort == "r9" {
			found = true
			if c.JackID != 0 || c.Exit != "Upstairs · bed 1" {
				t.Errorf("run after its floor went = %+v", c)
			}
		}
	}
	if !found {
		t.Error("the run went with the floor")
	}
	if err := s.DeleteFloor(ctx, up); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
}

func TestWiFiSaved(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	cycle(t, s, dumbLab(), now)
	st, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st.WiFi = []diff.WiFiState{{WiFiAP: model.WiFiAP{DeviceID: st.Devices[0].ID, Source: "unifi",
		Radios:  []model.WiFiRadio{{Band: model.Band5, Channel: 36, TxPowerDBm: model.F(23)}},
		Clients: []model.WiFiClient{{MAC: "02:00:00:00:00:99", Band: model.Band5, SignalDBm: -60}}}, ReadAt: now}}
	if _, err := s.SaveCycle(ctx, st, nil, nil); err != nil {
		t.Fatal(err)
	}
	back, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.WiFi) != 1 || back.WiFi[0].Clients[0].SignalDBm != -60 || !back.WiFi[0].ReadAt.Equal(now) {
		t.Errorf("wifi = %+v", back.WiFi)
	}
}
