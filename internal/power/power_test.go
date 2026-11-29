package power

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func dev(id, name string, kind model.DeviceKind) diff.Device {
	return diff.Device{Device: model.Device{ID: id, Name: name, Kind: kind, Status: model.StatusUp}, Present: true}
}

func reading(kind, devID, name string, w *float64) diff.PowerState {
	return diff.PowerState{PowerInfo: model.PowerInfo{DeviceID: devID, Kind: kind, Name: name, Watts: w, Source: "s"}}
}

// A UPS (load only, rated 1000 W) feeds a PDU (measured, two outlets: a
// server with its own Redfish reading and a NAS) and a switch; a plug feeds
// a desk switch not on the UPS. The router is on nothing.
func lab() Input {
	ups := reading(model.PowerUPS, "u", "ups", nil)
	ups.LoadPct, ups.RatedW, ups.RuntimeS, ups.LowRuntimeS = model.F(30), model.F(1000), model.F(1800), model.F(120)
	ups.Clients = []string{"10.0.0.10"}
	pdu := reading(model.PowerPDU, "p", "pdu", model.F(220))
	pdu.Outlets = []model.Outlet{{ID: "1", Watts: model.F(140)}, {ID: "2", Watts: model.F(80)}}
	guest := dev("g", "vm-01", model.KindServer)
	guest.ParentID = "srv"
	return Input{
		Readings: []diff.PowerState{ups, pdu, reading(model.PowerServer, "srv", "1", model.F(150)),
			reading(model.PowerPlug, "pl", "plug", model.F(9))},
		Devices: []diff.Device{dev("u", "ups-01", model.KindOther), dev("p", "pdu-01", model.KindOther),
			dev("srv", "pve-01", model.KindServer), dev("nas", "nas-01", model.KindNAS), dev("sw", "sw-core", model.KindSwitch),
			dev("pl", "plug-01", model.KindOther), dev("desk", "sw-desk", model.KindSwitch), dev("gw", "gw-01", model.KindRouter), guest},
		Feeds: []Feed{
			{Feed: "ups:u/ups", DeviceID: "p"}, {Feed: "ups:u/ups", DeviceID: "sw"},
			{Feed: "pdu:p/pdu", DeviceID: "srv", Outlet: "1"}, {Feed: "pdu:p/pdu", DeviceID: "nas", Outlet: "2"},
			{Feed: "plug:pl/plug", DeviceID: "desk"},
		},
		Items:     []Item{{ID: 1, RackID: 7, Rack: "Rack", Kind: "server", DeviceID: "srv"}, {ID: 2, RackID: 7, Rack: "Rack", Kind: "ups", DeviceID: "u"}},
		Addresses: map[string]string{"10.0.0.10": "srv"},
		Price:     0.3,
		Now:       time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC),
	}
}

func TestAssess(t *testing.T) {
	v := Assess(lab())
	// UPS ≈ 300 W (30 % of 1000) + the plug 9 W; the PDU and the server are inside the UPS.
	if v.Lab.Watts != 309 || !v.Lab.Estimated || v.Lab.Meters != 2 {
		t.Errorf("lab: %+v", v.Lab)
	}
	if len(v.UPS) != 1 || len(v.Meters) != 3 {
		t.Fatalf("ups %d meters %d", len(v.UPS), len(v.Meters))
	}
	u := v.UPS[0]
	if *u.Draw != 300 || !u.Estimated || len(u.Powers) != 2 {
		t.Fatalf("ups: %+v", u)
	}
	var pdu Target
	for _, x := range u.Powers {
		if x.DeviceID == "p" {
			pdu = x
		}
	}
	if pdu.Feed != "pdu:p/pdu" || len(pdu.Children) != 2 || *pdu.Watts != 220 {
		t.Errorf("pdu under the ups: %+v", pdu)
	}
	draw := map[string]DeviceDraw{}
	for _, d := range v.Devices {
		draw[d.DeviceID] = d
	}
	if d := draw["srv"]; *d.Watts != 150 || len(d.UPS) != 1 || d.Rack != "Rack" {
		t.Errorf("server: %+v", d) // its own reading beats its outlet's
	}
	if d := draw["nas"]; *d.Watts != 80 || len(d.UPS) != 1 {
		t.Errorf("nas: %+v", d) // the outlet that feeds only it
	}
	if d := draw["desk"]; *d.Watts != 9 || len(d.UPS) != 0 {
		t.Errorf("desk: %+v", d)
	}
	var noUPS []string
	for _, d := range v.NoUPS {
		noUPS = append(noUPS, d.Name)
	}
	if len(noUPS) != 2 || noUPS[0] != "gw-01" || noUPS[1] != "sw-desk" {
		t.Errorf("not on a UPS: %v", noUPS)
	}
	// The power cut: the router and desk switch at once; the guest, then its
	// host (a NUT client) at low battery; the rest when the battery is empty.
	steps := u.Shutdown
	if len(steps) != 4 || steps[0].At != "now" || steps[1].Targets[0] != "vm-01" || steps[2].Targets[0] != "pve-01" ||
		*steps[2].AfterS != 1680 || *steps[3].AfterS != 1800 || len(steps[3].Targets) != 3 {
		t.Errorf("shutdown: %+v", steps)
	}
	if len(v.Racks) != 1 || v.Racks[0].Total.Watts != 300 {
		t.Errorf("racks: %+v", v.Racks) // the UPS in the rack counts, the server behind it doesn't
	}
}

func TestRatedOverridesAndHistory(t *testing.T) {
	in := lab()
	in.Rated = map[string]float64{"ups:u/ups": 2700}
	h := in.Now.Add(-2 * time.Hour).Truncate(time.Hour)
	in.Rollups = []Rollup{
		{Subject: "ups:u/ups", Hour: h, LSamples: 12, SumLoad: 12 * 20},                     // 20 % of 2700 = 540 W
		{Subject: "plug:pl/plug", Hour: h, WSamples: 12, SumW: 12 * 10},                     // 10 W
		{Subject: "server:srv/1", Hour: h, WSamples: 12, SumW: 12 * 150},                    // inside the UPS: not counted
		{Subject: "ups:u/ups", Hour: h.Add(-40 * 24 * time.Hour), LSamples: 1, SumLoad: 99}, // too old
	}
	v := Assess(in)
	if v.Lab.Watts != 819 { // 30 % of 2700 + 9
		t.Errorf("lab now: %v", v.Lab.Watts)
	}
	if v.Hours30d != 1 || v.AvgW30d != 550 || v.KWh30d != 0.6 || v.KWhMonth != 401.8 || v.CostMonth != 120.54 {
		t.Errorf("energy: hours %d avg %v kwh %v month %v cost %v", v.Hours30d, v.AvgW30d, v.KWh30d, v.KWhMonth, v.CostMonth)
	}
	if len(v.History) != 1 || v.History[0].Watts != 550 {
		t.Errorf("history: %+v", v.History)
	}
}

type watcher struct {
	name string
	fp   atomic.Value
	err  error
}

func (w *watcher) Name() string { return w.name }
func (w *watcher) Kind() string { return "nut" }
func (w *watcher) Collect(context.Context) (*collector.Snapshot, error) {
	return nil, errors.New("not used")
}
func (w *watcher) WatchPower(context.Context) (string, error) { return w.fp.Load().(string), w.err }

func TestWatch(t *testing.T) {
	a := &watcher{name: "a"}
	a.fp.Store("OL")
	sw := &watcher{name: "switch"}
	sw.fp.Store("")
	w := &Watch{Sources: func(context.Context) ([]collector.Collector, error) { return []collector.Collector{a, sw}, nil },
		Every: time.Second, Trigger: func() {}}
	ctx := context.Background()
	if w.Round(ctx) {
		t.Error("the first answer is no change")
	}
	if w.Round(ctx) {
		t.Error("same answer: no change")
	}
	a.fp.Store("OB DISCHRG")
	if !w.Round(ctx) {
		t.Error("on battery: a change")
	}
	a.err = errors.New("timeout")
	if w.Round(ctx) {
		t.Error("an error is no change")
	}
}
