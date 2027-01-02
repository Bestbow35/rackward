package api

import (
	"context"
	"encoding/csv"
	"slices"
	"strings"
	"testing"

	gearfiles "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/gear"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/portmap"
	"github.com/Bestbow35/rackward/internal/store"
)

// pmData is a store holding just what the port map reads.
type pmData struct {
	Data
	RackData
	st     *diff.State
	racks  []store.Rack
	rooms  []store.HomeRoom
	cables []store.RackCable
}

func (d pmData) LoadState(context.Context) (*diff.State, error)        { return d.st, nil }
func (d pmData) Racks(context.Context) ([]store.Rack, error)           { return d.racks, nil }
func (d pmData) Rooms(context.Context) ([]store.HomeRoom, error)       { return d.rooms, nil }
func (d pmData) RackCables(context.Context) ([]store.RackCable, error) { return d.cables, nil }

func portMapLab() pmData {
	dev := func(id string, kind model.DeviceKind) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: id, Kind: kind}, Present: true}
	}
	port := func(dev, name string, index int, kind model.InterfaceKind, up bool, bond string) model.Interface {
		return model.Interface{DeviceID: dev, Name: name, PortIndex: index, Kind: kind, OperUp: up, SpeedMbps: 1000, BondParent: bond}
	}
	link := func(id, a, ai, b, bi string, src model.LinkSource) diff.Link {
		return diff.Link{ID: id, Status: diff.LinkUp, Link: model.Link{Source: src,
			A: model.Endpoint{DeviceID: a, Interface: ai}, B: model.Endpoint{DeviceID: b, Interface: bi}}}
	}
	st := &diff.State{
		Devices: []diff.Device{dev("sw", model.KindSwitch), dev("ap", model.KindAP), dev("nas", model.KindNAS),
			dev("pc", model.KindClient), dev("router", model.KindRouter)},
		Interfaces: []model.Interface{
			port("sw", "p1", 1, model.IfRJ45, true, ""), port("sw", "p2", 2, model.IfRJ45, true, ""),
			port("sw", "p3", 3, model.IfRJ45, true, "lag"), port("sw", "p4", 4, model.IfRJ45, true, "lag"),
			port("sw", "p5", 5, model.IfRJ45, true, ""), port("sw", "p10", 10, model.IfRJ45, false, ""),
			port("sw", "lag", 0, model.IfBond, true, ""),
			port("ap", "eth0", 1, model.IfRJ45, true, ""), port("router", "lan", 1, model.IfRJ45, true, ""),
			port("nas", "eth0", 1, model.IfEthernet, true, "bond0"), port("nas", "eth1", 2, model.IfEthernet, true, "bond0"),
			port("nas", "bond0", 0, model.IfBond, true, ""),
		},
		Links: []diff.Link{
			link("l-ap", "sw", "p1", "ap", "eth0", model.LinkLLDP),    // runs through the patch panel
			link("l-up", "router", "lan", "sw", "p2", model.LinkLLDP), // drawn as a cord between the same ports
			link("l-n1", "sw", "p3", "nas", "bond0", model.LinkLACP),
			link("l-n2", "sw", "p4", "nas", "bond0", model.LinkLACP),
			link("l-bond", "sw", "lag", "nas", "bond0", model.LinkLACP), // the bond itself: not a cable
			link("l-pc", "sw", "p5", "pc", "", model.LinkFDB),
		},
	}
	return pmData{st: st,
		racks: []store.Rack{{ID: 1, Name: "r1", Units: 12, Items: []store.RackItem{
			{ID: 1, RackID: 1, Kind: "switch", DeviceID: "sw", Position: 5},
			{ID: 2, RackID: 1, Kind: "patch", Label: "=panel", Ports: 4, Position: 6},
			{ID: 3, RackID: 1, Kind: "router", DeviceID: "router", Position: 7},
		}}},
		cables: []store.RackCable{
			{ID: 1, AItem: 1, APort: "p1", BItem: 2, BPort: "1", Color: "blue", Media: "copper"},
			{ID: 2, AItem: 2, APort: "r1", Exit: "hall jack", Color: "white"},
			{ID: 3, AItem: 1, APort: "p2", BItem: 3, BPort: "lan", Color: "red", Label: "uplink"},
		},
	}
}

// Each wire is counted once, wherever it's known from, and a connection that
// runs over drawn cords isn't another wire (decision 0044).
func TestBuildPortMap(t *testing.T) {
	s := &server{data: portMapLab()}
	m, err := s.buildPortMap(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	var cables []string
	for _, c := range m.Cables {
		cables = append(cables, c.Ref+" "+c.A.Text()+" - "+c.B.Text()+" ("+c.Found+")")
	}
	want := []string{
		"C1 router · lan - sw · p2 (LLDP)", // the drawn cord, merged with the link
		"C2 sw · p1 - =panel · 1 front (drawn in a rack)",
		"C3 sw · p3 - nas (LACP)",
		"C4 sw · p4 - nas (LACP)",
		"C5 sw · p5 - pc (MAC table)",
		"C6 =panel · 1 back - hall jack (drawn in a rack)",
	}
	if !slices.Equal(cables, want) {
		t.Errorf("cables:\n%s\nwant:\n%s", strings.Join(cables, "\n"), strings.Join(want, "\n"))
	}
	if c := m.Cables[0]; c.Color != "red" || c.Label != "uplink" || c.Status != "up" || c.SpeedMbps != 1000 {
		t.Errorf("merged cable: %+v", c)
	}
	if len(m.Runs) != 1 || !slices.Equal(m.Runs[0].Over, []string{"C2", "C6"}) || m.Runs[0].B.Text() != "ap · eth0" {
		t.Fatalf("runs: %+v", m.Runs)
	}
	if m.Cables[1].Status != "up" || m.Cables[1].SpeedMbps != 1000 {
		t.Errorf("a cord takes the state of what it carries: %+v", m.Cables[1])
	}

	byName := map[string]portmap.Device{}
	for _, d := range m.Devices {
		byName[d.Name] = d
	}
	sw := byName["sw"]
	var names []string
	for _, p := range sw.Ports {
		names = append(names, p.Name)
	}
	if !slices.Equal(names, []string{"p1", "p2", "p3", "p4", "p5", "p10"}) {
		t.Errorf("switch ports (bonds aren't ports): %v", names)
	}
	if p := sw.Ports[0]; len(p.Cables) != 1 || p.Cables[0].Ref != "C2" || len(p.Connected) != 1 || p.Connected[0].To.Text() != "ap · eth0" {
		t.Errorf("p1: %+v", p)
	}
	used, unknown, free := sw.Counts()
	if used != 5 || unknown != 0 || free != 1 {
		t.Errorf("switch counts: %d %d %d", used, unknown, free)
	}
	nas := byName["nas"]
	if used, _, _ := nas.Counts(); used != 2 || len(nas.Unplaced) != 0 {
		t.Errorf("nas: %d used, unplaced %+v", used, nas.Unplaced)
	}
	if n := nas.Ports[0].Notes; len(n) != 1 || !strings.Contains(n[0], "sw · p3, sw · p4") {
		t.Errorf("bond note: %v", n)
	}
	if p := byName["=panel"]; !p.Panel || len(p.Ports) != 8 {
		t.Errorf("panel: %+v", p)
	}
	sum := m.Summarize()
	if sum.Cables != 6 || sum.Runs != 1 || sum.Leaving != 1 || sum.LAGs != 1 || sum.Panels != 1 {
		t.Errorf("summary: %+v", sum)
	}

	// One device: the same cable numbers, only what touches it.
	one, err := s.buildPortMap(context.Background(), "ap")
	if err != nil {
		t.Fatal(err)
	}
	var refs []string
	for _, c := range one.Cables {
		refs = append(refs, c.Ref)
	}
	if one.Device != "ap" || len(one.Devices) != 1 || !slices.Equal(refs, []string{"C2", "C6"}) {
		t.Errorf("one device: %q %d devices, cables %v", one.Device, len(one.Devices), refs)
	}

	raw, err := portmap.PortsCSV(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(raw), "\ufeff") {
		t.Error("no byte order mark: Excel would misread the file")
	}
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(raw), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		for _, v := range r {
			if strings.HasPrefix(v, "=") {
				t.Errorf("a cell a spreadsheet would run: %q", v)
			}
		}
	}
	if b, err := portmap.PDF(m); err != nil || !strings.HasPrefix(string(b), "%PDF-") {
		t.Errorf("pdf: %v", err)
	}
	if b, err := portmap.PDF(&portmap.Map{}); err != nil || len(b) == 0 {
		t.Errorf("empty pdf: %v", err)
	}
}

func TestPanelIDInExports(t *testing.T) {
	d := portMapLab()
	// Two identical panels. Cable C6 runs to the hall, C7 to the office.
	// Choosing B for the first panel must not reorder those references.
	d.racks[0].Items[1].PanelID = "B"
	d.racks[0].Items[1].Ports = 24
	d.racks[0].Items = append(d.racks[0].Items, store.RackItem{
		ID: 4, RackID: 1, Kind: "patch", Label: "=panel", PanelID: "A", Ports: 24, Position: 8,
	})
	d.cables = append(d.cables, store.RackCable{ID: 4, AItem: 4, APort: "r1", Exit: "office jack"})
	s := &server{data: d}
	m, err := s.buildPortMap(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Runs) != 1 || !slices.Equal(m.Runs[0].Over, []string{"C2", "C6"}) {
		t.Errorf("run through panel B: %+v", m.Runs)
	}
	ports, err := portmap.PortsCSV(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{",A1 front,", ",B1 back,", ",A24 back,", ",B24 front,"} {
		if !strings.Contains(string(ports), want) {
			t.Errorf("missing port %q", want)
		}
	}
	cables, err := portmap.CablesCSV(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"B1 front", "B1 back", "A1 back"} {
		if !strings.Contains(string(cables), want) {
			t.Errorf("missing %q in %s", want, cables)
		}
	}
	src, err := s.labelSource(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if src.cables["rack:1"].B.Port != "front B1" || src.cables["rack:2"].A.Port != "back B1" || src.cables["rack:4"].A.Port != "back A1" {
		t.Errorf("cable labels: %+v", src.cables)
	}
}

func TestPortMapEndpoint(t *testing.T) {
	st, state := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	for format, kind := range map[string]string{"pdf": "application/pdf", "csv": "text/csv", "cables": "text/csv", "": "application/pdf"} {
		resp, body := do(t, nil, "GET", srv.URL+"/api/portmap?format="+format, "")
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), kind) || len(body) == 0 ||
			!strings.Contains(resp.Header.Get("Content-Disposition"), "attachment; filename=\"rackward-port-map-") {
			t.Errorf("%q: %d %v", format, resp.StatusCode, resp.Header)
		}
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/portmap?device="+state.Devices[0].ID, ""); resp.StatusCode != 200 {
		t.Errorf("one device: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/portmap?device=nope", ""); resp.StatusCode != 404 {
		t.Errorf("unknown device: %d", resp.StatusCode)
	}
	if resp, _ := do(t, nil, "GET", srv.URL+"/api/portmap?format=xlsx", ""); resp.StatusCode != 400 {
		t.Errorf("unknown format: %d", resp.StatusCode)
	}
	locked := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, Accounts: &memAccounts{}}})
	if resp, _ := do(t, nil, "GET", locked.URL+"/api/portmap", ""); resp.StatusCode != 401 {
		t.Errorf("signed out: %d", resp.StatusCode)
	}
}

func TestNaturalCompare(t *testing.T) {
	got := []string{"eth10", "eth2", "Port 1", "eth1", "r12", "r2"}
	slices.SortFunc(got, naturalCompare)
	if !slices.Equal(got, []string{"Port 1", "eth1", "eth2", "eth10", "r2", "r12"}) {
		t.Errorf("%v", got)
	}
}

// An exact model's ports are named as printed, and all its network ports are
// listed, with or without a cable; labels say the same (decision 0119).
func TestPortMapGear(t *testing.T) {
	lib, err := gear.Load(gearfiles.FS)
	if err != nil {
		t.Fatal(err)
	}
	d := portMapLab()
	d.racks[0].Items = append(d.racks[0].Items,
		store.RackItem{ID: 4, RackID: 1, Kind: "server", Label: "srv", Gear: "dell-r730", Parts: map[string]string{"pcie1": "intel-x520-da2"}, Position: 1, Height: 2},
		store.RackItem{ID: 5, RackID: 1, Kind: "pdu", Label: "strip", Gear: "tripp-lite-rs-1215-ra", Position: 8})
	d.cables = append(d.cables,
		store.RackCable{ID: 4, AItem: 4, APort: "pcie1.s1", BItem: 2, BPort: "2"},
		store.RackCable{ID: 5, AItem: 5, APort: "o3", BItem: 4, BPort: "psu1.in1"})
	s := &server{data: d, gear: lib}
	m, err := s.buildPortMap(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	var cables []string
	for _, c := range m.Cables {
		cables = append(cables, c.A.Text()+" - "+c.B.Text())
	}
	all := strings.Join(cables, "\n")
	for _, want := range []string{"srv · PCIe slot 1: Port 1", "strip · Outlet 3", "srv · Power supply 1: AC"} {
		if !strings.Contains(all, want) {
			t.Errorf("no cable end %q in:\n%s", want, all)
		}
	}
	for _, x := range m.Devices {
		if x.Name != "srv" {
			continue
		}
		var names []string
		for _, p := range x.Ports {
			names = append(names, p.Name)
		}
		if len(names) != 8 || !slices.Contains(names, "iDRAC") || !slices.Contains(names, "PCIe slot 1: Port 2") || x.Ports[len(x.Ports)-1].Name != "Power supply 1: AC" {
			t.Errorf("the server's ports: %q", names) // iDRAC, 4 of the daughter card, 2 of the card, and the cabled power supply
		}
	}
	src := &labelSource{cables: map[string]LabelCable{}, devices: map[string]LabelDevice{}}
	if err := s.rackLabelCables(context.Background(), src, newIndex(d.st), map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if c := src.cables["rack:5"]; c.A.Port != "Outlet 3" || c.B.Port != "Power supply 1: AC" {
		t.Errorf("label: %+v", c)
	}
}
