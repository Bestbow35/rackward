package floorplan

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func dev(id, name string, kind model.DeviceKind) diff.Device {
	return diff.Device{Device: model.Device{ID: id, Name: name, Kind: kind, Status: model.StatusUp}}
}

func lab() Input {
	st := &diff.State{
		Devices: []diff.Device{dev("sw", "sw-01", model.KindSwitch), dev("pc", "pc-01", model.KindClient),
			dev("srv", "srv-01", model.KindServer), dev("idrac", "idrac-01", model.KindClient)},
		Interfaces: []model.Interface{
			{DeviceID: "sw", Name: "ge-0/0/7", PortIndex: 7, OperUp: true, SpeedMbps: 1000, PoEWatts: 4.5},
			{DeviceID: "sw", Name: "ge-0/0/8", PortIndex: 8, BondParent: "ae0"},
			{DeviceID: "sw", Name: "ge-0/0/9", PortIndex: 9, OperUp: true},
		},
		Links: []diff.Link{
			{Link: model.Link{A: model.Endpoint{DeviceID: "sw", Interface: "ge-0/0/7"}, B: model.Endpoint{DeviceID: "pc"}, Source: model.LinkFDB}, Status: diff.LinkUp},
			{Link: model.Link{A: model.Endpoint{DeviceID: "srv", Interface: "eno1"}, B: model.Endpoint{DeviceID: "sw", Interface: "ae0"}, Source: model.LinkLACP}, Status: diff.LinkUp},
		},
	}
	racks := []store.Rack{{ID: 1, Name: "R1", Items: []store.RackItem{
		{ID: 10, RackID: 1, Kind: "patch", Label: "pp-a", Position: 5},
		{ID: 11, RackID: 1, Kind: "patch", Label: "pp-b", Position: 4},
		{ID: 12, RackID: 1, Kind: "switch", DeviceID: "sw", Position: 3},
		{ID: 13, RackID: 1, Kind: "switch", Label: "dumb", Position: 2},
		{ID: 14, RackID: 1, Kind: "server", DeviceID: "srv", Position: 1},
	}}}
	cables := []store.RackCable{
		{ID: 100, AItem: 10, APort: "r1", Exit: "x", JackID: 50, JackPort: 1},    // jack → pp-a back 1
		{ID: 101, AItem: 10, APort: "1", BItem: 11, BPort: "r1", Color: "blue"},  // pp-a front 1 → pp-b back 1
		{ID: 102, AItem: 12, APort: "p7", BItem: 11, BPort: "1", Color: "green"}, // pp-b front 1 → switch "p7"
		{ID: 103, AItem: 10, APort: "r2", Exit: "x", JackID: 50, JackPort: 2},    // jack 2 → pp-a back 2: nothing on front 2
		{ID: 104, AItem: 13, APort: "p3", Exit: "x", JackID: 51, JackPort: 1},    // unlinked switch
		{ID: 105, AItem: 14, APort: "bmc", Exit: "x", JackID: 51, JackPort: 2},   // a server's controller
		{ID: 106, AItem: 10, APort: "r3", Exit: "x", JackID: 51, JackPort: 3},    // pp-a back 3 → front 3 leaves again
		{ID: 107, AItem: 10, APort: "3", Exit: "office"},
	}
	floors := []store.Floor{{ID: 1, Name: "Ground", WidthM: 10, HeightM: 10, Items: []store.FloorItem{
		{ID: 50, FloorID: 1, Kind: "jack", Label: "office", Ports: 3, JackPorts: []store.JackPort{
			{Port: 1, CableID: 100}, {Port: 2, CableID: 103}, {Port: 3}}},
		{ID: 51, FloorID: 1, Kind: "jack", Label: "lab", Ports: 4, JackPorts: []store.JackPort{
			{Port: 1, CableID: 104}, {Port: 2, CableID: 105}, {Port: 3, CableID: 106}, {Port: 4, DeviceID: "sw", Iface: "ge-0/0/8"}}},
	}}}
	return Input{Floors: floors, Racks: racks, Cables: cables, State: st,
		BMCs: []store.BMC{{DeviceID: "idrac", HostDeviceID: "srv"}}}
}

func TestTraces(t *testing.T) {
	in := lab()
	trs := Traces(in)
	by := map[string]Trace{}
	for _, tr := range trs {
		by[tr.Jack] = tr
	}
	if len(trs) != 7 {
		t.Fatalf("traces = %d", len(trs))
	}
	// Through two patch panels to the switch's port 7 ("p7" on the drawing).
	tr := by["office / 1"]
	if tr.End == nil || tr.End.DeviceID != "sw" || tr.End.Iface != "ge-0/0/7" || !tr.End.Known || !tr.End.Up ||
		tr.End.PoEWatts != 4.5 || len(tr.End.Peers) != 1 || tr.End.Peers[0].Name != "pc-01" || tr.Problem != "" {
		t.Errorf("office / 1 = %+v end %+v", tr, tr.End)
	}
	var kinds []string
	for _, h := range tr.Hops {
		kinds = append(kinds, h.Kind)
	}
	if strings.Join(kinds, " ") != "jack run panel cord panel cord port" {
		t.Errorf("hops = %v", kinds)
	}
	if h := tr.Hops[2]; h.Text != "pp-a (R1, U5) port 1 (front)" || h.ItemID != 10 || h.Port != "1" {
		t.Errorf("panel hop = %+v", h)
	}
	if p := by["office / 2"].Problem; !strings.Contains(p, "nothing is plugged into pp-a's front port 2") {
		t.Errorf("office / 2 problem = %q", p)
	}
	if p := by["office / 3"].Problem; !strings.HasPrefix(p, "not wired") {
		t.Errorf("office / 3 problem = %q", p)
	}
	if tr := by["lab / 1"]; tr.End == nil || tr.End.DeviceID != "" || tr.End.Name != "dumb" || !strings.Contains(tr.Problem, "isn't linked") {
		t.Errorf("lab / 1 = %+v", tr)
	}
	if tr := by["lab / 2"]; tr.End == nil || tr.End.DeviceID != "idrac" || tr.Problem != "" {
		t.Errorf("lab / 2 (controller) = %+v", tr)
	}
	if p := by["lab / 3"].Problem; !strings.Contains(p, "leaves the rack again (office)") {
		t.Errorf("lab / 3 problem = %q", p)
	}
	// Straight to a bond member: its bond's links count.
	if tr := by["lab / 4"]; tr.End == nil || tr.End.Iface != "ge-0/0/8" || len(tr.End.Peers) != 1 || tr.End.Peers[0].Name != "srv-01" {
		t.Errorf("lab / 4 = %+v", tr.End)
	}
	at := JacksAt(in, trs)
	if refs := at["sw/ge-0/0/7"]; len(refs) != 1 || refs[0].Jack != "office / 1" || refs[0].FloorID != 1 {
		t.Errorf("jacks at port 7 = %+v", refs)
	}
}

func TestPanelIDInTraces(t *testing.T) {
	in := lab()
	in.Racks[0].Items[0].PanelID = "A"
	in.Racks[0].Items[1].PanelID = "B"
	traces := Traces(in)
	tr := traces[0]
	if tr.End == nil || tr.End.Iface != "ge-0/0/7" || len(tr.Hops) != 7 {
		t.Fatalf("run through two panels: %+v", tr)
	}
	for i, want := range map[int]string{2: "pp-a (R1, U5) port A1 (front)", 4: "pp-b (R1, U4) port B1 (front)"} {
		if h := tr.Hops[i]; h.Port != "1" || h.Text != want {
			t.Errorf("hop %d = %+v, want %q at key 1", i, h, want)
		}
	}
	if got := traces[1].Problem; got != "nothing is plugged into pp-a's front port A2" {
		t.Errorf("loose end: %q", got)
	}
}

func TestTraceLoop(t *testing.T) {
	in := lab()
	// pp-a front 1 ↔ pp-a back 1 is the run itself; make front 1 go to back 4 and front 4 back to back 1.
	in.Cables = []store.RackCable{
		{ID: 100, AItem: 10, APort: "r1", Exit: "x", JackID: 50, JackPort: 1},
		{ID: 101, AItem: 10, APort: "1", BItem: 10, BPort: "r4"},
		{ID: 102, AItem: 10, APort: "4", BItem: 10, BPort: "r1"},
	}
	for _, tr := range Traces(in) {
		if tr.Jack == "office / 1" && !strings.Contains(tr.Problem, "loop") {
			t.Errorf("loop = %+v", tr)
		}
	}
}

func TestCrosses(t *testing.T) {
	for _, c := range []struct {
		seg  [8]float64
		want bool
	}{
		{[8]float64{0, 0, 10, 0, 5, -1, 5, 1}, true},
		{[8]float64{0, 0, 10, 0, 11, -1, 11, 1}, false},
		{[8]float64{0, 0, 10, 0, 0, 1, 10, 1}, false}, // parallel
		{[8]float64{0, 0, 10, 0, 5, 0, 5, 3}, false},  // touches: a client on the wall isn't behind it
	} {
		s := c.seg
		if got := crosses(s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7]); got != c.want {
			t.Errorf("crosses(%v) = %v", s, got)
		}
	}
	walls := []store.Wall{{X1: 5, Y1: -5, X2: 5, Y2: 5, Material: "concrete"}, {X1: 7, Y1: -5, X2: 7, Y2: 5, Material: "drywall"}}
	if got := WallsDB(walls, model.Band5, 0, 0, 10, 0); got != 22 {
		t.Errorf("walls = %g", got)
	}
}

// Placed clients at known distances whose signals follow n = 3 give n = 3
// back; with none, the default.
func TestCoverageFit(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	gain := 5.0
	signal := func(d float64) int {
		return int(math.Round(ClientTxDBm + gain - FSPL1m(model.Band5) - 10*3*math.Log10(d)))
	}
	st := &diff.State{
		Devices: []diff.Device{dev("ap", "ap-01", model.KindAP), dev("c1", "c1", model.KindClient), dev("c2", "c2", model.KindClient),
			dev("c3", "c3", model.KindClient)},
		WiFi: []diff.WiFiState{{ReadAt: now, WiFiAP: model.WiFiAP{DeviceID: "ap", Source: "u",
			Radios: []model.WiFiRadio{{Band: model.Band5, Channel: 36, TxPowerDBm: model.F(23), AntennaGainDBi: model.F(gain)}, {Band: model.Band24}},
			Clients: []model.WiFiClient{
				{DeviceID: "c1", MAC: "m1", Band: model.Band5, SignalDBm: signal(4)},
				{DeviceID: "c2", MAC: "m2", Band: model.Band5, SignalDBm: signal(8)},
				{DeviceID: "c3", MAC: "m3", Band: model.Band5, SignalDBm: -80},
			}}}},
	}
	floor := store.Floor{ID: 1, Name: "F", WidthM: 20, HeightM: 20, Items: []store.FloorItem{
		{ID: 1, Kind: "device", DeviceID: "ap", X: 2, Y: 2},
		{ID: 2, Kind: "device", DeviceID: "c1", X: 6, Y: 2},
		{ID: 3, Kind: "device", DeviceID: "c2", X: 2, Y: 10},
	}}
	covs := Coverages(Input{Floors: []store.Floor{floor}, State: st})
	if len(covs) != 1 || len(covs[0].APs) != 1 {
		t.Fatalf("coverage = %+v", covs)
	}
	c := covs[0]
	var f5, f24 Fit
	for _, f := range c.Fits {
		switch f.Band {
		case model.Band5:
			f5 = f
		case model.Band24:
			f24 = f
		}
	}
	if f5.Basis != "measured" || f5.Samples != 2 || math.Abs(f5.Exponent-3) > 0.1 || f5.MAEdB == nil || *f5.MAEdB > 1 {
		t.Errorf("5 GHz fit = %+v", f5)
	}
	if f24.Basis != "other bands" || math.Abs(f24.Exponent-3) > 0.1 {
		t.Errorf("2.4 GHz fit = %+v", f24)
	}
	ap := c.APs[0]
	if ap.Clients[0].Name != "c3" || ap.Clients[0].Placed || !ap.Clients[1].Placed {
		t.Errorf("AP clients (weakest first) = %+v", ap.Clients)
	}
	for _, r := range ap.Radios {
		if r.Band == model.Band24 && !r.Assumed {
			t.Errorf("2.4 GHz with no power reported should be assumed: %+v", r)
		}
		if r.Band == model.Band5 && (r.Assumed || r.RefDBm != round1(23+gain-FSPL1m(model.Band5))) {
			t.Errorf("5 GHz radio = %+v", r)
		}
	}
	if len(c.Clients) != 2 || c.Clients[0].ExpectedDBm == nil || c.Clients[0].DistM != 4 {
		t.Errorf("placed clients = %+v", c.Clients)
	}

	// No placed clients: the default (walls drawn → the lower one).
	floor.Items = floor.Items[:1]
	floor.Drawing.Walls = []store.Wall{{X1: 0, Y1: 5, X2: 20, Y2: 5, Material: "drywall"}}
	c = Coverages(Input{Floors: []store.Floor{floor}, State: st})[0]
	for _, f := range c.Fits {
		if f.Basis != "default" || f.Exponent != DefaultExponentWithWalls {
			t.Errorf("default fit = %+v", f)
		}
	}
	if got := Signal(-20, 2, 10, 4); got != -44 {
		t.Errorf("Signal = %g", got)
	}
}
