package store

import (
	"context"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// The checks of a guest that is off and may be rest, and those of a container in it; Services and State.OffOnPurpose
// agree on which (decision 0141).
func TestServicesOfAGuestThatMayBeOff(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	dev := func(id, parent string, kind model.GuestKind, status model.Status) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Kind: model.KindOther, Name: id, ParentID: parent, GuestKind: kind, Status: status,
			Source: "proxmox"}, Present: true, FirstSeen: now, LastSeen: now}
	}
	save := func(vm model.Status) *diff.State {
		t.Helper()
		if _, err := s.SaveCycle(ctx, &diff.State{Devices: []diff.Device{dev("pve", "", "", model.StatusUp), dev("vm", "pve", model.GuestVM, vm),
			dev("app", "vm", model.GuestContainer, model.StatusUp), dev("other", "pve", model.GuestVM, model.StatusDown)}}, nil, nil); err != nil {
			t.Fatal(err)
		}
		st, err := s.LoadState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	save(model.StatusDown)
	var found []Discovered
	for _, id := range []string{"vm", "app", "other"} {
		found = append(found, Discovered{DeviceID: id, Name: id, Port: 80, Protocol: "http", Kind: "http", Target: "http://10.0.0.12/"})
	}
	if _, err := s.SaveDiscovered(ctx, found, now, 60, 5); err != nil {
		t.Fatal(err)
	}
	want := func(what string, st *diff.State, ids ...string) {
		t.Helper()
		svcs, err := s.Services(ctx)
		if err != nil || len(svcs) != 3 {
			t.Fatalf("%s: %d services, %v", what, len(svcs), err)
		}
		off := st.OffOnPurpose()
		if len(off) != len(ids) {
			t.Errorf("%s: off on purpose %v, want %v", what, off, ids)
		}
		for _, v := range svcs {
			if v.DeviceMayBeOff != off[v.DeviceID] {
				t.Errorf("%s: %s: the store says %v, the state %v", what, v.DeviceID, v.DeviceMayBeOff, off[v.DeviceID])
			}
		}
	}
	want("nobody said so", save(model.StatusDown))
	if err := s.SetFineOff(ctx, []string{"vm"}, true); err != nil {
		t.Fatal(err)
	}
	want("off", save(model.StatusDown), "vm", "app")
	want("running", save(model.StatusUp))
	if err := s.SetFineOff(ctx, []string{"no-such-guest"}, true); err == nil {
		t.Error("a guest that doesn't exist was accepted")
	}
}
