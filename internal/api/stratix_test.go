package api

import (
	"fmt"
	"net/http"
	"testing"

	gearfiles "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/gear"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestManualDINModule(t *testing.T) {
	st, state := labStore(t)
	lib, err := gear.Load(gearfiles.FS)
	if err != nil {
		t.Fatal(err)
	}
	fp, err := faceplate.New(faceplate.Options{Overrides: st, Gear: lib})
	if err != nil {
		t.Fatal(err)
	}
	u := apiServer(t, Deps{Data: st, Faceplates: fp, Gear: lib, Auth: AuthConfig{Mode: AuthNone}}).URL
	send := func(method, path, data string, want int) string {
		t.Helper()
		r, b := do(t, nil, method, u+"/api/"+path, data)
		if r.StatusCode != want {
			t.Fatalf("%s %s: %d %s", method, path, r.StatusCode, b)
		}
		return b
	}
	const gearID = "rockwell-automation-1783-mms10"
	add := func(name string) string {
		body := send("POST", "devices", `{"name":"`+name+`","kind":"switch","gear":"`+gearID+`"}`, http.StatusCreated)
		return decode[map[string]string](t, body)["id"]
	}
	id, peer := add("DIN"), add("PLC")
	link := func(port, remote string) string {
		body := send("POST", "links", fmt.Sprintf(`{"a":{"device_id":%q,"interface":%q},"b":{"device_id":%q,"interface":%q}}`, id, port, peer, remote), http.StatusCreated)
		return decode[map[string]string](t, body)["id"]
	}
	get := func(dev string) PortsDTO {
		return decode[PortsDTO](t, send("GET", "devices/"+dev+"/ports", "", http.StatusOK))
	}
	module := func(dev, part string, want int) string {
		parts := `{}`
		if part != "" {
			parts = `{"exp":"rockwell-1783-` + part + `"}`
		}
		return send("PUT", "devices/"+dev, `{"faceplate":{"model":"`+gearID+`","parts":`+parts+`}}`, want)
	}
	check := func(f *faceplate.Faceplate, n int) {
		t.Helper()
		bound := map[string]string{}
		for _, b := range f.Groups {
			for _, slot := range b.Ports {
				if slot.Interface != "" {
					bound[slot.Socket] = slot.Interface
				}
			}
		}
		if len(bound) != n || bound["p1"] != "Port3" || bound["s1"] != "Port1" || (n == 18 && bound["exp.s8"] != "Port18") {
			t.Fatalf("expected %d interfaces and stable sockets, got %v", n, bound)
		}
	}
	link("Port3", "Port3")
	for _, part := range []string{"mmx8s", "", "mmx8s"} {
		n := 18
		if part == "" {
			n = 10
		}
		saved := decode[struct {
			Faceplate *faceplate.Faceplate `json:"faceplate"`
		}](t, module(id, part, http.StatusOK))
		check(saved.Faceplate, n)
		p := get(id)
		check(p.Faceplate, n)
		if len(p.Ports) != n || p.Ports[2].Name != "Port3" || len(p.Ports[2].Links) != 1 {
			t.Fatalf("lost cable or wrong inventory after %q", part)
		}
	}
	link("Port18", "Port4")
	module(id, "", http.StatusConflict)
	module(id, "mmx8t", http.StatusConflict)
	check(get(id).Faceplate, 18)
	// The manual editor must apply the same cable checks as the faceplate editor.
	edit := func(dev, parts string, status int) {
		send("PUT", "devices/"+dev, `{"manual":{"name":"Renamed","kind":"switch","gear":"`+gearID+`","parts":`+parts+`}}`, status)
	}
	edit(id, "{}", http.StatusConflict)

	// A 1.36 device created with the module already selected stored
	// copper-first kinds. Port3 is the third copper socket in that case.
	fitted := map[string]string{"exp": "rockwell-1783-mmx8s"}
	kinds := make([]model.InterfaceKind, 18)
	for i := range kinds {
		kinds[i] = model.IfSFP
		if i < 8 {
			kinds[i] = model.IfRJ45
		}
	}
	legacy, err := st.AddManualDevice(t.Context(), store.ManualDevice{Name: "Old DIN", Kind: model.KindSwitch, Gear: gearID, Parts: fitted, Ports: len(kinds), Kinds: kinds})
	if err != nil {
		t.Fatal(err)
	}
	cable, err := st.AddManualLink(t.Context(), store.ManualLinkEnd{DeviceID: legacy, Interface: "Port3"}, store.ManualLinkEnd{DeviceID: peer, Interface: "Port5"})
	if err != nil {
		t.Fatal(err)
	}
	checkLegacy := func() {
		t.Helper()
		p := get(legacy)
		for _, b := range p.Faceplate.Groups {
			for _, slot := range b.Ports {
				if slot.Socket == "p3" && slot.Interface == "Port3" && p.Ports[4].Name == "Port3" && len(p.Ports[4].Links) == 1 {
					return
				}
			}
		}
		t.Fatal("legacy cable moved or disappeared")
	}
	checkLegacy()
	edit(legacy, `{"exp":"rockwell-1783-mmx8s"}`, http.StatusOK)
	module(legacy, "", http.StatusConflict)
	edit(legacy, "{}", http.StatusConflict)
	checkLegacy()
	if err := st.DeleteManualLink(t.Context(), cable); err != nil {
		t.Fatal(err)
	}
	module(legacy, "", http.StatusOK)
	check(get(legacy).Faceplate, 10)

	// A module added later in 1.36 retained just ten interfaces. A
	// second save of that same module should restore the other eight.
	if err := st.SaveFaceplateOverride(t.Context(), faceplate.Override{DeviceID: legacy, Model: gearID, Parts: fitted}); err != nil {
		t.Fatal(err)
	}
	check(get(legacy).Faceplate, 10)
	module(legacy, "mmx8s", http.StatusOK)
	check(get(legacy).Faceplate, 18)
	// Choosing a module on a collected device must never invent interfaces.
	other := state.Devices[0].ID
	before := get(other)
	module(other, "mmx8s", http.StatusOK)
	if got := get(other); len(got.Ports) != len(before.Ports) {
		t.Fatal("collected port count changed")
	}
}
