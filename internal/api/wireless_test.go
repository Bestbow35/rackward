package api

import (
	"context"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// wifiData is a store holding just what the map and a device's page read.
type wifiData struct {
	Data
	st     *diff.State
	layout map[string]store.Position
	zones  []store.MapZone
}

func (d wifiData) LoadState(context.Context) (*diff.State, error)                  { return d.st, nil }
func (d wifiData) Layout(context.Context) (map[string]store.Position, error)       { return d.layout, nil }
func (d wifiData) MapZones(context.Context) ([]store.MapZone, error)               { return d.zones, nil }
func (d wifiData) NoZone(context.Context) ([]string, error)                        { return nil, nil }
func (d wifiData) MapCards(context.Context) (map[string]store.MapCard, error)      { return nil, nil }
func (d wifiData) LastRuns(context.Context) ([]store.Run, error)                   { return nil, nil }
func (d wifiData) WiFiGroups(context.Context) ([]store.WiFiGroup, error)           { return nil, nil }
func (d wifiData) Events(context.Context, store.EventQuery) ([]model.Event, error) { return nil, nil }

// A camera on Wi-Fi is on the map joined to its access point, which isn't a
// cable; a phone on the same access point shows on the access point, and on
// the map only when every Wi-Fi device is asked for (decision 0045).
func TestWirelessConnections(t *testing.T) {
	dev := func(id, name string, kind model.DeviceKind) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: name, Kind: kind, Status: model.StatusUp}, Present: true}
	}
	old, now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	client := func(id string, dbm int) model.WiFiClient {
		return model.WiFiClient{DeviceID: id, MAC: "02:00:00:00:00:01", Band: model.Band5, Channel: 40, SignalDBm: dbm}
	}
	st := &diff.State{
		Devices: []diff.Device{dev("ap1", "ap-hall", model.KindAP), dev("ap2", "ap-yard", model.KindAP),
			dev("cam", "cam-garage", model.KindOther), dev("phone", "phone", model.KindClient)},
		WiFi: []diff.WiFiState{
			{ReadAt: now, WiFiAP: model.WiFiAP{DeviceID: "ap2", Source: "unifi", Clients: []model.WiFiClient{
				client("cam", -58), client("phone", -70), client("", -40), client("ap2", -30), client("gone", -50)}}},
			// An older report from a controller that stopped answering loses.
			{ReadAt: old, WiFiAP: model.WiFiAP{DeviceID: "ap1", Source: "old", Clients: []model.WiFiClient{client("cam", -30)}}},
		},
	}
	srv := apiServer(t, Deps{Data: wifiData{st: st}, Auth: AuthConfig{Mode: AuthNone}})

	resp, body := do(t, nil, "GET", srv.URL+"/api/topology", "")
	if resp.StatusCode != 200 {
		t.Fatalf("topology: %d %s", resp.StatusCode, body)
	}
	topo := decode[Topology](t, body)
	if len(topo.Nodes) != 3 || topo.WiFiMore != 1 {
		t.Errorf("by default: %d nodes, %d more on Wi-Fi", len(topo.Nodes), topo.WiFiMore)
	}
	// Every Wi-Fi device: the phone joins, marked as there for its Wi-Fi alone.
	_, body = do(t, nil, "GET", srv.URL+"/api/topology?wifi=1", "")
	all := decode[Topology](t, body)
	only := map[string]bool{}
	for _, n := range all.Nodes {
		if n.WiFiOnly {
			only[n.ID] = true
		}
	}
	if len(all.Nodes) != 4 || len(all.Wireless) != 2 || all.WiFiMore != 1 || len(only) != 1 || !only["phone"] || len(all.Links) != 0 {
		t.Errorf("all Wi-Fi: %d nodes, %d connections, %d more, only %v", len(all.Nodes), len(all.Wireless), all.WiFiMore, only)
	}
	if len(topo.Links) != 0 {
		t.Errorf("Wi-Fi made a cable: %+v", topo.Links)
	}
	if len(topo.Wireless) != 1 {
		t.Fatalf("on the map: %+v", topo.Wireless)
	}
	if w := topo.Wireless[0]; w.APID != "ap2" || w.APName != "ap-yard" || w.DeviceID != "cam" || w.Band != "5" ||
		w.Channel != 40 || w.SignalDBm != -58 || w.Quality != "good" || w.Source != "unifi" || !w.ReadAt.Equal(now) {
		t.Errorf("camera: %+v", w)
	}

	detail := func(id string) []WirelessDTO {
		resp, body := do(t, nil, "GET", srv.URL+"/api/devices/"+id, "")
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", id, resp.StatusCode, body)
		}
		return decode[DeviceDetail](t, body).Wireless
	}
	if w := detail("ap2"); len(w) != 2 || w[0].DeviceName != "cam-garage" || w[1].DeviceName != "phone" || w[1].Quality != "fair" {
		t.Errorf("access point: %+v", w)
	}
	if w := detail("phone"); len(w) != 1 || w[0].APName != "ap-yard" {
		t.Errorf("phone: %+v", w)
	}
	if w := detail("ap1"); w == nil || len(w) != 0 {
		t.Errorf("an access point with nothing on it: %#v", w)
	}
}

func TestSignalQuality(t *testing.T) {
	for dbm, want := range map[int]string{-30: "excellent", -55: "excellent", -56: "good", -65: "good", -72: "fair", -73: "weak", -80: "weak", -81: "very weak"} {
		if got := signalQuality(dbm); got != want {
			t.Errorf("%d dBm: %s, want %s", dbm, got, want)
		}
	}
}

// Said by hand (decision 0136): on the map without asking for every Wi-Fi
// device, without a signal; what a source reports comes first.
func TestWirelessByHand(t *testing.T) {
	dev := func(id, name string, kind model.DeviceKind) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: name, Kind: kind, Status: model.StatusUp}, Present: true}
	}
	at := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	st := &diff.State{
		// The access point was only ever found by its address: a client.
		Devices: []diff.Device{dev("ap1", "node", model.KindClient), dev("ap2", "ap-yard", model.KindAP),
			dev("plug", "plug", model.KindClient), dev("cam", "cam", model.KindOther)},
		WiFi: []diff.WiFiState{{ReadAt: at, WiFiAP: model.WiFiAP{DeviceID: "ap2", Source: "unifi",
			Clients: []model.WiFiClient{{DeviceID: "cam", Band: model.Band5, SignalDBm: -58}}}}},
		ManualWiFi: []diff.ManualWiFi{{DeviceID: "plug", APID: "ap1", Added: at}, {DeviceID: "cam", APID: "ap1", Added: at}},
	}
	srv := apiServer(t, Deps{Data: wifiData{st: st}, Auth: AuthConfig{Mode: AuthNone}})
	resp, body := do(t, nil, "GET", srv.URL+"/api/topology", "")
	if resp.StatusCode != 200 {
		t.Fatalf("topology: %d %s", resp.StatusCode, body)
	}
	topo := decode[Topology](t, body)
	if len(topo.Nodes) != 4 || topo.WiFiMore != 0 || len(topo.Wireless) != 2 {
		t.Fatalf("%d nodes, %d more, %+v", len(topo.Nodes), topo.WiFiMore, topo.Wireless)
	}
	if w := topo.Wireless[0]; w.DeviceID != "cam" || w.APID != "ap2" || w.ByHand || w.SignalDBm != -58 {
		t.Errorf("reported: %+v", w)
	}
	if w := topo.Wireless[1]; w.DeviceID != "plug" || w.APID != "ap1" || !w.ByHand || w.SignalDBm != 0 || w.Quality != "" {
		t.Errorf("by hand: %+v", w)
	}
}
