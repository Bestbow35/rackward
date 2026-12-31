package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestMapZonesAPI(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	save := func(body string, want int) {
		t.Helper()
		if resp, out := do(t, nil, "PUT", srv.URL+"/api/layout", body); resp.StatusCode != want {
			t.Fatalf("save: %d %s, want %d", resp.StatusCode, out, want)
		}
	}
	read := func() Topology {
		t.Helper()
		resp, body := do(t, nil, "GET", srv.URL+"/api/topology", "")
		if resp.StatusCode != 200 {
			t.Fatalf("topology: %d %s", resp.StatusCode, body)
		}
		return decode[Topology](t, body)
	}
	first := read()
	if len(first.Zones) != 0 || first.ZonePositions != nil {
		t.Fatal("zones before any were added")
	}
	id := first.Nodes[0].ID
	// A client with no cable isn't drawn. Saving while it's hidden must
	// keep its membership so the next connection can put it back.
	hidden, err := st.AddManualDevice(t.Context(), store.ManualDevice{Name: "handset", Kind: model.KindClient})
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.AddManualDevice(t.Context(), store.ManualDevice{Name: "tablet", Kind: model.KindClient})
	if err != nil {
		t.Fatal(err)
	}
	save(`{"positions":[{"device_id":"`+id+`","x":100,"y":70}],"zones":[
		{"id":"room","name":"Server room","color":"rose","x":-10,"w":720,"h":400,"members":[]},
		{"id":"rack","name":"Rack 01","parent":"room","color":"blue","w":360,"h":230,"locked":true,"members":["`+hidden+`","`+id+`"]}]}`, 200)
	if read().ZonePositions != nil {
		t.Error("invented a position for an unpinned member")
	}
	// Older clients omit zones. Only the hidden member needs a separate position.
	save(`{"positions":[{"device_id":"`+id+`","x":110,"y":75},{"device_id":"`+hidden+`","x":50.5,"y":90},
		{"device_id":"`+other+`","x":20,"y":10}]}`, 200)
	save(`{"zones":null}`, 200)
	save(`{"zones":[{"id":"bad","name":"bad","color":"blue","w":201.5,"h":120}]}`, 400)
	save(`{"zones":[{"id":"bad","name":"bad","color":"blue","w":201,"h":120,"parent":"bad"}]}`, 400)
	got := read()
	if len(got.Zones) != 2 || got.Zones[0].Members == nil || !got.Zones[1].Locked ||
		got.Zones[1].Parent != "room" || len(got.Zones[1].Members) != 2 || !slices.Contains(got.Zones[1].Members, hidden) {
		t.Fatalf("saved zones: %+v", got.Zones)
	}
	if len(got.Nodes) != len(first.Nodes) || len(got.Links) != len(first.Links) {
		t.Error("zones changed which devices or links were served")
	}
	if len(got.ZonePositions) != 1 || got.ZonePositions[hidden] != (ZonePosition{Point: Point{X: 50.5, Y: 90}}) {
		t.Errorf("hidden positions: %+v", got.ZonePositions)
	}
	if code, data := showGet(t, srv.URL, "topology", ""); code != 200 ||
		strings.Contains(data, `"zones"`) || strings.Contains(data, `"zone_positions"`) || strings.Contains(data, hidden) {
		t.Errorf("the showcase should leave out zones: %d %.150s", code, data)
	}
	save(`{"zones":[]}`, 200)
	if after := read(); len(after.Zones) != 0 || after.ZonePositions != nil || after.Nodes[0].Position == nil || after.Nodes[0].Position.X != 110 {
		t.Error("clearing zones should leave device positions alone")
	}
	save(`{"clear":["`+id+`"],"zones":[{"id":"room","name":"Server room","color":"rose","w":720,"h":400}]}`, 200)
	if after := read(); len(after.Zones) != 1 || after.Nodes[0].Position != nil {
		t.Error("undo should clear the pin and restore the zone together")
	}
}

// A former wired member now pinned to its AP must not also move with its old
// zone when Wi-Fi is hidden. A member that is genuinely absent still moves.
func TestMapZonePositionsExcludeWiFiOnlyClients(t *testing.T) {
	data := wifiData{
		st: &diff.State{
			Devices: []diff.Device{
				{Device: model.Device{ID: "ap", Kind: model.KindAP}, Present: true},
				{Device: model.Device{ID: "phone", Kind: model.KindClient}, Present: true},
				{Device: model.Device{ID: "away", Kind: model.KindServer}},
			},
			WiFi: []diff.WiFiState{{WiFiAP: model.WiFiAP{DeviceID: "ap", Source: "unifi",
				Clients: []model.WiFiClient{{DeviceID: "phone"}}}}},
		},
		layout: map[string]store.Position{
			"phone": {X: 40, Y: 80, Anchor: "ap"},
			"away":  {X: 20, Y: 50},
		},
		zones: []store.MapZone{{ID: "room", Members: []string{"phone", "away"}}},
	}
	srv := apiServer(t, Deps{Data: data, Auth: AuthConfig{Mode: AuthNone}})
	for _, query := range []string{"", "?wifi=1"} {
		_, body := do(t, nil, "GET", srv.URL+"/api/topology"+query, "")
		top := decode[Topology](t, body)
		if top.WiFiMore != 1 || len(top.Zones) != 1 || !slices.Contains(top.Zones[0].Members, "phone") {
			t.Fatalf("Wi-Fi membership %q: %+v", query, top)
		}
		if len(top.ZonePositions) != 1 || top.ZonePositions["away"] != (ZonePosition{Point: Point{X: 20, Y: 50}}) {
			t.Errorf("zone positions %q: %+v", query, top.ZonePositions)
		}
		pinned := slices.ContainsFunc(top.Nodes, func(n Node) bool {
			return n.ID == "phone" && n.WiFiOnly && n.Anchor == "ap" && n.Position != nil && n.Position.X == 40
		})
		if pinned != (query != "") {
			t.Errorf("phone pin %q: %+v", query, top.Nodes)
		}
	}
}

// A zone can take in the clients of its switches (decision 0205). "No zone" by
// hand is kept beside the tree, and an absent client moves with its zone.
func TestMapZonesFollowSwitchAPI(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	var ids []string
	for _, name := range []string{"printer", "camera"} {
		id, err := st.AddManualDevice(t.Context(), store.ManualDevice{Name: name, Kind: model.KindClient})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	save := func(body string) {
		t.Helper()
		if resp, out := do(t, nil, "PUT", srv.URL+"/api/layout", body); resp.StatusCode != 200 {
			t.Fatalf("save: %d %s", resp.StatusCode, out)
		}
	}
	read := func() Topology {
		t.Helper()
		_, body := do(t, nil, "GET", srv.URL+"/api/topology", "")
		return decode[Topology](t, body)
	}
	zone := func(follow string) string {
		return `{"positions":[{"device_id":"` + ids[0] + `","x":40,"y":90,"anchor":"rack"}],"no_zone":["` + ids[1] + `","dev_gone"],
			"zones":[{"id":"rack","name":"Rack 01","color":"blue","w":360,"h":230` + follow + `}]}`
	}
	save(zone(`,"follow":true`))
	got := read()
	if len(got.Zones) != 1 || !got.Zones[0].Follow || !slices.Equal(got.NoZone, ids[1:]) {
		t.Fatalf("saved: %+v, no zone %v", got.Zones, got.NoZone)
	}
	if len(got.ZonePositions) != 1 || got.ZonePositions[ids[0]] != (ZonePosition{Point: Point{X: 40, Y: 90}, Anchor: "rack"}) {
		t.Errorf("place of the absent client: %+v", got.ZonePositions)
	}
	if _, data := showGet(t, srv.URL, "topology", ""); strings.Contains(data, `"no_zone"`) || strings.Contains(data, ids[1]) {
		t.Error("the showcase should leave out who is in no zone")
	}
	save(`{"positions":[]}`) // an older page
	if got := read(); !slices.Equal(got.NoZone, ids[1:]) {
		t.Errorf("no zone after another edit: %v", got.NoZone)
	}
	save(zone("")) // turned off
	if got := read(); got.Zones[0].Follow || got.ZonePositions != nil {
		t.Errorf("turned off: %+v, %+v", got.Zones, got.ZonePositions)
	}
	save(`{"no_zone":[]}`)
	if got := read(); got.NoZone != nil || len(got.Zones) != 1 {
		t.Errorf("cleared: %v, %+v", got.NoZone, got.Zones)
	}
}

func TestViewerCanSeeButNotChangeMapZones(t *testing.T) {
	l, viewer, _ := newViewerLab(t, nil)
	if code := l.code(t, l.c, "PUT", "/api/layout", `{"zones":[{"id":"lab","name":"Lab","color":"blue","w":500,"h":200}]}`); code != 200 {
		t.Fatalf("admin save: %d", code)
	}
	if code := l.code(t, viewer, "PUT", "/api/layout", `{"zones":[]}`); code != 403 {
		t.Errorf("viewer save: %d", code)
	}
	resp, body := do(t, viewer, "GET", l.url+"/api/topology", "")
	if resp.StatusCode != 200 || len(decode[Topology](t, body).Zones) != 1 {
		t.Errorf("zone not visible to viewer: %d", resp.StatusCode)
	}
}
