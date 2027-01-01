package alert

import (
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// impactLab: gw ─ core ─ sw-a ─ pve (2 guests, 3 services) ; core ─ sw-b ─
// desktop ; nas on both sw-a and sw-b ; pve powered by ups (a client on sw-b)
// and nothing else ; srv2 on two feeds (ups and pdu).
func impactLab(t *testing.T, more ...func(*diff.State)) *Graph {
	t.Helper()
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	dev := func(id string, kind model.DeviceKind) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: id, Kind: kind, Status: model.StatusUp}, Present: true,
			FirstSeen: now, LastSeen: now}
	}
	guest := func(id, host string) diff.Device {
		d := dev(id, model.KindServer)
		d.ParentID, d.GuestKind, d.GuestID = host, model.GuestLXC, id
		return d
	}
	st := &diff.State{Devices: []diff.Device{
		dev("gw", model.KindRouter), dev("core", model.KindSwitch), dev("sw-a", model.KindSwitch), dev("sw-b", model.KindSwitch),
		dev("pve", model.KindServer), dev("nas", model.KindNAS), dev("desktop", model.KindClient), dev("ups", model.KindClient),
		dev("srv2", model.KindServer), dev("pdu", model.KindClient),
		guest("ct-web", "pve"), guest("ct-db", "pve"),
	}}
	link := func(a, b string) {
		st.Links = append(st.Links, diff.Link{ID: a + "-" + b, Status: diff.LinkUp, LastSeen: now,
			Link: model.Link{A: model.Endpoint{DeviceID: a, Interface: "p-" + b}, B: model.Endpoint{DeviceID: b, Interface: "p-" + a}}})
	}
	link("gw", "core")
	link("core", "sw-a")
	link("core", "sw-b")
	link("sw-a", "pve")
	link("sw-a", "nas")
	link("sw-b", "nas")
	link("sw-b", "desktop")
	link("sw-b", "ups")
	link("sw-a", "srv2")
	link("sw-a", "pdu")
	svcs := []store.Service{
		{ID: 1, Name: "web", DeviceID: "ct-web", Check: store.Check{Target: "http://10.0.0.10"}},
		{ID: 2, Name: "pg", DeviceID: "ct-db"},
		{ID: 3, Name: "pve ui", DeviceID: "pve"},
		{ID: 4, Name: "smb", DeviceID: "nas"},
		{ID: 5, Name: "router ui", DeviceID: "gw"},
	}
	for _, f := range more {
		f(st)
	}
	med := &store.MediaState{Apps: []store.MediaApp{{Name: "Radarr", DeviceID: "ct-web", ServiceID: 1}}}
	g := NewGraph(st, svcs, med, now)
	g.SetPower(PowerFeeders([][2]string{{"ups:ups/ups", "pve"}, {"ups:ups/ups", "srv2"}, {"pdu:pdu/pdu", "srv2"}, {"x", "pve"}}))
	return g
}

func ids(ds []ImpactDevice) []string {
	var out []string
	for _, d := range ds {
		out = append(out, d.ID)
	}
	slices.Sort(out)
	return out
}

func svcIDs(vs []ImpactService) []int64 {
	var out []int64
	for _, v := range vs {
		out = append(out, v.ID)
	}
	slices.Sort(out)
	return out
}

func TestImpactCoreSwitch(t *testing.T) {
	g := impactLab(t)
	im := g.Impact(DeviceKey("core"))
	// Everything behind the core switch: both switches, what hangs off them
	// (the dual-homed NAS too: both its switches are behind core), the guests.
	want := []string{"ct-db", "ct-web", "desktop", "nas", "pdu", "pve", "srv2", "sw-a", "sw-b", "ups"}
	if got := ids(im.Devices); !slices.Equal(got, want) {
		t.Errorf("devices %v, want %v", got, want)
	}
	if got := svcIDs(im.Services); !slices.Equal(got, []int64{1, 2, 3, 4}) {
		t.Errorf("services %v", got)
	}
	if !slices.Equal(im.Apps, []string{"Radarr"}) || im.Degraded == nil || len(im.Degraded) != 0 { // [] in JSON, never null
		t.Errorf("apps %v degraded %+v", im.Apps, im.Degraded)
	}
	if im.Devices[0].ID != "sw-a" || im.Devices[0].Reason != ImpactCutOff || im.Devices[0].Via != "core" {
		t.Errorf("nearest first: %+v", im.Devices[0])
	}
}

func TestImpactRedundancyAndPower(t *testing.T) {
	g := impactLab(t)

	// sw-b: the NAS keeps sw-a (degraded, not down); the UPS on sw-b is cut
	// off, so pve loses its only feed; srv2 keeps the PDU.
	im := g.Impact(DeviceKey("sw-b"))
	if got := ids(im.Devices); !slices.Equal(got, []string{"ct-db", "ct-web", "desktop", "pve", "ups"}) {
		t.Errorf("devices %v", got)
	}
	var pve ImpactDevice
	for _, d := range im.Devices {
		if d.ID == "pve" {
			pve = d
		}
	}
	if pve.Reason != ImpactPower || pve.Via != "ups" {
		t.Errorf("pve %+v", pve)
	}
	if got := ids(im.Degraded); !slices.Equal(got, []string{"nas", "srv2"}) {
		t.Errorf("degraded %v", got)
	}
	for _, d := range im.Degraded {
		if d.ID == "nas" && (d.Reason != ImpactCutOff || !slices.Equal(d.Still, []string{"sw-a"})) {
			t.Errorf("nas %+v", d)
		}
		if d.ID == "srv2" && (d.Reason != ImpactPower || !slices.Equal(d.Still, []string{"pdu"})) {
			t.Errorf("srv2 %+v", d)
		}
	}

	// A guest takes only its services; a service takes the apps on it.
	if im := g.Impact(DeviceKey("ct-web")); len(im.Devices) != 0 || !slices.Equal(svcIDs(im.Services), []int64{1}) {
		t.Errorf("guest %+v", im)
	}
	if im := g.Impact(ServiceKey(1)); len(im.Services) != 0 || !slices.Equal(im.Apps, []string{"Radarr"}) {
		t.Errorf("service %+v", im)
	}
	if im := g.Impact(DeviceKey("nope")); len(im.Devices)+len(im.Services) != 0 {
		t.Errorf("unknown %+v", im)
	}
	// The router: everything.
	if im := g.Impact(DeviceKey("gw")); len(im.Devices) != 11 || len(im.Services) != 5 { // its own UI too
		t.Errorf("router: %d devices %d services", len(im.Devices), len(im.Services))
	}
}
