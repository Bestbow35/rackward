package diff

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

func mesh(ms ...model.NetMachine) *collector.Snapshot {
	s := collector.NewSnapshot("hs", "headscale")
	s.Devices = []model.Device{{Key: "server", Kind: model.KindOther, Name: "hs", MgmtIP: "10.0.0.30", Observed: true, Status: model.StatusUp, Source: "headscale"}}
	s.PrivateNets = []model.PrivateNet{{DeviceKey: "server", Kind: "headscale", Source: "hs", Machines: ms}}
	return s
}

// Decision 0178: a machine points at the device with its name, also while
// that one is away, and never becomes or joins a device.
func TestPrivateNetMachines(t *testing.T) {
	w := newWorld(t)
	m := model.NetMachine{ID: "1", Name: "web-01", Hostname: "web-01", Addresses: []string{"10.64.0.1"}}
	other := model.NetMachine{ID: "2", Name: "phone", Hostname: "phone", Addresses: []string{"10.64.0.2"}}
	w.cycle(snaps(pve(web, db), mesh(m, other)))
	id, n := w.device("web-01").ID, len(w.state.Devices)
	is := func(i int) string { return w.state.PrivateNets[0].Machines[i].DeviceID }
	if is(0) != id || is(1) != "" || w.find("phone") != nil {
		t.Fatalf("machines = %+v", w.state.PrivateNets[0].Machines)
	}
	for _, a := range w.state.Addresses {
		if strings.HasPrefix(a.IP, "10.64.") {
			t.Errorf("an address of the private network is on a device: %+v", a)
		}
	}
	w.cycle(snaps(mesh(m, other)), "pve") // its own source doesn't answer
	if is(0) != id || len(w.state.Devices) != n {
		t.Errorf("machines = %+v, %d devices", w.state.PrivateNets[0].Machines, len(w.state.Devices))
	}
	w.cycle(snaps(pve(web, db)), "hs") // the server doesn't answer: the last list stays
	if len(w.state.PrivateNets) != 1 || is(0) != id {
		t.Errorf("networks = %+v", w.state.PrivateNets)
	}
	// Two machines with one host name: neither is known.
	twin := model.NetMachine{ID: "3", Name: "web-01-abc", Hostname: "web-01"}
	w.cycle(snaps(pve(web, db), mesh(m, twin)))
	if is(0) != "" || is(1) != "" {
		t.Errorf("machines = %+v", w.state.PrivateNets[0].Machines)
	}
}

func TestPrivateRouteEvents(t *testing.T) {
	w := newWorld(t)
	m := model.NetMachine{ID: "1", Name: "router-01", Hostname: "router-01", Routes: []string{"10.77.0.0/24"}}
	w.cycle(snaps(pve(web), mesh(m)))
	m.Routes, m.ExitNode = append(m.Routes, "10.78.0.0/24"), true
	evs := w.cycle(snaps(pve(web), mesh(m)))
	want(t, evs, model.EventExposureNew, model.EventExposureNew)
	if !strings.HasPrefix(evs[0].Summary, "Open to your private network: ") {
		t.Errorf("%s", kinds(evs))
	}
	m.Routes, m.ExitNode = nil, false
	w.cycle(snaps(pve(web), mesh(m)))
	evs = w.cycle(snaps(pve(web), mesh(m)))
	want(t, evs, model.EventExposureGone, model.EventExposureGone, model.EventExposureGone)
	if !strings.HasPrefix(evs[0].Summary, "No longer open to your private network: ") {
		t.Errorf("%s", kinds(evs))
	}
}

// Decision 0179: a serial number or a MAC decides before the name, unless two
// devices have it.
func TestMachineHardware(t *testing.T) {
	st := &State{Devices: []Device{
		{Device: model.Device{ID: "d1", Name: "nas", Serial: "ABC123"}, Present: true},
		{Device: model.Device{ID: "d2", Name: "desk", MACs: []string{"02:00:00:00:00:02"}}, Present: true},
		{Device: model.Device{ID: "d3", Name: "x", MACs: []string{"02:00:00:00:00:09"}}, Present: true},
		{Device: model.Device{ID: "d4", Name: "y", MACs: []string{"02:00:00:00:00:09"}}, Present: true},
	}}
	ms := []model.NetMachine{
		{ID: "1", Name: "desk", Hostname: "desk", Serial: "abc123"},
		{ID: "2", Name: "other", Hostname: "other", MACs: []string{"02:00:00:00:00:02"}},
		{ID: "3", Name: "z", Hostname: "z", MACs: []string{"02:00:00:00:00:09"}},
		{ID: "4", Name: "y", Hostname: "y", MACs: []string{"02:00:00:00:00:09"}},
	}
	tellMachines(ms, st)
	for i, want := range []string{"d1", "d2", "", "d4"} {
		if ms[i].DeviceID != want {
			t.Errorf("%s is %q, want %q", ms[i].Name, ms[i].DeviceID, want)
		}
	}
}
