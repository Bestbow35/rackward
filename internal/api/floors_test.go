package api

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/floorplan"
	"github.com/Bestbow35/rackward/internal/store"
)

// Floor plans over the API (M23): draw one, place a jack, wire it through a
// patch panel to a switch port, and read the trace back, on the floor and on
// the switch port's page. Images are raster only and served sandboxed.
func TestFloorAPI(t *testing.T) {
	st, state := labStore(t)
	fp, err := faceplate.New(faceplate.Options{Overrides: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Faceplates: fp})
	u := srv.URL
	var sw, port string
	for _, x := range state.Interfaces {
		for _, d := range state.Devices {
			if d.ID == x.DeviceID && d.Kind == "switch" && x.Name != "" && x.PortIndex > 0 && sw == "" {
				sw, port = d.ID, x.Name
			}
		}
	}
	if sw == "" {
		t.Fatal("no switch port in the lab")
	}

	for _, bad := range []string{`{}`, `{"name": "f", "width_m": 0, "height_m": 5}`, `{"name": "f", "width_m": 10, "height_m": 5, "x": 1}`} {
		if resp, body := do(t, nil, "POST", u+"/api/floors", bad); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("POST /api/floors %s: %d %s", bad, resp.StatusCode, body)
		}
	}
	resp, body := do(t, nil, "POST", u+"/api/floors", `{"name": "Ground", "width_m": 12, "height_m": 8}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add floor: %d %s", resp.StatusCode, body)
	}
	floor := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	// A big drawing fits (more than the usual 64 KB body).
	var walls []string
	for i := range 1500 {
		y := strconv.FormatFloat(float64(i)*0.005, 'f', 3, 64)
		walls = append(walls, `{"x1": 0, "y1": `+y+`, "x2": 12, "y2": `+y+`, "material": "drywall"}`)
	}
	big := `{"name": "Ground", "width_m": 12, "height_m": 8, "drawing": {"walls": [` + strings.Join(walls, ",") + `], "rooms": []}}`
	if len(big) < 64<<10 {
		t.Fatalf("drawing only %d bytes", len(big))
	}
	if resp, body := do(t, nil, "PUT", u+"/api/floors/"+floor, big); resp.StatusCode != http.StatusNoContent {
		t.Errorf("big drawing: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "PUT", u+"/api/floors/"+floor, `{"name": "Ground", "width_m": 12, "height_m": 8, "drawing": {"walls": [{"x1": 0, "y1": 4, "x2": 12, "y2": 4, "material": "brick"}], "rooms": []}}`); resp.StatusCode != http.StatusNoContent {
		t.Errorf("drawing: %d %s", resp.StatusCode, body)
	}

	// Image: an SVG is refused; a PNG is served with its type, sandboxed, with an ETag.
	if resp, body := do(t, nil, "PUT", u+"/api/floors/"+floor+"/image", `<svg xmlns="http://www.w3.org/2000/svg"/>`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("SVG upload: %d %s", resp.StatusCode, body)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 6))); err != nil {
		t.Fatal(err)
	}
	if resp, body := do(t, nil, "PUT", u+"/api/floors/"+floor+"/image", buf.String()); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("PNG upload: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, nil, "GET", u+"/api/floors/"+floor+"/image", "")
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" || body != buf.String() ||
		!strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") || resp.Header.Get("ETag") == "" {
		t.Errorf("image: %d %v", resp.StatusCode, resp.Header)
	}
	if resp, _ := do(t, nil, "GET", u+"/api/floors/"+floor+"/image", "", "If-None-Match", resp.Header.Get("ETag")); resp.StatusCode != http.StatusNotModified {
		t.Errorf("image again: %d", resp.StatusCode)
	}

	// A patch panel cabled to the switch, and a jack wired to the panel's back.
	_, body = do(t, nil, "POST", u+"/api/racks", `{"name": "R", "units": 6}`)
	rack := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	_, body = do(t, nil, "POST", u+"/api/rack-items", `{"rack_id": `+rack+`, "kind": "patch", "ports": 24, "position": 2, "height": 1}`)
	panel := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	_, body = do(t, nil, "POST", u+"/api/rack-items", `{"rack_id": `+rack+`, "kind": "switch", "device_id": "`+sw+`", "position": 1, "height": 1}`)
	swItem := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	if resp, body := do(t, nil, "POST", u+"/api/rack-cables", `{"a_item": `+panel+`, "a_port": "4", "b_item": `+swItem+`, "b_port": "`+port+`"}`); resp.StatusCode != http.StatusCreated {
		t.Fatalf("patch cord: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, nil, "POST", u+"/api/floor-items", `{"floor_id": `+floor+`, "kind": "jack", "label": "desk", "ports": 2, "x": 1, "y": 7}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("jack: %d %s", resp.StatusCode, body)
	}
	jack := strconv.FormatInt(decode[struct{ ID int64 }](t, body).ID, 10)
	if resp, body := do(t, nil, "POST", u+"/api/floor-items", `{"floor_id": `+floor+`, "kind": "device", "device_id": "`+sw+`", "x": 20, "y": 1}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("outside the floor: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, nil, "PUT", u+"/api/floor-items/"+jack+"/ports/1", `{"label": "data", "rack_item": `+panel+`, "rack_port": "r4"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("wire: %d %s", resp.StatusCode, body)
	}
	tr := decode[floorplan.Trace](t, body)
	if tr.End == nil || tr.End.DeviceID != sw || tr.End.Iface != port || tr.Problem != "" {
		t.Errorf("trace: %s", body)
	}
	if resp, body := do(t, nil, "PUT", u+"/api/floor-items/"+jack+"/ports/3", `{}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("no port 3: %d %s", resp.StatusCode, body)
	}

	_, body = do(t, nil, "GET", u+"/api/floors", "")
	got := decode[struct {
		Floors    []store.Floor
		Traces    []floorplan.Trace
		Coverage  []floorplan.Coverage
		Materials []string
	}](t, body)
	if len(got.Floors) != 1 || got.Floors[0].ImageSHA == "" || len(got.Floors[0].Drawing.Walls) != 1 || len(got.Traces) != 2 ||
		len(got.Coverage) != 1 || len(got.Materials) == 0 {
		t.Errorf("floors: %s", body)
	}
	_, body = do(t, nil, "GET", u+"/api/devices/"+sw+"/ports", "")
	ports := decode[PortsDTO](t, body)
	found := false
	for _, p := range ports.Ports {
		if p.Name == port && len(p.Jacks) == 1 && p.Jacks[0].Jack == "desk / 1" {
			found = true
		}
	}
	if !found {
		t.Errorf("switch port %s doesn't name the jack: %s", port, body)
	}
	_, body = do(t, nil, "GET", u+"/api/racks", "")
	if !strings.Contains(body, `"exit":"Ground · desk / 1"`) {
		t.Errorf("rack doesn't say where the run goes: %s", body)
	}

	// Scale, remove the image, delete.
	if resp, body := do(t, nil, "POST", u+"/api/floors/"+floor+"/scale", `{"factor": 0.5}`); resp.StatusCode != http.StatusNoContent {
		t.Errorf("scale: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/floors/"+floor+"/image", ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove image: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", u+"/api/floors/"+floor+"/image", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("removed image: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/floor-items/"+jack, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove jack: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/floors/"+floor, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("delete floor: %d", resp.StatusCode)
	}
}
