package api

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
)

func fpServer(t *testing.T) (string, map[string]string) {
	t.Helper()
	st, state := labStore(t)
	fp, err := faceplate.New(faceplate.Options{Overrides: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Faceplates: fp})
	ids := map[string]string{} // model code / model → device id
	for _, d := range state.Devices {
		if d.ModelCode != "" {
			ids[d.ModelCode] = d.ID
		}
		if d.Model != "" {
			ids[d.Model] = d.ID
		}
		if d.Kind == model.KindServer {
			ids["server"] = d.ID
		}
	}
	return srv.URL, ids
}

func TestPortsEndpoint(t *testing.T) {
	base, ids := fpServer(t)
	resp, body := do(t, nil, "GET", base+"/api/devices/"+ids["USPM24P"]+"/ports", "")
	if resp.StatusCode != 200 {
		t.Fatalf("ports: %d %s", resp.StatusCode, body)
	}
	p := decode[PortsDTO](t, body)
	if p.Faceplate == nil || p.Faceplate.Source != faceplate.SourceHint || p.Faceplate.Match.PartNumber != "USW-Pro-Max-24-PoE" {
		t.Fatalf("faceplate: %+v", p.Faceplate)
	}
	withLinks := 0
	for _, x := range p.Ports {
		if x.Physical && x.Slot == 0 {
			t.Errorf("%s has no slot", x.Name)
		}
		if len(x.Links) > 0 {
			withLinks++
			if x.Links[0].Local.Interface != x.Name || x.Links[0].RemoteName == "" {
				t.Errorf("%s link seen from the wrong end: %+v", x.Name, x.Links[0])
			}
		}
	}
	if withLinks < 5 {
		t.Errorf("only %d ports show a connected device", withLinks)
	}
	// Bond members show their bond's links (the far end of an LACP bond).
	_, body = do(t, nil, "GET", base+"/api/devices/"+ids["server"]+"/ports", "")
	p = decode[PortsDTO](t, body)
	members := 0
	for _, x := range p.Ports {
		if x.BondParent != "" && len(x.Links) > 0 && x.Links[0].Local.Interface == x.BondParent {
			members++
		}
	}
	if members < 2 {
		t.Errorf("bond members with the bond's links: %d", members)
	}
	if resp, _ := do(t, nil, "GET", base+"/api/devices/nope/ports", ""); resp.StatusCode != 404 {
		t.Errorf("unknown device: %d", resp.StatusCode)
	}
	// Map nodes and device details carry the resolved product name.
	_, body = do(t, nil, "GET", base+"/api/devices/"+ids["USPM24P"], "")
	if d := decode[DeviceDetail](t, body); d.ModelName != "Switch Pro Max 24 PoE" {
		t.Errorf("model_name %q", d.ModelName)
	}
}

func TestFaceplateOverride(t *testing.T) {
	base, ids := fpServer(t)
	id := ids["USMINI"]
	put := func(body string) (*http.Response, string) {
		return do(t, nil, "PUT", base+"/api/devices/"+id, body)
	}
	for _, bad := range []string{
		`{"vendor":"x"}`,
		`{"name":"x","faceplate":null}`,
		`{}`,
		`{"faceplate":{"model":"no-such-slug"}}`,
		`{"faceplate":{"layout":{"model":"x","groups":[{"type":"usb","count":2}]}}}`,
		`{"faceplate":{"layout":{"model":"x","groups":[]}}}`,
		`{"faceplate":{"color":"red"}}`,
		`not json`,
	} {
		if resp, body := put(bad); resp.StatusCode != 400 {
			t.Errorf("%s: %d %s", bad, resp.StatusCode, body)
		}
	}
	resp, body := put(`{"faceplate":{"layout":{"groups":[{"type":"rj45","count":5,"rows":1}]}}}`)
	if resp.StatusCode != 200 {
		t.Fatalf("save layout: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", base+"/api/devices/"+id+"/ports", "")
	p := decode[PortsDTO](t, body)
	if p.Faceplate.Source != faceplate.SourceOverride || p.Faceplate.Override == nil || p.Faceplate.Layout.Model == "" {
		t.Fatalf("override not used: %+v", p.Faceplate)
	}
	// Export gives a hint file that parses back to the same layout.
	resp, body = do(t, nil, "GET", base+"/api/devices/"+id+"/faceplate.yaml", "")
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("export: %d %v", resp.StatusCode, resp.Header)
	}
	l, err := faceplate.ParseLayout([]byte(body))
	if err != nil || l.PortCount() != 5 {
		t.Fatalf("export doesn't parse: %v\n%s", err, body)
	}
	// Choose a model, then remove the override.
	if resp, body := put(`{"faceplate":{"model":"ubiquiti-unifi-switch-flex-mini"}}`); resp.StatusCode != 200 {
		t.Fatalf("choose model: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", base+"/api/devices/"+id+"/ports", "")
	if p := decode[PortsDTO](t, body); p.Faceplate.Match.By != "override" || p.Faceplate.Source != faceplate.SourceHint {
		t.Errorf("chosen model: %+v", p.Faceplate.Match)
	}
	if resp, _ := put(`{"faceplate":null}`); resp.StatusCode != 200 {
		t.Fatalf("reset: %d", resp.StatusCode)
	}
	_, body = do(t, nil, "GET", base+"/api/devices/"+id+"/ports", "")
	if p := decode[PortsDTO](t, body); p.Faceplate.Override != nil || p.Faceplate.Match.By != "unifi-catalog" {
		t.Errorf("after reset: %+v", p.Faceplate)
	}
	if resp, _ := do(t, nil, "PUT", base+"/api/devices/nope", `{"faceplate":null}`); resp.StatusCode != 404 {
		t.Errorf("unknown device: %d", resp.StatusCode)
	}
	// Cross-origin writes are refused like every other write.
	if resp, _ := do(t, nil, "PUT", base+"/api/devices/"+id, `{"faceplate":null}`, "Origin", "https://evil.example",
		"Sec-Fetch-Site", "cross-site"); resp.StatusCode != 403 {
		t.Errorf("cross-origin PUT: %d", resp.StatusCode)
	}
}

func TestFaceplateListAndSearch(t *testing.T) {
	base, _ := fpServer(t)
	_, body := do(t, nil, "GET", base+"/api/faceplates", "")
	list := decode[struct {
		Devices []FaceplateRow `json:"devices"`
	}](t, body)
	hints := 0
	for _, r := range list.Devices {
		if r.Kind == model.KindClient {
			t.Errorf("client %s listed", r.Name)
		}
		if r.Source == faceplate.SourceHint {
			hints++
			if r.Placed != r.Ports || r.Extra != 0 {
				t.Errorf("%s: placed %d of %d, extra %d", r.Name, r.Placed, r.Ports, r.Extra)
			}
		}
	}
	if hints != 5 {
		t.Errorf("devices drawn from hint files: %d, want 5", hints)
	}
	_, body = do(t, nil, "GET", base+"/api/catalog/search?q=crs317&vendor=MikroTik", "")
	res := decode[struct {
		Types []CatalogEntry `json:"types"`
	}](t, body)
	if len(res.Types) == 0 || res.Types[0].Slug != "mikrotik-crs317-1g-16s-plus-rm" || res.Types[0].Ports != 17 {
		t.Errorf("search: %+v", res.Types)
	}
	if resp, _ := do(t, nil, "GET", base+"/api/catalog/search?q=x", ""); resp.StatusCode != 400 {
		t.Errorf("1-letter search: %d", resp.StatusCode)
	}
}

func TestFaceplatesUnavailable(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/faceplates", ""); resp.StatusCode != 503 {
		t.Errorf("no resolver: %d", resp.StatusCode)
	}
}
