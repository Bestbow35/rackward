package api

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/store"
)

// Racks over the API (decision 0019): draw one, mount a device and a patch
// panel, move, refuse overlaps, remove.
func TestRackAPI(t *testing.T) {
	st, state := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	u := srv.URL
	dev := state.Devices[0].ID

	for _, bad := range []string{`{}`, `{"name": "r", "units": 0}`, `{"name": "r", "units": 61}`, `{"name": "r", "units": 12, "x": 1}`, `{"name": "r", "units": 12, "width": 23}`} {
		if resp, body := do(t, nil, "POST", u+"/api/racks", bad); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("POST /api/racks %s: %d %s", bad, resp.StatusCode, body)
		}
	}
	resp, body := do(t, nil, "POST", u+"/api/racks", `{"name": "Main", "units": 12}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add rack: %d %s", resp.StatusCode, body)
	}
	rack := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	if resp, _ := do(t, nil, "POST", u+"/api/racks", `{"name": "Main", "units": 6}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("duplicate rack name: %d", resp.StatusCode)
	}

	resp, body = do(t, nil, "POST", u+"/api/rack-items", `{"rack_id": `+rack+`, "kind": "server", "device_id": "`+dev+`", "model": "PowerEdge R740", "preset": "dell-r740-lff", "position": 1, "height": 2}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("mount: %d %s", resp.StatusCode, body)
	}
	item := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	if resp, body := do(t, nil, "POST", u+"/api/rack-items", `{"rack_id": `+rack+`, "kind": "patch", "label": "patch", "position": 2, "height": 1}`); resp.StatusCode != http.StatusConflict || !strings.Contains(body, "U1–U2") {
		t.Errorf("overlap: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "PUT", u+"/api/rack-items/"+item, `{"rack_id": `+rack+`, "kind": "server", "device_id": "`+dev+`", "position": 11, "height": 2}`); resp.StatusCode != http.StatusOK {
		t.Errorf("move: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "PUT", u+"/api/racks/"+rack, `{"name": "Main", "units": 10}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("shrink below a mounted device: %d", resp.StatusCode)
	}

	_, body = do(t, nil, "GET", u+"/api/racks", "")
	got := decode[struct {
		Racks []store.Rack
		Kinds []string
	}](t, body)
	if len(got.Racks) != 1 || got.Racks[0].Width != 19 || len(got.Racks[0].Items) != 1 || got.Racks[0].Items[0].Position != 11 ||
		got.Racks[0].Items[0].Model != "" || len(got.Kinds) == 0 {
		t.Errorf("racks: %s", body)
	}

	if resp, body := do(t, nil, "POST", u+"/api/racks", `{"name": "Mini", "units": 8, "width": 10}`); resp.StatusCode != http.StatusCreated {
		t.Errorf("10-inch rack: %d %s", resp.StatusCode, body)
	}
	// Patch cords: patch panel port 1 to the server item's port.
	resp, body = do(t, nil, "POST", u+"/api/rack-items", `{"rack_id": `+rack+`, "kind": "patch", "panel_id": " a ", "ports": 24, "position": 1, "height": 1}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("patch panel: %d %s", resp.StatusCode, body)
	}
	patch := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	if resp, body := do(t, nil, "POST", u+"/api/rack-items", `{"rack_id": `+rack+`, "kind": "patch", "panel_id": "A", "position": 3, "height": 1}`); resp.StatusCode != http.StatusConflict || !strings.Contains(body, "panel ID A is already in use in this rack") {
		t.Errorf("duplicate panel ID: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "PUT", u+"/api/rack-items/"+patch, `{"rack_id": `+rack+`, "kind": "patch", "panel_id": "A1", "position": 1, "height": 1}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid panel ID: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, nil, "POST", u+"/api/rack-cables", `{"a_item": `+patch+`, "a_port": "1", "b_item": `+item+`, "b_port": "eth0", "color": "yellow"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add cable: %d %s", resp.StatusCode, body)
	}
	cable := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	if resp, _ := do(t, nil, "POST", u+"/api/rack-cables", `{"a_item": `+patch+`, "a_port": "1", "b_item": `+item+`, "b_port": "eth1"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("second cable on a port: %d", resp.StatusCode)
	}
	if resp, body := do(t, nil, "POST", u+"/api/rack-cables", `{"a_item": `+patch+`, "a_port": "r1", "exit": "office jack 1", "link_id": "lnk_x"}`); resp.StatusCode != http.StatusCreated {
		t.Errorf("cable leaving the rack: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "POST", u+"/api/rack-cables", `{"a_item": `+patch+`, "a_port": "2"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("leaving the rack to nowhere: %d", resp.StatusCode)
	}
	if resp, body := do(t, nil, "PUT", u+"/api/rack-cables/"+cable, `{"color": "red", "label": "uplink", "media": "copper", "speed_mbps": 1000}`); resp.StatusCode != http.StatusOK {
		t.Errorf("edit cable: %d %s", resp.StatusCode, body)
	}
	if _, body := do(t, nil, "GET", u+"/api/racks", ""); !strings.Contains(body, `"panel_id":"A"`) || !strings.Contains(body, `"color":"red"`) || !strings.Contains(body, `"colors":[`) || !strings.Contains(body, `"exit":"office jack 1"`) {
		t.Errorf("racks with cables: %s", body)
	}
	// A route is all or none; it can be removed by its link.
	if resp, body := do(t, nil, "POST", u+"/api/rack-routes", `{"cables": [{"a_item": `+patch+`, "a_port": "3", "b_item": `+item+`, "b_port": "eth3", "link_id": "lnk_r"},
		{"a_item": `+patch+`, "a_port": "r3"}]}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("route with a bad second cable: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "POST", u+"/api/rack-routes", `{"cables": [{"a_item": `+patch+`, "a_port": "3", "b_item": `+item+`, "b_port": "eth3", "link_id": "lnk_r"},
		{"a_item": `+patch+`, "a_port": "r3", "exit": "desk", "link_id": "lnk_r"}]}`); resp.StatusCode != http.StatusCreated {
		t.Errorf("route: %d %s", resp.StatusCode, body)
	}
	if _, body := do(t, nil, "DELETE", u+"/api/rack-routes/lnk_r", ""); !strings.Contains(body, `"removed":2`) {
		t.Errorf("delete route: %s", body)
	}
	if resp, body := do(t, nil, "PUT", u+"/api/rack-cables/"+cable, `{"color": "red", "b_port": "eth7"}`); resp.StatusCode != http.StatusOK {
		t.Errorf("replug: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/rack-cables/"+cable, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove cable: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/rack-items/"+item, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("unmount: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/rack-items/"+item, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unmount twice: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/racks/abc", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("bad id: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/racks/"+rack, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove rack: %d", resp.StatusCode)
	}
}

// A media box through the API (decision 0154): made, filled, refused when full, and in the export.
func TestMediaBoxAPI(t *testing.T) {
	st, state := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	u := srv.URL
	dev := state.Devices[0].ID

	for _, bad := range []string{`{"name": "b", "units": 0, "form": "box"}`, `{"name": "b", "units": 61, "form": "box"}`, `{"name": "b", "units": 52, "form": "shed"}`} {
		if resp, body := do(t, nil, "POST", u+"/api/racks", bad); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("POST /api/racks %s: %d %s", bad, resp.StatusCode, body)
		}
	}
	resp, body := do(t, nil, "POST", u+"/api/racks", `{"name": "Closet", "units": 52, "form": "box"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add box: %d %s", resp.StatusCode, body)
	}
	box := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	resp, body = do(t, nil, "POST", u+"/api/rack-items", `{"rack_id": `+box+`, "kind": "switch", "device_id": "`+dev+`", "position": 1, "height": 19, "mount": "upright", "across": "left", "edge": "right"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("mount: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "POST", u+"/api/rack-items", `{"rack_id": `+box+`, "kind": "other", "position": 19, "height": 2, "cols": 3}`); resp.StatusCode != http.StatusConflict || !strings.Contains(body, "holes 1–19, left side") {
		t.Errorf("overlap: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", u+"/api/racks", "")
	got := decode[struct{ Racks []store.Rack }](t, body)
	if len(got.Racks) != 1 || got.Racks[0].Form != "box" || len(got.Racks[0].Items) != 1 || got.Racks[0].Items[0].Mount != "upright" || got.Racks[0].Items[0].Across != "left" || got.Racks[0].Items[0].Cols != 1 || got.Racks[0].Items[0].Edge != "right" {
		t.Errorf("racks: %s", body)
	}
	// Where the device is, for people.
	if _, body = do(t, nil, "GET", u+"/api/devices.csv", ""); !strings.Contains(body, "Closet · holes 1–19, left side") {
		t.Errorf("export: %s", body)
	}
}

// DIN rails through the API (decision 0195): made with their rails, a device clipped on one, and where it is said in words.
func TestDINRailsAPI(t *testing.T) {
	st, state := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	u := srv.URL
	if resp, body := do(t, nil, "POST", u+"/api/racks", `{"name": "w", "units": 13, "form": "din"}`); resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "1 to 12 rails") {
		t.Errorf("13 rails: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "POST", u+"/api/racks", `{"name": "Plant wall", "units": 2, "form": "din"}`); resp.StatusCode != http.StatusCreated {
		t.Fatalf("add rails: %d %s", resp.StatusCode, body)
	}
	_, body := do(t, nil, "GET", u+"/api/racks", "")
	got := decode[struct{ Racks []store.Rack }](t, body).Racks
	if len(got) != 1 || got[0].Form != "din" || len(got[0].Items) != 2 {
		t.Fatalf("racks: %s", body)
	}
	rail := strconv.FormatInt(got[0].Items[1].ID, 10)
	if resp, body := do(t, nil, "POST", u+"/api/rack-items", `{"kind": "switch", "device_id": "`+state.Devices[0].ID+`", "shelf_id": `+rail+`, "height": 1}`); resp.StatusCode != http.StatusCreated {
		t.Fatalf("clip on: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "DELETE", u+"/api/rack-items/"+rail, ""); resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "how many rails") {
		t.Errorf("remove a rail: %d %s", resp.StatusCode, body)
	}
	if _, body = do(t, nil, "GET", u+"/api/devices.csv", ""); !strings.Contains(body, "Plant wall · rail 2") {
		t.Errorf("export: %s", body)
	}
}

// Management controllers over the API: an iDRAC whose server is a rack item
// (off, not on the network), an iLO whose server is a device; both shown on the
// map and the device page; a cable re-plugged from "leaves the rack" into the
// server's management port.
func TestBMCAPI(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	u := srv.URL
	_, body := do(t, nil, "GET", u+"/api/topology", "")
	nodes := decode[Topology](t, body).Nodes
	if len(nodes) < 3 {
		t.Fatalf("lab map too small: %d nodes", len(nodes))
	}
	idrac, ilo, host := nodes[0].ID, nodes[1].ID, nodes[2].ID

	_, body = do(t, nil, "POST", u+"/api/racks", `{"name": "Main", "units": 12}`)
	rack := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	_, body = do(t, nil, "POST", u+"/api/rack-items", `{"rack_id": `+rack+`, "kind": "server", "label": "r740 (off)", "preset": "dell-r740-lff", "position": 1, "height": 2}`)
	off := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	_, body = do(t, nil, "POST", u+"/api/rack-items", `{"rack_id": `+rack+`, "kind": "patch", "position": 12, "height": 1}`)
	patch := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)

	for _, bad := range []struct{ dev, body string }{{idrac, `{}`}, {idrac, `{"host_item_id": 999}`}, {"nope", `{"host_device_id": "` + host + `"}`},
		{idrac, `{"host_device_id": "` + idrac + `"}`}, {idrac, `{"host_item_id": ` + off + `, "x": 1}`}} {
		if resp, body := do(t, nil, "PUT", u+"/api/bmcs/"+bad.dev, bad.body); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("PUT bmc %s %s: %d %s", bad.dev, bad.body, resp.StatusCode, body)
		}
	}
	if resp, body := do(t, nil, "PUT", u+"/api/bmcs/"+idrac, `{"host_item_id": `+off+`}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("set idrac: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "PUT", u+"/api/bmcs/"+ilo, `{"host_device_id": "`+host+`"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("set ilo: %d %s", resp.StatusCode, body)
	}
	// Both controllers belong on their hosts, including the rack-only server.
	for _, id := range []string{idrac, ilo} {
		item := `{"rack_id": ` + rack + `, "device_id":"` + id + `","kind":"computer","position":5,"height":1}`
		if resp, body := do(t, nil, "POST", u+"/api/rack-items", item); resp.StatusCode != http.StatusConflict {
			t.Errorf("mounted a controller: %d %s", resp.StatusCode, body)
		}
	}
	_, body = do(t, nil, "GET", u+"/api/bmcs", "")
	if got := decode[struct{ BMCs []store.BMC }](t, body).BMCs; len(got) != 2 {
		t.Errorf("bmcs: %s", body)
	}
	_, body = do(t, nil, "GET", u+"/api/topology", "")
	by := map[string]Node{}
	for _, n := range decode[Topology](t, body).Nodes {
		by[n.ID] = n
	}
	if b := by[idrac].BMCOf; b == nil || b.Name != "r740 (off)" || b.ItemPreset != "dell-r740-lff" || b.DeviceID != "" {
		t.Errorf("idrac on the map: %+v", by[idrac].BMCOf)
	}
	if b := by[ilo].BMCOf; b == nil || b.DeviceID != host {
		t.Errorf("ilo on the map: %+v", by[ilo].BMCOf)
	}
	if b := by[host].BMC; b == nil || b.DeviceID != ilo || b.Status == "" {
		t.Errorf("host on the map: %+v", by[host].BMC)
	}
	_, body = do(t, nil, "GET", u+"/api/devices/"+host, "")
	if d := decode[DeviceDetail](t, body); d.BMC == nil || d.BMC.DeviceID != ilo {
		t.Errorf("host device page: %+v", d.BMC)
	}

	// A cable that "left the rack" to the iDRAC, plugged into the server's management port.
	_, body = do(t, nil, "POST", u+"/api/rack-cables", `{"a_item": `+patch+`, "a_port": "r2", "exit": "the idrac", "color": "blue"}`)
	cable := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	if resp, body := do(t, nil, "PUT", u+"/api/rack-cables/"+cable, `{"color": "blue", "b_item": `+off+`, "b_port": "bmc"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("replug: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", u+"/api/racks", "")
	cs := decode[struct{ Cables []store.RackCable }](t, body).Cables
	if len(cs) != 1 || strconv.FormatInt(cs[0].BItem, 10) != off || cs[0].BPort != "bmc" || cs[0].Exit != "" {
		t.Errorf("after replug: %s", body)
	}

	if resp, _ := do(t, nil, "DELETE", u+"/api/bmcs/"+idrac, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/bmcs/"+idrac, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("delete twice: %d", resp.StatusCode)
	}
}

func TestRackShelfOrientationAPI(t *testing.T) {
	st, _ := labStore(t)
	r, err := st.AddRack(t.Context(), "Mini", 8, 10)
	if err != nil {
		t.Fatal(err)
	}
	shelf, err := st.AddRackItem(t.Context(), store.RackItem{Kind: "shelf", RackID: r, Position: 3, Height: 2})
	if err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	base := srv.URL + "/api/rack-items"
	item := `{"shelf_id":` + strconv.FormatInt(shelf, 10) + `,"kind":"router"`
	resp, body := do(t, nil, "POST", base, item+`,"orientation":"vertical"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add: %d %s", resp.StatusCode, body)
	}
	url := base + "/" + strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	check := func(want string) {
		t.Helper()
		_, body := do(t, nil, "GET", srv.URL+"/api/racks", "")
		got := decode[struct{ Racks []store.Rack }](t, body).Racks
		if len(got) != 1 || len(got[0].Items) != 2 || got[0].Items[1].Orientation != want || (want == "" && strings.Contains(body, `"orientation"`)) {
			t.Fatalf("want %q: %s", want, body)
		}
	}
	check("vertical")
	if resp, body := do(t, nil, "PUT", url, item+`,"orientation":"upright"}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("media box mount as orientation: %d %s", resp.StatusCode, body)
	}
	check("vertical")
	if resp, body := do(t, nil, "PUT", url, item+`,"orientation":"horizontal"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("rotate: %d %s", resp.StatusCode, body)
	}
	check("horizontal")
	if resp, body := do(t, nil, "PUT", url, item+`}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("restore default: %d %s", resp.StatusCode, body)
	}
	check("")
}
