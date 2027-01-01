package api

import (
	"context"
	"encoding/csv"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Rooms over the API (decision 0210): add, rename, put gear in one, cable to it, remove, undo.
func TestRoomAPI(t *testing.T) {
	st, state := labStore(t)
	u := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}}).URL
	add := func(path, body string) string {
		t.Helper()
		resp, got := do(t, nil, "POST", u+path, body)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("POST %s %s: %d %s", path, body, resp.StatusCode, got)
		}
		return strconv.FormatInt(decode[struct{ ID int64 }](t, got).ID, 10)
	}
	status := func(method, path, body string, want int) string {
		t.Helper()
		resp, got := do(t, nil, method, u+path, body)
		if resp.StatusCode != want {
			t.Errorf("%s %s %s: %d %s, want %d", method, path, body, resp.StatusCode, got, want)
		}
		return got
	}
	type places struct {
		Racks  []store.Rack
		Rooms  []store.HomeRoom
		Cables []store.RackCable
		Undo   *store.RackUndo
	}
	get := func() places { t.Helper(); return decode[places](t, status("GET", "/api/racks", "", 200)) }

	if got := status("GET", "/api/racks", "", 200); !strings.Contains(got, `"rooms":[]`) {
		t.Errorf("no rooms: %s", got)
	}
	room := add("/api/rooms", `{"name": "Living room", "group": "Ground floor"}`)
	status("POST", "/api/rooms", `{"name": " "}`, 400)
	status("POST", "/api/rooms", `{"name": "x", "floor": 1}`, 400)
	status("POST", "/api/rooms", `{"name": "LIVING room", "group": "ground floor"}`, 409)
	status("PUT", "/api/rooms/999", `{"name": "x"}`, 404)

	// Works with no rack at all.
	dev := state.Devices[0].ID
	tv := add("/api/rack-items", `{"room_id": `+room+`, "spot": "TV stand", "kind": "other", "label": "tv", "ports": 1}`)
	status("POST", "/api/rack-items", `{"room_id": `+room+`, "rack_id": 1, "kind": "other"}`, 400)
	add("/api/rack-items", `{"room_id": `+room+`, "kind": "other", "device_id": "`+dev+`"}`)

	rack := add("/api/racks", `{"name": "Main", "units": 12, "room_id": `+room+`}`)
	if got := status("POST", "/api/rack-items", `{"rack_id": `+rack+`, "kind": "server", "device_id": "`+dev+`", "position": 1, "height": 1}`, 409); !strings.Contains(got, "Living room") {
		t.Errorf("doesn't say where the device is: %s", got)
	}
	status("PUT", "/api/racks/"+rack, `{"name": "Main rack", "units": 12}`, 200)
	if r := get().Racks[0]; strconv.FormatInt(r.RoomID, 10) != room {
		t.Errorf("a client that knows no rooms took the rack out of its room: %+v", r)
	}
	status("PUT", "/api/racks/"+rack, `{"name": "Main rack", "units": 12, "room_id": 0}`, 200)
	if r := get().Racks[0]; r.RoomID != 0 {
		t.Errorf("rack still in a room: %+v", r)
	}

	sw := add("/api/rack-items", `{"rack_id": `+rack+`, "kind": "switch", "label": "sw", "ports": 8, "position": 2, "height": 1}`)
	cable := add("/api/rack-cables", `{"a_item": `+sw+`, "a_port": "p1", "b_room": `+room+`, "color": "blue"}`)
	status("PUT", "/api/rooms/"+room, `{"name": "Lounge", "group": "Ground floor"}`, 200)
	got := get()
	if len(got.Rooms) != 1 || got.Rooms[0].Name != "Lounge" || len(got.Rooms[0].Items) != 2 || got.Rooms[0].Items[0].Spot != "TV stand" ||
		len(got.Cables) != 1 || got.Cables[0].Exit != "Lounge" || got.Cables[0].BRoom != got.Rooms[0].ID {
		t.Errorf("after the rename: %+v", got)
	}
	status("PUT", "/api/rack-cables/"+cable, `{"color": "red", "label": "", "media": "", "speed_mbps": 0, "exit": "", "b_item": `+tv+`, "b_port": "p1"}`, 200)
	status("DELETE", "/api/rooms/"+room, "", 204)
	status("DELETE", "/api/rooms/"+room, "", 404)
	got = get()
	if len(got.Rooms) != 0 || len(got.Racks) != 1 || len(got.Cables) != 1 || got.Cables[0].Exit != "Lounge" || got.Undo == nil {
		t.Fatalf("after removing the room: %+v", got)
	}
	status("POST", "/api/racks/undo", `{"id": `+strconv.FormatInt(got.Undo.ID, 10)+`}`, 200)
	if got = get(); len(got.Rooms) != 1 || len(got.Rooms[0].Items) != 2 || strconv.FormatInt(got.Cables[0].BItem, 10) != tv {
		t.Errorf("after undo: %+v", got)
	}
}

// Whoever reads where gear is or what a cable joins has to know gear in rooms too.
func TestRoomReaders(t *testing.T) {
	st, state := labStore(t)
	ctx := context.Background()
	u := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}}).URL
	id := func(n int64, err error) int64 {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	var dev, ctl *diff.Device
	for i := range state.Devices {
		switch d := &state.Devices[i]; {
		case d.IsGuest() || !d.Present:
		case d.Kind == model.KindServer && dev == nil:
			dev = d
		case d.Kind != model.KindSwitch && ctl == nil:
			ctl = d
		}
	}
	if dev == nil || ctl == nil {
		t.Fatal("the recorded lab has no server")
	}
	room := id(st.AddRoom(ctx, "Den", ""))
	rack := id(st.AddRack(ctx, "R1", 12, 19))
	box := id(st.AddRackItem(ctx, store.RackItem{RoomID: room, Kind: "server", DeviceID: dev.ID, Spot: "Under the desk"}))
	tv := id(st.AddRackItem(ctx, store.RackItem{RoomID: room, Kind: "other", Label: "den-tv"}))
	panel := id(st.AddRackItem(ctx, store.RackItem{RackID: rack, Kind: "patch", Label: "pp", Ports: 24, Position: 1, Height: 1}))
	id(st.AddRackCable(ctx, store.RackCable{AItem: panel, APort: "1", BItem: box, BPort: "eth7", Label: "W-7"}))
	id(st.AddRackCable(ctx, store.RackCable{AItem: panel, APort: "2", BItem: tv, BPort: "p1", Label: "W-8"}))
	id(st.AddRackCable(ctx, store.RackCable{AItem: panel, APort: "3", BRoom: room, Label: "W-9"}))
	if err := st.SetBMC(ctx, store.BMC{DeviceID: ctl.ID, HostItemID: tv}); err != nil {
		t.Fatal(err)
	}
	floor := id(st.AddFloor(ctx, "Ground", 9, 9))
	jack := id(st.AddFloorItem(ctx, store.FloorItem{FloorID: floor, Kind: "jack", Label: "J", X: 1, Y: 1, Ports: 2}))
	for port, rp := range []string{"r1", "r2"} {
		if err := st.SetJackPort(ctx, jack, port+1, store.JackWire{RackItem: panel, RackPort: rp}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(path string) string {
		t.Helper()
		resp, body := do(t, nil, "GET", u+path, "")
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s: %d %s", path, resp.StatusCode, body)
		}
		return body
	}
	const where = "Den · Under the desk"

	t.Run("device page and controller", func(t *testing.T) {
		if got := get("/api/devices/" + dev.ID); !strings.Contains(got, where) {
			t.Errorf("no place: %s", got)
		}
		if got := get("/api/devices/" + ctl.ID); !strings.Contains(got, `"name":"den-tv"`) {
			t.Errorf("no host: %s", got)
		}
	})
	t.Run("assets", func(t *testing.T) {
		if got := get("/api/assets"); !strings.Contains(got, where) {
			t.Error("no place")
		}
	})
	t.Run("export", func(t *testing.T) {
		recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(get("/api/devices.csv"), "\uFEFF"))).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(recs, func(r []string) bool { return r[14] == dev.ID && r[7] == where }) {
			t.Error("no place")
		}
	})
	t.Run("labels", func(t *testing.T) {
		got := decode[LabelOptions](t, get("/api/labels/options"))
		ends := map[string]string{}
		for _, c := range got.Cables {
			ends[c.Tag] = c.B.Device
		}
		if ends["W-7"] == "" || ends["W-8"] != "den-tv" || ends["W-9"] != "Den" {
			t.Errorf("cables: %v", ends)
		}
	})
	t.Run("port map", func(t *testing.T) {
		got := get("/api/portmap?format=cables")
		for _, want := range []string{where, "den-tv", "Den"} {
			if !strings.Contains(got, want) {
				t.Errorf("no %q in %s", want, got)
			}
		}
		if got := get("/api/portmap?format=csv"); !strings.Contains(got, "den-tv") {
			t.Error("gear in a room that is no device isn't listed")
		}
	})
	t.Run("wall jacks", func(t *testing.T) {
		got := get("/api/floors")
		if !strings.Contains(got, "("+where+")") || !strings.Contains(got, "den-tv port 1 (Den)") || strings.Contains(got, "is gone") {
			t.Errorf("traces: %s", got)
		}
	})
	t.Run("power", func(t *testing.T) {
		got := decode[PowerReport](t, get("/api/power"))
		for _, r := range got.Racks {
			if r.ID == 0 || r.Name == "Den" {
				t.Errorf("a room counted as a rack: %+v", r)
			}
		}
		if !slices.ContainsFunc(got.Choices, func(c PowerChoice) bool { return c.RackItemID == tv && c.Rack == "Den" }) ||
			!slices.ContainsFunc(got.Choices, func(c PowerChoice) bool { return c.DeviceID == dev.ID && c.Rack == "Den" }) {
			t.Errorf("choices: %+v", got.Choices)
		}
	})
	t.Run("recovery document", func(t *testing.T) {
		if got := get("/api/dr.md"); !strings.Contains(got, "- **Room:** Den · Under the desk") {
			t.Error("no room")
		}
	})
}

// A room's name says more about somebody's home than a rack's does: the showcase has none of it.
func TestShowcaseHidesRooms(t *testing.T) {
	st, state, rack := showcaseStore(t)
	ctx := context.Background()
	room, err := st.AddRoom(ctx, "Marys nursery", "Granny annex")
	if err != nil {
		t.Fatal(err)
	}
	var dev string
	racks, err := st.Racks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range state.Devices {
		if !d.IsGuest() && !slices.ContainsFunc(racks[0].Items, func(it store.RackItem) bool { return it.DeviceID == d.ID }) {
			dev = d.ID
		}
	}
	tv, err := st.AddRackItem(ctx, store.RackItem{RoomID: room, Kind: "other", Label: "Marys telly", DeviceID: dev, Spot: "Behind the cot"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []store.RackCable{{AItem: racks[0].Items[0].ID, APort: "p1", BRoom: room}, {AItem: racks[0].Items[0].ID, APort: "p2", BItem: tv, BPort: "p1"}} {
		if _, err := st.AddRackCable(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.UpdateRack(ctx, rack, "Smith basement rack", 12, 19, &room); err != nil {
		t.Fatal(err)
	}
	u := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}}).URL
	for _, path := range []string{"racks", "assets", "power", "topology", "devices", "floors", "portmap"} {
		resp, body := do(t, nil, "GET", u+"/api/showcase/data/"+path, "")
		if path == "racks" && (resp.StatusCode != 200 || !strings.Contains(body, `"rooms":[{`)) {
			t.Errorf("no rooms in the racks: %d %s", resp.StatusCode, body)
		}
		for _, word := range []string{"Mary", "nursery", "Granny", "annex", "telly", "cot"} {
			if strings.Contains(body, word) {
				t.Errorf("%s shows %q: %s", path, word, body)
			}
		}
	}
}
