package api

import (
	"context"
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// An access point's Wi-Fi group (decision 0059): saved, shown with the map,
// changed, a device taken out and added back, removed. Bad requests are refused.
func TestWiFiGroupAPI(t *testing.T) {
	st, next := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	var ap, other string
	for _, d := range next.Devices {
		switch {
		case d.Kind == model.KindAP && ap == "":
			ap = d.ID
		case d.Kind != model.KindAP && other == "":
			other = d.ID
		}
	}
	if ap == "" || other == "" {
		t.Fatal("the lab has no access point")
	}
	url := srv.URL + "/api/wifi-groups/" + ap

	_, body := do(t, nil, "GET", srv.URL+"/api/topology", "")
	if top := decode[Topology](t, body); top.WiFiGroups == nil || len(top.WiFiGroups) != 0 {
		t.Fatalf("Wi-Fi groups before any: %+v", top.WiFiGroups)
	}

	if resp, body := do(t, nil, "PUT", url, `{"by":"columns","count":3,"gap_x":24,"gap_y":16,"dx":-10,"dy":140}`); resp.StatusCode != 200 {
		t.Fatalf("save: %d %s", resp.StatusCode, body)
	}
	if resp, body := do(t, nil, "PUT", url+"/out", `{"device_id":"`+other+`","out":true}`); resp.StatusCode != 200 {
		t.Fatalf("take out: %d %s", resp.StatusCode, body)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/topology", "")
	top := decode[Topology](t, body)
	if len(top.WiFiGroups) != 1 {
		t.Fatalf("Wi-Fi groups: %+v", top.WiFiGroups)
	}
	c := top.WiFiGroups[0]
	if c.APID != ap || c.By != "columns" || c.Count != 3 || c.GapX != 24 || c.GapY != 16 || c.DX != -10 || c.DY != 140 ||
		len(c.Out) != 1 || c.Out[0] != other {
		t.Errorf("Wi-Fi group = %+v", c)
	}

	if resp, _ := do(t, nil, "PUT", url+"/out", `{"device_id":"`+other+`","out":false}`); resp.StatusCode != 200 {
		t.Errorf("add back: %d", resp.StatusCode)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/topology", "")
	if top := decode[Topology](t, body); len(top.WiFiGroups) != 1 || len(top.WiFiGroups[0].Out) != 0 {
		t.Errorf("after adding back: %+v", top.WiFiGroups)
	}

	for name, bad := range map[string][2]string{
		"not JSON":      {url, `{`},
		"bad settings":  {url, `{"by":"diagonal","count":3}`},
		"count 0":       {url, `{"by":"rows","count":0}`},
		"not an AP":     {srv.URL + "/api/wifi-groups/" + other, `{"by":"rows","count":2}`},
		"unknown AP":    {srv.URL + "/api/wifi-groups/dev_nope", `{"by":"rows","count":2}`},
		"out: no id":    {url + "/out", `{"out":true}`},
		"out: unknown":  {url + "/out", `{"device_id":"dev_nope","out":true}`},
		"out: not JSON": {url + "/out", `[`},
	} {
		if resp, _ := do(t, nil, "PUT", bad[0], bad[1]); resp.StatusCode != 400 && resp.StatusCode != 404 {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}

	if resp, _ := do(t, nil, "DELETE", url, ""); resp.StatusCode != 200 {
		t.Errorf("delete: %d", resp.StatusCode)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/topology", "")
	if top := decode[Topology](t, body); len(top.WiFiGroups) != 0 {
		t.Errorf("after delete: %+v", top.WiFiGroups)
	}
}

// groupData records what saving a Wi-Fi group asks the store to unpin.
type groupData struct {
	wifiData
	out   []string
	unpin map[string][]string
}

func (d *groupData) WiFiGroups(context.Context) ([]store.WiFiGroup, error) {
	return []store.WiFiGroup{{APID: "ap2", By: "rows", Count: 2, Out: d.out}}, nil
}

func (d *groupData) SaveWiFiGroup(_ context.Context, g store.WiFiGroup, unpin []string) error {
	d.unpin[g.APID] = unpin
	return nil
}

// Saving an access point's Wi-Fi group unpins, in the same write, the devices it
// sets out: on the map only for its Wi-Fi, not taken out by hand. A device on the
// map by the usual rule (the camera) and one on another access point keep theirs.
func TestWiFiGroupSaveUnpins(t *testing.T) {
	dev := func(id string, kind model.DeviceKind) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: id, Kind: kind, Status: model.StatusUp}, Present: true}
	}
	client := func(id string) model.WiFiClient {
		return model.WiFiClient{DeviceID: id, Band: model.Band5, SignalDBm: -60}
	}
	st := &diff.State{
		Devices: []diff.Device{dev("ap1", model.KindAP), dev("ap2", model.KindAP), dev("cam", model.KindOther),
			dev("phone-a", model.KindClient), dev("phone-b", model.KindClient), dev("tablet", model.KindClient)},
		WiFi: []diff.WiFiState{
			{WiFiAP: model.WiFiAP{DeviceID: "ap2", Source: "unifi", Clients: []model.WiFiClient{
				client("cam"), client("phone-a"), client("phone-b")}}},
			{WiFiAP: model.WiFiAP{DeviceID: "ap1", Source: "unifi", Clients: []model.WiFiClient{client("tablet")}}},
		},
	}
	d := &groupData{wifiData: wifiData{st: st}, out: []string{"phone-b"}, unpin: map[string][]string{}}
	srv := apiServer(t, Deps{Data: d, Auth: AuthConfig{Mode: AuthNone}})
	for _, ap := range []string{"ap2", "ap1"} {
		if resp, body := do(t, nil, "PUT", srv.URL+"/api/wifi-groups/"+ap, `{"by":"rows","count":2}`); resp.StatusCode != 200 {
			t.Fatalf("save %s: %d %s", ap, resp.StatusCode, body)
		}
	}
	if got := d.unpin["ap2"]; !slices.Equal(got, []string{"phone-a"}) {
		t.Errorf("ap2 unpins %v, want [phone-a]", got)
	}
	if got := d.unpin["ap1"]; !slices.Equal(got, []string{"tablet"}) {
		t.Errorf("ap1 unpins %v, want [tablet]", got)
	}
}
