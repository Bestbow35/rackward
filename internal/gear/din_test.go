package gear

import (
	"context"
	"slices"
	"testing"

	files "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
)

func reported(names []string) []model.Interface {
	out := []model.Interface{}
	for i, n := range names {
		out = append(out, model.Interface{Name: n, Kind: model.IfEthernet, PortIndex: i + 1})
	}
	return out
}

// The industrial switches and the FortiSwitches beside them are found by what they report, and every port is in the socket
// with its number, though the device lists its ports in another order than the front has them (decision 0195).
func TestIndustrialPorts(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	r, err := faceplate.New(faceplate.Options{Gear: l})
	if err != nil {
		t.Fatal(err)
	}
	fortinet := ports(1, 30, "port%d")
	for _, x := range []struct {
		vendor, model, gear string
		live                []string
		at                  map[string]string // port → "type label"
		extra               []string
	}{
		{"Fortinet", "FSW_124G", "fortinet-fs-124g", fortinet, map[string]string{"port1": "rj45 1", "port24": "rj45 24", "port30": "sfp+ 30"}, nil},
		{"Fortinet", "FSW_124G-F", "fortinet-fs-124g-fpoe", fortinet, map[string]string{"port1": "rj45 1", "port24": "rj45 24", "port25": "sfp+ 25"}, nil},
		{"Fortinet", "FSR_112F_P", "fortinet-fsr-112f-poe", append(ports(1, 12, "port%d"), "mgmt"),
			map[string]string{"port1": "rj45 1", "port8": "rj45 8", "port9": "sfp 9", "port12": "sfp 12", "mgmt": "rj45 MGMT"}, nil},
		// Without a module chosen, the ports of the one that is there are listed beside the drawing.
		{"Rockwell Automation", "1783-MMS10AR", "rockwell-automation-1783-mms10ar", append(ports(1, 10, "Gi1/%d"), "Gi2/1"),
			map[string]string{"Gi1/1": "sfp 1", "Gi1/2": "sfp 2", "Gi1/3": "rj45 3", "Gi1/10": "rj45 10"}, []string{"Gi2/1"}},
		{"Rockwell Automation", "1783-BMS20CGN", "rockwell-automation-1783-bms20cgn", append(ports(1, 18, "Fa1/%d"), "Gi1/1", "Gi1/2"),
			map[string]string{"Fa1/1": "rj45 1", "Fa1/16": "rj45 16", "Fa1/17": "sfp 17", "Fa1/18": "sfp 18", "Gi1/1": "rj45 1", "Gi1/2": "rj45 2"}, nil},
		{"Rockwell Automation", "1783-MMS10", "rockwell-automation-1783-mms10", append(ports(1, 10, "Gi1/%d"), "Gi2/8"),
			map[string]string{"Gi1/2": "sfp 2", "Gi1/3": "rj45 3"}, []string{"Gi2/8"}},
		{"Rockwell Automation", "1783-LMS8", "rockwell-automation-1783-lms8", ports(1, 8, "Fa1/%d"), map[string]string{"Fa1/1": "rj45 1", "Fa1/8": "rj45 8"}, nil},
		{"Rockwell Automation", "1783-CMS6B", "rockwell-automation-1783-cms6b", append(ports(1, 2, "Gi1/%d"), ports(3, 6, "Fa1/%d")...),
			map[string]string{"Gi1/1": "sfp 1", "Gi1/2": "sfp 2", "Fa1/3": "rj45 3", "Fa1/6": "rj45 6"}, nil},
		{"Rockwell Automation", "1783-CMS10DN", "rockwell-automation-1783-cms10dn", ports(1, 10, "Gi1/%d"), map[string]string{"Gi1/1": "rj45 1", "Gi1/3": "rj45 3", "Gi1/10": "rj45 10"}, nil},
		{"Rockwell Automation", "1783-CMS20DN", "rockwell-automation-1783-cms20dn", ports(1, 20, "Gi1/%d"), map[string]string{"Gi1/2": "rj45 2", "Gi1/11": "rj45 11", "Gi1/20": "rj45 20"}, nil},
		{"Rockwell Automation", "1783-HMS4SG8EG4CGN", "rockwell-automation-1783-hms4sg8eg4cgn", ports(1, 16, "Gi1/%d"),
			map[string]string{"Gi1/1": "rj45 1", "Gi1/4": "rj45 4", "Gi1/5": "sfp 5", "Gi1/8": "sfp 8", "Gi1/9": "rj45 9", "Gi1/16": "rj45 16"}, nil},
	} {
		t.Run(x.model, func(t *testing.T) {
			fp := r.Resolve(context.Background(), faceplate.Device{ID: "d", Vendor: x.vendor, Model: x.model}, reported(x.live), false)
			if fp.Source != faceplate.SourceGear || fp.Gear != x.gear || fp.Approximate || !slices.Equal(fp.Extra, append([]string{}, x.extra...)) {
				t.Fatalf("source %q gear %q approximate %v extra %v", fp.Source, fp.Gear, fp.Approximate, fp.Extra)
			}
			got := map[string]string{}
			for _, b := range fp.Groups {
				for _, s := range b.Ports {
					got[s.Interface] = s.Kind + " " + s.Label
				}
			}
			for name, want := range x.at {
				if got[name] != want {
					t.Errorf("%s in socket %q, want %q", name, got[name], want)
				}
			}
		})
	}
}

// With its module fitted, the module's ports go in it by name; its sockets keep the slot in their keys.
func TestStratixModule(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	for part, want := range map[string][2]string{"rockwell-1783-mmx8s": {"sfp", "exp.s8"}, "rockwell-1783-mmx6t2s": {"sfp", "exp.s2"}, "rockwell-1783-mmx8t": {"rj45", "exp.p8"}, "rockwell-1783-mmx8e": {"rj45", "exp.p8"}} {
		all := l.Place(l.Gear["rockwell-automation-1783-mms10ar"], map[string]string{"exp": part}).All()
		if last := all[len(all)-1]; last.Type != want[0] || last.Key != want[1] || last.Row != 7 || last.Col != 0 {
			t.Errorf("%s: the last socket is %+v", part, last)
		}
		plate := l.ByID("rockwell-automation-1783-mms10ar", map[string]string{"exp": part})
		if n := plate.Layout.PortCount(); n != 18 {
			t.Errorf("%s: %d ports", part, n)
		}
	}
}

// A switch on a DIN rail counts up from the bottom, and its second block sits under the first.
func TestBottomUp(t *testing.T) {
	c := &counter{keys: map[string]int{}, numbers: map[string]int{}}
	got := map[string][2]int{}
	for _, p := range (Group{Type: "rj45", Count: 8, Rows: 4, Order: "bottom-up"}).place(c).Ports {
		got[p.Label] = [2]int{p.Row, p.Col}
	}
	for label, want := range map[string][2]int{"1": {3, 0}, "2": {3, 1}, "7": {0, 0}, "8": {0, 1}} {
		if got[label] != want {
			t.Errorf("port %s at %v, want %v", label, got[label], want)
		}
	}
}

// A panel that forgets a socket, has one twice or draws outside its plate isn't loaded.
func TestPanelCheck(t *testing.T) {
	ports := []Port{{Key: "p1"}, {Key: "p2"}, {Key: "s1"}}
	mm := []float64{50, 100, 120}
	good := func() *Panel {
		return &Panel{Color: "#b2b2a8", Sockets: []PanelSockets{
			{Of: []string{"p1-p2"}, At: []float64{10, 10}, Size: []float64{14, 28}, Turn: "left", Num: [][]float64{{5, 15}, {5, 30}}},
			{Of: []string{"s1"}, At: []float64{10, 50}, Size: []float64{10, 14}},
		}, Marks: []Mark{{Draw: "text", At: []float64{25, 5}, Text: "X"}, {Draw: "line", Path: "M1 2 H8"}}}
	}
	p := good()
	if err := p.check(mm, ports); err != nil || !slices.Equal(p.Sockets[0].Of, []string{"p1", "p2"}) {
		t.Fatalf("%v, of %v", err, p.Sockets[0].Of)
	}
	for name, change := range map[string]func(*Panel){
		"missing":      func(p *Panel) { p.Sockets = p.Sockets[:1] },
		"twice":        func(p *Panel) { p.Sockets[1].Of = []string{"s1", "p1"} },
		"unknown":      func(p *Panel) { p.Sockets[1].Of = []string{"s2"} },
		"outside":      func(p *Panel) { p.Sockets[0].At = []float64{40, 10} },
		"numbers":      func(p *Panel) { p.Sockets[0].Num = p.Sockets[0].Num[:1] },
		"turn":         func(p *Panel) { p.Sockets[0].Turn = "around" },
		"color":        func(p *Panel) { p.Color = "grey" },
		"mark":         func(p *Panel) { p.Marks[0].Draw = "logo" },
		"mark outside": func(p *Panel) { p.Marks[0].At = []float64{25, 500} },
		"no text":      func(p *Panel) { p.Marks[0].Text = "" },
		"path":         func(p *Panel) { p.Marks[1].Path = "M1 2 url(x)" },
	} {
		p := good()
		change(p)
		if p.check(mm, ports) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if good().check(nil, ports) == nil {
		t.Error("without mm: accepted")
	}
}

// Every DIN model and every module of the Stratix 5800 that was measured has its drawn front.
func TestPanels(t *testing.T) {
	l, err := Load(files.FS)
	if err != nil {
		t.Fatal(err)
	}
	for id, g := range l.Gear {
		if g.Mount == "din" && g.Panel == nil {
			t.Errorf("%s has no panel", id)
		}
	}
	for _, id := range []string{"mmx8t", "mmx8e", "mmx8s", "mmx14t2s"} {
		if p := l.Parts["rockwell-1783-"+id]; p.Panel == nil || p.Panel.Left == 0 {
			t.Errorf("%s has no plate beside the switch", id)
		}
	}
	// The map asks for the library only when a device has one.
	if p := l.ByID("rockwell-automation-1783-mms10ar", nil); p == nil || !p.Drawn {
		t.Errorf("the 1783-MMS10AR isn't drawn: %+v", p)
	}
	if p := l.ByID("fortinet-fs-124g", nil); p == nil || p.Drawn {
		t.Errorf("the FortiSwitch 124G has no panel to draw: %+v", p)
	}
}
