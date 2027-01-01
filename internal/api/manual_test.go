package api

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// M8: suggestions, devices and cables added by hand, over the API, on the
// recorded lab (whose MAC tables hold one suggested port: two devices on one
// switch port, no cable or LLDP to either).
func TestManualAPI(t *testing.T) {
	st, state := labStore(t)
	n := 0
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Trigger: func() { n++ }})
	u := srv.URL

	_, body := do(t, nil, "GET", u+"/api/suggestions", "")
	sg := decode[struct{ Suggestions []SuggestionDTO }](t, body).Suggestions
	if len(sg) != 1 || len(sg[0].Devices) != 2 || sg[0].Switch.Interface == "" || sg[0].SwitchName == "" || sg[0].State != "open" {
		t.Fatalf("suggestions: %s", body)
	}
	resp, body := do(t, nil, "POST", u+"/api/suggestions/"+sg[0].ID+"/accept", `{"name": "door hub switch"}`)
	if resp.StatusCode != http.StatusCreated || n != 1 {
		t.Fatalf("accept: %d %s (triggered %d)", resp.StatusCode, body, n)
	}
	dumb := decode[struct{ ID string }](t, body).ID
	if resp, _ := do(t, nil, "POST", u+"/api/suggestions/"+sg[0].ID+"/dismiss", ""); resp.StatusCode != http.StatusConflict {
		t.Errorf("dismissing an accepted suggestion: %d", resp.StatusCode)
	}
	_, body = do(t, nil, "GET", u+"/api/devices/"+dumb, "")
	det := decode[DeviceDetail](t, body)
	if det.Kind != model.KindUnmanaged || det.Source != "manual" || det.Name != "door hub switch" || len(det.Links) != 1 ||
		det.Links[0].Source != model.LinkManual || det.Links[0].Remote.Interface != sg[0].Switch.Interface {
		t.Errorf("accepted device: %s", body)
	}
	if _, body = do(t, nil, "GET", u+"/api/suggestions?all=1", ""); !strings.Contains(body, `"state":"accepted"`) {
		t.Errorf("all suggestions: %s", body)
	}

	// Add by hand.
	for _, bad := range []string{`{}`, `{"name": "x", "kind": "toaster"}`, `{"name": "x", "ports": -1}`, `{"name": "x", "extra": 1}`} {
		if resp, body := do(t, nil, "POST", u+"/api/devices", bad); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("POST /api/devices %s: %d %s", bad, resp.StatusCode, body)
		}
	}
	resp, body = do(t, nil, "POST", u+"/api/devices", `{"name": "desk switch", "kind": "unmanaged", "ports": 5}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add device: %d %s", resp.StatusCode, body)
	}
	desk := decode[struct{ ID string }](t, body).ID
	var host, hostPort string
	for _, d := range state.Devices {
		if d.Kind == model.KindServer && !d.IsGuest() {
			host = d.ID
		}
	}
	for _, i := range state.Interfaces {
		if i.DeviceID == host && i.Kind.IsPhysical() {
			hostPort = i.Name
			break
		}
	}
	if resp, body := do(t, nil, "POST", u+"/api/links", `{"a": {"device_id": "`+desk+`", "interface": "Port9"}, "b": {"device_id": "`+host+`"}}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("cable to a port the device doesn't have: %d %s", resp.StatusCode, body)
	}
	resp, body = do(t, nil, "POST", u+"/api/links", `{"a": {"device_id": "`+desk+`", "interface": "Port1"}, "b": {"device_id": "`+host+`", "interface": "`+hostPort+`"}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add cable: %d %s", resp.StatusCode, body)
	}
	link := decode[struct{ ID string }](t, body).ID
	if resp, _ := do(t, nil, "POST", u+"/api/links", `{"a": {"device_id": "`+desk+`", "interface": "Port1"}, "b": {"device_id": "`+dumb+`"}}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("second cable on a port: %d", resp.StatusCode)
	}
	if resp, body := do(t, nil, "PUT", u+"/api/devices/"+desk, `{"manual": {"name": "office switch", "kind": "unmanaged", "ports": 8}}`); resp.StatusCode != http.StatusOK {
		t.Errorf("edit: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "PUT", u+"/api/devices/"+host, `{"manual": {"name": "x"}}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("editing a discovered device by hand: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "PUT", u+"/api/devices/"+desk, `{"manual": {"name": "x"}, "faceplate": null}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("manual + faceplate in one body: %d", resp.StatusCode)
	}
	_, body = do(t, nil, "GET", u+"/api/devices/"+desk, "")
	if det := decode[DeviceDetail](t, body); det.Name != "office switch" || len(det.Interfaces) != 8 || len(det.Links) != 1 {
		t.Errorf("edited device: %s", body)
	}
	// Only manual things can be removed.
	if resp, _ := do(t, nil, "DELETE", u+"/api/links/"+state.Links[0].ID, ""); resp.StatusCode != http.StatusConflict {
		t.Errorf("removing a discovered link: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/devices/"+host, ""); resp.StatusCode != http.StatusConflict {
		t.Errorf("removing a discovered device: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/links/"+link, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove cable: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "DELETE", u+"/api/devices/"+desk, ""); resp.StatusCode != http.StatusNoContent {
		t.Errorf("remove device: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", u+"/api/devices/"+desk, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("removed device still served: %d", resp.StatusCode)
	}
	_, body = do(t, nil, "GET", u+"/api/events?limit=20", "")
	for _, k := range []string{"device_added", "link_added", "link_removed", "device_removed"} {
		if !strings.Contains(body, `"kind":"`+k+`"`) {
			t.Errorf("no %s event: %s", k, body)
		}
	}
	if n != 6 { // accept, add device, add cable, edit, remove cable, remove device
		t.Errorf("each change should queue a cycle: %d", n)
	}
}

// Any device can be renamed; its own name still finds it (decision 0142).
func TestRenameDeviceAPI(t *testing.T) {
	st, state := labStore(t)
	n := 0
	u := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Trigger: func() { n++ }}).URL
	d := state.Devices[0]
	path := u + "/api/devices/" + d.ID
	get := func() DeviceDetail {
		t.Helper()
		_, body := do(t, nil, "GET", path, "")
		return decode[DeviceDetail](t, body)
	}
	if x := get(); x.ReportedName != "" {
		t.Errorf("reported_name without a rename: %q", x.ReportedName)
	}
	if resp, body := do(t, nil, "PUT", path, `{"name": "Rack one"}`); resp.StatusCode != http.StatusOK || n != 1 {
		t.Fatalf("rename: %d %s (triggered %d)", resp.StatusCode, body, n)
	}
	if x := get(); x.Name != "Rack one" || x.ReportedName != d.Name || len(x.ManualFields) != 1 {
		t.Errorf("renamed: %q, reported %q, %v", x.Name, x.ReportedName, x.ManualFields)
	}
	for _, q := range []string{"Rack+one", url.QueryEscape(d.Name)} {
		if _, body := do(t, nil, "GET", u+"/api/devices?q="+q, ""); !strings.Contains(body, d.ID) {
			t.Errorf("search %s doesn't find it", q)
		}
	}
	for _, bad := range []string{`{"name": 5}`, `{"name": "a\nb"}`, `{"name": "x", "faceplate": null}`, `{"title": "x"}`, `{}`} {
		if resp, _ := do(t, nil, "PUT", path, bad); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("PUT %s: %d", bad, resp.StatusCode)
		}
	}
	if resp, _ := do(t, nil, "PUT", u+"/api/devices/dev_nope", `{"name": "x"}`); resp.StatusCode != http.StatusNotFound {
		t.Errorf("no such device: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "PUT", path, `{"name": ""}`); resp.StatusCode != http.StatusOK {
		t.Errorf("reset: %d", resp.StatusCode)
	}
	if x := get(); x.Name != d.Name || x.ReportedName != "" || len(x.ManualFields) != 0 {
		t.Errorf("reset: %q, reported %q, %v", x.Name, x.ReportedName, x.ManualFields)
	}
}

// A discovered device can be given another type, and its source's again (decision 0209).
func TestDeviceKindAPI(t *testing.T) {
	st, state := labStore(t)
	n := 0
	u := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Trigger: func() { n++ }}).URL
	i := slices.IndexFunc(state.Devices, func(d diff.Device) bool { return d.Kind == model.KindSwitch })
	path := u + "/api/devices/" + state.Devices[i].ID
	for _, x := range []struct {
		body     string
		code     int
		kind     model.DeviceKind
		reported model.DeviceKind
	}{
		{`{"kind": "router"}`, http.StatusOK, model.KindRouter, model.KindSwitch},
		{`{"kind": "toaster"}`, http.StatusBadRequest, model.KindRouter, model.KindSwitch},
		{`{"kind": 5}`, http.StatusBadRequest, model.KindRouter, model.KindSwitch},
		{`{"kind": "ap", "name": "x"}`, http.StatusBadRequest, model.KindRouter, model.KindSwitch},
		{`{"kind": ""}`, http.StatusOK, model.KindSwitch, ""},
	} {
		if resp, body := do(t, nil, "PUT", path, x.body); resp.StatusCode != x.code {
			t.Errorf("PUT %s: %d %s", x.body, resp.StatusCode, body)
		}
		_, body := do(t, nil, "GET", path, "")
		if d := decode[DeviceDetail](t, body); d.Kind != x.kind || d.ReportedKind != x.reported {
			t.Errorf("after %s: %q, reported %q", x.body, d.Kind, d.ReportedKind)
		}
	}
	if n != 2 {
		t.Errorf("each change should queue a cycle: %d", n)
	}
}
