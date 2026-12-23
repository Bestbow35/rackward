package api

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	gearfiles "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/gear"
)

// The gear library over the API (decision 0119): the list and its ETag, a
// NetBox type, the user's own, and a device's model with its parts.
func TestGearAPI(t *testing.T) {
	st, state := labStore(t)
	lib, err := gear.Load(gearfiles.FS)
	if err != nil {
		t.Fatal(err)
	}
	fp, err := faceplate.New(faceplate.Options{Overrides: st, Gear: lib, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	u := apiServer(t, Deps{Data: st, Faceplates: fp, Gear: lib, Auth: AuthConfig{Mode: AuthNone}}).URL
	type list struct {
		Gear []struct {
			ID    string     `json:"id"`
			Own   bool       `json:"own"`
			Rank  int        `json:"rank"`
			Faces gear.Faces `json:"faces"`
		} `json:"gear"`
		Parts []struct {
			ID    string      `json:"id"`
			Block *gear.Block `json:"block"`
		} `json:"parts"`
	}
	resp, body := do(t, nil, "GET", u+"/api/gear", "")
	l := decode[list](t, body)
	if resp.StatusCode != http.StatusOK || len(l.Gear) != len(lib.Gear) || len(l.Parts) != len(lib.Parts) || l.Gear[0].Rank != 1 || l.Gear[0].Faces.Front == nil {
		t.Fatalf("GET /api/gear: %d, %d models, first %+v", resp.StatusCode, len(l.Gear), l.Gear[0])
	}
	req, _ := http.NewRequest("GET", u+"/api/gear", nil)
	req.Header.Set("If-None-Match", resp.Header.Get("ETag"))
	if r, err := http.DefaultClient.Do(req); err != nil || r.StatusCode != http.StatusNotModified {
		t.Errorf("with its ETag: %v %v", r, err)
	}
	if resp, body := do(t, nil, "GET", u+"/api/gear/nb/netgear-gs308e", ""); resp.StatusCode != http.StatusOK || !strings.Contains(body, `"p8"`) || strings.Contains(body, `"checked":true`) {
		t.Errorf("a NetBox type: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "GET", u+"/api/gear/nb/nothing", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("no such type: %d", resp.StatusCode)
	}

	if resp, body := do(t, nil, "GET", u+"/api/gear/copy?id=mikrotik-crs326-24g-2s-rm", ""); resp.StatusCode != http.StatusOK || !strings.Contains(body, `"groups"`) || !strings.Contains(body, `"own":true`) {
		t.Errorf("copy: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "GET", u+"/api/gear/copy?id=no-such-model", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("copy of an unknown model: %d", resp.StatusCode)
	}

	box := `{"brand": "Me", "model": "Box", "category": "network", "kind": "switch", "u": 1, "mount": "rack19", "front": {"checked": false, "groups": [{"type": "rj45", "count": 5}]}}`
	if resp, body := do(t, nil, "POST", u+"/api/gear/preview", box); resp.StatusCode != http.StatusOK || !strings.Contains(body, `"p5"`) {
		t.Errorf("preview: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "POST", u+"/api/gear/preview", strings.Replace(box, "rj45", "rj11", 1)); resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, "rj11") {
		t.Errorf("preview of a wrong socket: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "POST", u+"/api/gear/preview", strings.Replace(box, `"count": 5`, `"count": 4, "rows": 2, "order": "descending"`, 1)); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("preview of two descending rows: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "PUT", u+"/api/gear/my/box", box); resp.StatusCode != http.StatusOK {
		t.Fatalf("save: %d %s", resp.StatusCode, body)
	}

	dev := u + "/api/devices/" + state.Devices[0].ID
	for _, c := range []struct {
		model, parts string
		want         int
	}{
		{"my/box", `{}`, http.StatusOK},
		{"dell-r730", `{"pcie1": "intel-x520-da2", "bays": "sff16"}`, http.StatusOK},
		{"dell-r730", `{"pcie1": "psu-c14"}`, http.StatusBadRequest},
		{"dell-r730", `{"pcie9": "intel-x520-da2"}`, http.StatusBadRequest},
		{"nb/netgear-gs308e", `{}`, http.StatusOK},
		{"no-such-model", `{}`, http.StatusBadRequest},
	} {
		if resp, body := do(t, nil, "PUT", dev, `{"faceplate": {"model": "`+c.model+`", "parts": `+c.parts+`}}`); resp.StatusCode != c.want {
			t.Errorf("%s %s: %d %s", c.model, c.parts, resp.StatusCode, body)
		}
	}
	if resp, _ := do(t, nil, "PUT", dev, `{"faceplate": {"model": "my/box"}}`); resp.StatusCode != http.StatusOK {
		t.Fatal(resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/gear/my/box", ""); resp.StatusCode != http.StatusConflict {
		t.Errorf("removed a model in use: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "PUT", dev, `{"faceplate": null}`); resp.StatusCode != http.StatusOK {
		t.Fatal(resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/gear/my/box", ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove: %d", resp.StatusCode)
	}
}

// A device added by hand with a model gets that model's ports, each of its own
// kind and in its place; a "nb/" type gets the number of ports it has.
func TestAddDeviceWithGear(t *testing.T) {
	st, _ := labStore(t)
	lib, err := gear.Load(gearfiles.FS)
	if err != nil {
		t.Fatal(err)
	}
	fp, err := faceplate.New(faceplate.Options{Overrides: st, Gear: lib, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	lib.NetBox = func(slug string) *gear.Gear {
		g, _ := gear.FromCatalog(fp.Catalog.BySlug(slug))
		return g
	}
	u := apiServer(t, Deps{Data: st, Faceplates: fp, Gear: lib, Auth: AuthConfig{Mode: AuthNone}}).URL
	resp, body := do(t, nil, "POST", u+"/api/devices", `{"name": "sw-attic-01", "kind": "unmanaged", "ports": 3, "gear": "mikrotik-crs326-24g-2s-rm"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add: %d %s", resp.StatusCode, body)
	}
	id := decode[map[string]string](t, body)["id"]
	type ports struct {
		Ports []struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"ports"`
		Faceplate struct {
			Gear   string            `json:"gear"`
			Extra  []string          `json:"extra"`
			Groups []faceplate.Block `json:"groups"`
		} `json:"faceplate"`
	}
	_, body = do(t, nil, "GET", u+"/api/devices/"+id+"/ports", "")
	p := decode[ports](t, body)
	if len(p.Ports) != 26 || p.Faceplate.Gear != "mikrotik-crs326-24g-2s-rm" || len(p.Faceplate.Extra) != 0 {
		t.Fatalf("%d ports, model %q, extra %v", len(p.Ports), p.Faceplate.Gear, p.Faceplate.Extra)
	}
	for _, x := range p.Ports {
		if want := map[bool]string{true: "sfp+", false: "rj45"}[x.Name == "Port25" || x.Name == "Port26"]; x.Kind != want {
			t.Errorf("%s is %s", x.Name, x.Kind)
		}
	}
	for _, b := range p.Faceplate.Groups {
		for _, s := range b.Ports {
			if b.Type != faceplate.Console && s.Interface == "" {
				t.Errorf("socket %s is empty", s.Socket)
			}
		}
	}
	// Its name changes, its model stays; an unknown model is refused.
	if resp, body := do(t, nil, "PUT", u+"/api/devices/"+id, `{"manual": {"name": "sw-attic-02", "kind": "unmanaged", "ports": 26}}`); resp.StatusCode != http.StatusOK {
		t.Errorf("rename: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", u+"/api/devices/"+id+"/ports", "")
	if p := decode[ports](t, body); p.Faceplate.Gear != "mikrotik-crs326-24g-2s-rm" {
		t.Errorf("after a new name: %q", p.Faceplate.Gear)
	}
	resp, body = do(t, nil, "POST", u+"/api/devices", `{"name": "sw-attic-03", "kind": "unmanaged", "ports": 0, "gear": "nb/netgear-gs308t"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add a NetBox type: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", u+"/api/devices/"+decode[map[string]string](t, body)["id"]+"/ports", "")
	if p := decode[ports](t, body); len(p.Ports) != 8 || len(p.Faceplate.Groups) == 0 || len(p.Faceplate.Extra) != 0 {
		t.Errorf("a NetBox type: %d ports, %+v", len(p.Ports), p.Faceplate)
	}
	if resp, _ := do(t, nil, "POST", u+"/api/devices", `{"name": "x", "kind": "switch", "ports": 0, "gear": "no-such"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("an unknown model: %d", resp.StatusCode)
	}
}
