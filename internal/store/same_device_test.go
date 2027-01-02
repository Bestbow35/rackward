package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// A router's view of a switch it can't read: an address, a MAC and a name.
func arpSeen(ip string) []*collector.Snapshot {
	r := collector.NewSnapshot("gw", "pfsense")
	r.Devices = []model.Device{
		{Key: "r", Name: "gw-01", Kind: model.KindRouter, Source: "pfsense", Status: model.StatusUp, MACs: []string{"02:00:00:00:00:01"}},
		{Key: "a", Hostname: "old-switch", Name: "old-switch", Kind: model.KindClient, Source: "pfsense", Status: model.StatusUp, Observed: true,
			MgmtIP: ip, MACs: []string{"02:00:00:00:00:aa"}},
	}
	r.Interfaces = []model.Interface{{DeviceKey: "a", MAC: "02:00:00:00:00:aa", Kind: model.IfEthernet, Source: "pfsense"}}
	if ip == "" {
		r.Devices, r.Interfaces = r.Devices[:1], nil
	}
	return []*collector.Snapshot{r}
}

func TestSameDevice(t *testing.T) {
	ctx, s, now := context.Background(), open(t), time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	tick := func(snaps []*collector.Snapshot) []model.Event {
		now = now.Add(time.Minute)
		return cycle(t, s, snaps, now)
	}
	byName := func() map[string]diff.Device {
		t.Helper()
		st, err := s.LoadState(ctx)
		must(t, err)
		out := map[string]diff.Device{}
		for _, d := range st.Devices {
			out[d.Name] = d
		}
		if len(out) != len(st.Devices) {
			t.Fatalf("two devices with one name: %+v", st.Devices)
		}
		return out
	}
	tick(arpSeen("10.0.0.5"))
	found := byName()["old-switch"]
	note, err := s.AddNote(ctx, NoteInput{Subject: "device:" + found.ID, Kind: "note", Title: "Under the stairs"}, "me", now)
	must(t, err)

	// Added with its address, as people do: it is there twice, and that is a conflict.
	id, err := s.AddManualDevice(ctx, ManualDevice{Name: "Main switch", Kind: model.KindSwitch, Ports: 8, MgmtIP: "10.0.0.5"})
	must(t, err)
	evs := tick(arpSeen("10.0.0.5"))
	if !slices.ContainsFunc(evs, func(e model.Event) bool { return e.Kind == model.EventIPConflict }) {
		t.Fatalf("no conflict: %+v", evs)
	}

	must(t, s.SetSameDevice(ctx, id, found.ID))
	for range 3 {
		for _, e := range tick(arpSeen("10.0.0.5")) {
			if e.Kind != model.EventIPConflictCleared {
				t.Errorf("unexpected event: %+v", e)
			}
		}
	}
	d := byName()
	m := d["Main switch"]
	if len(d) != 2 || m.ID != id || m.Kind != model.KindSwitch || m.MgmtIP != "10.0.0.5" || m.Status != model.StatusUp || m.Hostname != "old-switch" ||
		!slices.Equal(m.Sources, []string{"manual", "gw"}) {
		t.Fatalf("joined: %+v", d)
	}
	st, err := s.LoadState(ctx)
	must(t, err)
	ports := 0
	for _, i := range st.Interfaces {
		if i.DeviceID == id && i.Source == model.SourceManual {
			ports++
		}
	}
	if ports != 8 || len(st.Conflicts) != 0 {
		t.Errorf("%d ports, conflicts %+v", ports, st.Conflicts)
	}
	if n, err := s.NoteByID(ctx, note); err != nil || n.Subject != "device:"+id {
		t.Errorf("its note: %+v %v", n, err)
	}

	// Editing keeps the address the scans say. A new one is followed.
	must(t, s.UpdateManualDevice(ctx, id, ManualDevice{Name: "Main switch", Kind: model.KindSwitch, Ports: 16, MgmtIP: "10.9.9.9"}))
	tick(arpSeen("10.0.0.6"))
	if m := byName()["Main switch"]; m.MgmtIP != "10.0.0.6" {
		t.Errorf("address %s", m.MgmtIP)
	}
	// Not seen: it stays, with its last address, and nobody claims it is on.
	for range 3 {
		tick(arpSeen(""))
	}
	if m := byName()["Main switch"]; !m.Present || m.Status != model.StatusUnknown || m.MgmtIP != "10.0.0.6" {
		t.Errorf("not seen: %+v", m)
	}
	tick(arpSeen("10.0.0.6"))

	// Read by a source itself: that one is a device of its own, with its ports.
	read := arpSeen("10.0.0.6")
	sw := collector.NewSnapshot("sw", "snmp")
	sw.Devices = []model.Device{{Key: "s", Name: "sw-real", Kind: model.KindSwitch, Source: "snmp", Status: model.StatusUp, MACs: []string{"02:00:00:00:00:aa"}}}
	tick(append(read, sw))
	if d := byName(); len(d) != 3 || d["sw-real"].ID == id || d["Main switch"].ID != id || d["Main switch"].Source != model.SourceManual {
		t.Errorf("read itself: %+v", d)
	}

	// Parted again: the found one is back.
	must(t, s.SetSameDevice(ctx, id, ""))
	tick(arpSeen("10.0.0.6"))
	if d := byName(); d["old-switch"].ID == "" && d["sw-real"].ID == "" || d["Main switch"].MgmtIP != "" || len(d["Main switch"].MACs) != 0 {
		t.Errorf("parted: %+v", d)
	}
}

func TestSameDeviceRefused(t *testing.T) {
	ctx, s := context.Background(), open(t)
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	cycle(t, s, arpSeen("10.0.0.5"), now)
	st, err := s.LoadState(ctx)
	must(t, err)
	var router, client string
	for _, d := range st.Devices {
		if d.Kind == model.KindRouter {
			router = d.ID
		} else {
			client = d.ID
		}
	}
	a, err := s.AddManualDevice(ctx, ManualDevice{Name: "A"})
	must(t, err)
	for _, x := range []string{router, a, "dev_nothere"} {
		if err := s.SetSameDevice(ctx, a, x); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", x, err)
		}
	}
	if err := s.SetSameDevice(ctx, router, client); !errors.Is(err, ErrNotManual) {
		t.Errorf("a found one: %v", err)
	}
	// Refused while adding: nothing is added.
	if _, err := s.AddManualDevice(ctx, ManualDevice{Name: "B", SameAs: router}); !errors.Is(err, ErrInvalid) {
		t.Errorf("adding: %v", err)
	}
	b, err := s.AddManualDevice(ctx, ManualDevice{Name: "C", SameAs: client})
	must(t, err)
	st, err = s.LoadState(ctx)
	must(t, err)
	if len(st.Devices) != 3 {
		t.Errorf("devices: %+v", st.Devices)
	}
	cycle(t, s, arpSeen("10.0.0.7"), now.Add(time.Minute))
	st, err = s.LoadState(ctx)
	must(t, err)
	if i := slices.IndexFunc(st.Devices, func(d diff.Device) bool { return d.ID == b }); len(st.Devices) != 3 || st.Devices[i].MgmtIP != "10.0.0.7" {
		t.Errorf("after a scan: %+v", st.Devices)
	}
}
