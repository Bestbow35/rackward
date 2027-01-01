package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestSaveManualModule(t *testing.T) {
	ctx, s := context.Background(), open(t)
	id, err := s.AddManualDevice(ctx, ManualDevice{Name: "Switch", Kind: model.KindSwitch, Ports: 1})
	must(t, err)
	peer, err := s.AddManualDevice(ctx, ManualDevice{Name: "Peer"})
	must(t, err)
	_, err = s.AddManualLink(ctx, ManualLinkEnd{DeviceID: id, Interface: "Port1"}, ManualLinkEnd{DeviceID: peer})
	must(t, err)
	base := faceplate.Override{DeviceID: id, Model: "switch"}
	fitted := base
	fitted.Parts = map[string]string{"exp": "fiber"}
	fitted.Layout = &faceplate.Layout{Model: "custom", Groups: []faceplate.Group{{Type: "rj45", Count: 1}, {Type: "sfp", Count: 1}}}
	kinds := []model.InterfaceKind{model.IfRJ45, model.IfSFP}
	must(t, s.SaveManualModule(ctx, fitted, kinds, nil))
	check := func(want []model.InterfaceKind, module bool) {
		t.Helper()
		st, err := s.LoadState(ctx)
		must(t, err)
		got := make([]model.InterfaceKind, len(want))
		for _, x := range st.Interfaces {
			if x.DeviceID == id {
				if x.PortIndex < 1 || x.PortIndex > len(got) || x.Name != portName(x.PortIndex) {
					t.Fatalf("unexpected port: %+v", x)
				}
				got[x.PortIndex-1] = x.Kind
			}
		}
		o, err := s.FaceplateOverride(ctx, id)
		must(t, err)
		if !slices.Equal(got, want) || o == nil || (o.Parts["exp"] == "fiber") != module || (o.Layout != nil) != module {
			t.Fatalf("ports %v, faceplate %+v", got, o)
		}
	}
	check(kinds, true)
	// Writing the override fails after the port changes. Both must roll back.
	bad := base
	bad.Parts = map[string]string{"exp": "bad id"}
	if err := s.SaveManualModule(ctx, bad, kinds[:1], nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid part: %v", err)
	}
	check(kinds, true)
	link, err := s.AddManualLink(ctx, ManualLinkEnd{DeviceID: peer}, ManualLinkEnd{DeviceID: id, Interface: "Port2"})
	must(t, err)
	for _, next := range [][]model.InterfaceKind{kinds[:1], {model.IfRJ45, model.IfRJ45}} {
		if err := s.SaveManualModule(ctx, base, next, nil); !errors.Is(err, ErrConflict) {
			t.Errorf("changing wired Port2 to %v: %v", next, err)
		}
		check(kinds, true)
	}
	must(t, s.DeleteManualLink(ctx, link))
	must(t, s.SaveManualModule(ctx, base, kinds[:1], nil))
	check(kinds[:1], false)
	if got := linkSet(t, s); !slices.Equal(got, []string{"Switch:Port1-Peer: manual"}) {
		t.Errorf("chassis cable: %v", got)
	}
}

func TestManualModulePhysicalCables(t *testing.T) {
	ctx, s := context.Background(), open(t)
	id, err := s.AddManualDevice(ctx, ManualDevice{Name: "Switch", Kind: model.KindSwitch, Ports: 2})
	must(t, err)
	rack, err := s.AddRack(ctx, "Rack", 4, 19)
	must(t, err)
	item, err := s.AddRackItem(ctx, RackItem{RackID: rack, DeviceID: id, Kind: "switch", Position: 1, Height: 1})
	must(t, err)
	o := faceplate.Override{DeviceID: id, Model: "switch"}
	base := []model.InterfaceKind{model.IfRJ45}
	blocked := func(port string) {
		t.Helper()
		if err := s.SaveManualModule(ctx, o, base, nil); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), port) {
			t.Errorf("removing wired %s: %v", port, err)
		}
	}
	for _, port := range []string{"Port2", "exp.p1"} {
		cable, err := s.AddRackCable(ctx, RackCable{AItem: item, APort: port, Exit: "Office"})
		must(t, err)
		blocked(port)
		must(t, s.SaveManualModule(ctx, o, []model.InterfaceKind{model.IfRJ45, model.IfRJ45}, map[string]bool{"exp.p1": true}))
		must(t, s.DeleteRackCable(ctx, cable))
	}
	floor, err := s.AddFloor(ctx, "Floor", 6, 8)
	must(t, err)
	jack, err := s.AddFloorItem(ctx, FloorItem{FloorID: floor, Kind: "jack", Label: "Outlet", Ports: 1})
	must(t, err)
	must(t, s.SetJackPort(ctx, jack, 1, JackWire{DeviceID: id, Iface: "Port2"}))
	blocked("Port2")
}

// A tiny lab: a switch whose Port17 MAC table holds two clients and nothing
// else (a dumb switch nobody sees), Port18 one client.
func dumbLab() []*collector.Snapshot {
	sw := collector.NewSnapshot("sw", "swos")
	sw.Devices = append(sw.Devices, model.Device{Key: "s", Kind: model.KindSwitch, Name: "sw-core",
		Serial: "SN-1", MACs: []string{"02:00:00:00:00:01"}, Status: model.StatusUp, Source: "swos"})
	for _, p := range []string{"Port17", "Port18"} {
		sw.Interfaces = append(sw.Interfaces, model.Interface{DeviceKey: "s", Name: p, Kind: model.IfRJ45, OperUp: true, Source: "swos"})
	}
	for p, macs := range map[string][]string{"Port17": {"02:00:00:00:00:43", "02:00:00:00:00:44"}, "Port18": {"02:00:00:00:00:45"}} {
		for _, m := range macs {
			sw.FDB = append(sw.FDB, model.FDBEntry{DeviceKey: "s", Port: p, MAC: m, Source: "swos"})
		}
	}
	ctl := collector.NewSnapshot("ctl", "unifi")
	for i, n := range []string{"c3", "c4", "c5"} {
		ctl.Devices = append(ctl.Devices, model.Device{Key: n, Kind: model.KindServer, Name: n, Observed: true,
			MACs: []string{"02:00:00:00:00:4" + string(rune('3'+i))}, Source: "unifi"})
	}
	return []*collector.Snapshot{sw, ctl}
}

func cycle(t *testing.T, s *Store, snaps []*collector.Snapshot, now time.Time) []model.Event {
	t.Helper()
	ctx := context.Background()
	prev, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res := correlate.CorrelateWith(snaps, diff.ManualInput(prev))
	next, evs := diff.Diff(prev, res, diff.Options{Now: now, GoneAfter: 2})
	out, err := s.SaveCycle(ctx, next, evs, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func linkSet(t *testing.T, s *Store) []string {
	t.Helper()
	st, err := s.LoadState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	name := map[string]string{}
	for _, d := range st.Devices {
		name[d.ID] = d.Name
	}
	var out []string
	for _, l := range st.Links {
		if l.Status != diff.LinkUp {
			continue
		}
		out = append(out, name[l.A.DeviceID]+":"+l.A.Interface+"-"+name[l.B.DeviceID]+":"+l.B.Interface+" "+string(l.Source))
	}
	slices.Sort(out)
	return out
}

// Suggestion → accept → the dumb switch, its cable and the devices behind it,
// all in the store; a cycle never removes or rewrites manual rows.
func TestSuggestionAcceptRoundTrip(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	t0 := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	cycle(t, s, dumbLab(), t0)
	cycle(t, s, dumbLab(), t0.Add(time.Minute))
	sg, err := s.Suggestions(ctx, false)
	if err != nil || len(sg) != 1 || sg[0].Port != "Port17" || len(sg[0].Devices) != 2 {
		t.Fatalf("suggestions: %+v %v", sg, err)
	}
	if _, err := s.AcceptSuggestion(ctx, "sug_nope", ManualDevice{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown suggestion: %v", err)
	}
	dumb, err := s.AcceptSuggestion(ctx, sg[0].ID, ManualDevice{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptSuggestion(ctx, sg[0].ID, ManualDevice{}); !errors.Is(err, ErrConflict) {
		t.Errorf("accepting twice: %v", err)
	}
	evs := cycle(t, s, dumbLab(), t0.Add(2*time.Minute))
	cycle(t, s, dumbLab(), t0.Add(3*time.Minute))
	got := linkSet(t, s)
	want := []string{
		"Unmanaged switch (sw-core Port17):-c3: fdb", "Unmanaged switch (sw-core Port17):-c4: fdb",
		"sw-core:Port17-Unmanaged switch (sw-core Port17): manual", "sw-core:Port18-c5: fdb",
	}
	if !slices.Equal(got, want) {
		t.Errorf("links:\n got %q\nwant %q\nevents %+v", got, want, evs)
	}
	if open, _ := s.Suggestions(ctx, false); len(open) != 0 {
		t.Errorf("accepted suggestion still open: %+v", open)
	}
	all, _ := s.Suggestions(ctx, true)
	if len(all) != 1 || all[0].State != SuggestionAccepted || all[0].UnmanagedID != dumb || all[0].Present {
		t.Errorf("stored suggestion: %+v", all)
	}
	st, _ := s.LoadState(ctx)
	for _, d := range st.Devices {
		if d.ID == dumb && (d.Source != model.SourceManual || d.Kind != model.KindUnmanaged || !d.Present) {
			t.Errorf("manual device after cycles: %+v", d)
		}
	}
	// Removing it takes its cable and the inferred links with it; the port is suggested again.
	if err := s.DeleteManualDevice(ctx, dumb); err != nil {
		t.Fatal(err)
	}
	cycle(t, s, dumbLab(), t0.Add(4*time.Minute))
	if got := linkSet(t, s); !slices.Equal(got, []string{"sw-core:Port18-c5: fdb"}) {
		t.Errorf("after removal: %q", got)
	}
	// It was accepted, not dismissed: a new cycle may suggest it again only once the row is gone.
	evs, _ = s.Events(ctx, EventQuery{Kinds: []string{"device_added", "device_removed", "link_added"}})
	if len(evs) != 3 {
		t.Errorf("manual events: %+v", evs)
	}
}

// Dismissed stays dismissed across cycles; restore brings it back.
func TestSuggestionDismiss(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	t0 := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	cycle(t, s, dumbLab(), t0)
	sg, _ := s.Suggestions(ctx, false)
	if len(sg) != 1 {
		t.Fatalf("suggestions: %+v", sg)
	}
	if err := s.DismissSuggestion(ctx, sg[0].ID, false); err != nil {
		t.Fatal(err)
	}
	cycle(t, s, dumbLab(), t0.Add(time.Minute))
	if open, _ := s.Suggestions(ctx, false); len(open) != 0 {
		t.Errorf("dismissed suggestion back: %+v", open)
	}
	if err := s.DismissSuggestion(ctx, sg[0].ID, false); !errors.Is(err, ErrConflict) {
		t.Errorf("dismissing twice: %v", err)
	}
	if err := s.DismissSuggestion(ctx, sg[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if open, _ := s.Suggestions(ctx, false); len(open) != 1 {
		t.Errorf("restored suggestion: %+v", open)
	}
}

// A dumb switch added by hand with ports, cabled by hand; a discovered link
// on the same port gives way without a link_down; edits and limits.
func TestManualDeviceAndLink(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	t0 := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	cycle(t, s, dumbLab(), t0)
	cycle(t, s, dumbLab(), t0.Add(time.Minute))
	if got := linkSet(t, s); !slices.Equal(got, []string{"sw-core:Port18-c5: fdb"}) {
		t.Fatalf("baseline: %q", got)
	}
	for _, bad := range []ManualDevice{{}, {Name: "x", Kind: "toaster"}, {Name: "x", Ports: 500}, {Name: "x", MgmtIP: "nope"}} {
		if _, err := s.AddManualDevice(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	dumb, err := s.AddManualDevice(ctx, ManualDevice{Name: "desk switch", Ports: 5})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := s.LoadState(ctx)
	var swID string
	for _, d := range st.Devices {
		if d.Name == "sw-core" {
			swID = d.ID
		}
	}
	if _, err := s.AddManualLink(ctx, ManualLinkEnd{DeviceID: swID, Interface: "Port99"}, ManualLinkEnd{DeviceID: dumb}); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown port: %v", err)
	}
	if _, err := s.AddManualLink(ctx, ManualLinkEnd{DeviceID: dumb}, ManualLinkEnd{DeviceID: dumb, Interface: "Port1"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("same device: %v", err)
	}
	if _, err := s.AddManualLink(ctx, ManualLinkEnd{DeviceID: swID, Interface: "Port18"}, ManualLinkEnd{DeviceID: dumb, Interface: "Port5"}, -1); !errors.Is(err, ErrInvalid) {
		t.Errorf("negative speed_mbps: %v", err)
	}
	lid, err := s.AddManualLink(ctx, ManualLinkEnd{DeviceID: swID, Interface: "Port18"}, ManualLinkEnd{DeviceID: dumb, Interface: "Port5"}, 40000)
	if err != nil {
		t.Fatal(err)
	}
	if stSpeed, err := s.LoadState(ctx); err != nil {
		t.Fatal(err)
	} else {
		var gotSpeed int
		for _, l := range stSpeed.Links {
			if l.ID == lid {
				gotSpeed = l.SpeedMbps
			}
		}
		if gotSpeed != 40000 {
			t.Errorf("manual link speed_mbps = %d, want 40000", gotSpeed)
		}
	}
	if _, err := s.AddManualLink(ctx, ManualLinkEnd{DeviceID: swID, Interface: "Port18"}, ManualLinkEnd{DeviceID: dumb, Interface: "Port1"}); !errors.Is(err, ErrConflict) {
		t.Errorf("second cable on a port: %v", err)
	}
	var evs []model.Event
	for i := 2; i < 6; i++ {
		evs = append(evs, cycle(t, s, dumbLab(), t0.Add(time.Duration(i)*time.Minute))...)
	}
	for _, e := range evs {
		if e.Kind == model.EventLinkDown {
			t.Errorf("a link replaced by hand must not go down: %+v", e)
		}
	}
	want := []string{"desk switch:-c5: fdb", "sw-core:Port18-desk switch:Port5 manual"}
	if got := linkSet(t, s); !slices.Equal(got, want) {
		t.Errorf("links:\n got %q\nwant %q", got, want)
	}
	if err := s.UpdateManualDevice(ctx, dumb, ManualDevice{Name: "desk switch", Ports: 4}); !errors.Is(err, ErrConflict) {
		t.Errorf("dropping a cabled port: %v", err)
	}
	if err := s.UpdateManualDevice(ctx, dumb, ManualDevice{Name: "office switch", Vendor: "TP-Link", Ports: 8}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateManualDevice(ctx, swID, ManualDevice{Name: "x"}); !errors.Is(err, ErrNotManual) {
		t.Errorf("editing a discovered device: %v", err)
	}
	if err := s.SaveManualModule(ctx, faceplate.Override{DeviceID: swID, Model: "switch"}, []model.InterfaceKind{model.IfSFP}, nil); !errors.Is(err, ErrNotManual) {
		t.Errorf("adding manual ports to a discovered device: %v", err)
	}
	cycle(t, s, dumbLab(), t0.Add(7*time.Minute))
	st, _ = s.LoadState(ctx)
	ports := 0
	for _, i := range st.Interfaces {
		if i.DeviceID == dumb {
			ports++
		}
	}
	for _, d := range st.Devices {
		if d.ID == dumb && (d.Name != "office switch" || d.Vendor != "TP-Link") {
			t.Errorf("edit lost to a cycle: %+v", d)
		}
	}
	if ports != 8 {
		t.Errorf("ports after edit + cycle: %d", ports)
	}
	// Removing the cable gives the port back to discovery.
	if err := s.DeleteManualLink(ctx, lid); err != nil {
		t.Fatal(err)
	}
	cycle(t, s, dumbLab(), t0.Add(8*time.Minute))
	if got := linkSet(t, s); !slices.Equal(got, []string{"sw-core:Port18-c5: fdb"}) {
		t.Errorf("after the cable is removed: %q", got)
	}
	st, _ = s.LoadState(ctx)
	if err := s.DeleteManualLink(ctx, st.Links[0].ID); !errors.Is(err, ErrNotManual) {
		t.Errorf("removing a discovered link: %v", err)
	}
	all, _ := s.Events(ctx, EventQuery{})
	var kinds []string
	for _, e := range all {
		if strings.HasPrefix(string(e.Kind), "link_added") || strings.HasPrefix(string(e.Kind), "link_removed") {
			kinds = append(kinds, string(e.Kind))
		}
	}
	if !slices.Equal(kinds, []string{"link_removed", "link_added"}) {
		t.Errorf("link events (newest first): %v", kinds)
	}
}
