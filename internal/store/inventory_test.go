package store

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/all"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func labResult(t *testing.T) *correlate.Result {
	t.Helper()
	var snaps []*collector.Snapshot
	for kind, dir := range map[string]string{
		"unifi": "../../testdata/unifi/unifi-os", "swos": "../../testdata/swos/2.18", "proxmox": "../../testdata/proxmox/9.2",
	} {
		raw, err := collector.ReadRaw(dir)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := collector.ParserFor(kind)
		s, err := p(kind, raw)
		if err != nil {
			t.Fatal(err)
		}
		snaps = append(snaps, s)
	}
	return correlate.Correlate(snaps)
}

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "p.db"), quiet())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	// A container's homepage.* labels (M36) are kept too.
	next.Devices[0].HomeLabels = map[string]string{"homepage.name": "Sonarr"}
	next.Devices[0].PortNote = model.PortNoteLoopback // and why it isn't checked (0125)
	next.Devices[0].AttachedID = next.Devices[1].ID   // what it is plugged into
	saved, err := s.SaveCycle(ctx, next, evs, []Run{{Collector: "unifi", Started: now, Finished: now, OK: true, Counts: map[string]int{"devices": 3}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 || saved[0].ID == 0 || saved[0].Kind != model.EventBaseline {
		t.Fatalf("events = %+v", saved)
	}
	got, err := s.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Devices) != len(next.Devices) || len(got.Links) != len(next.Links) ||
		len(got.Interfaces) != len(next.Interfaces) || len(got.Addresses) == 0 {
		t.Fatalf("counts: devices %d/%d links %d/%d interfaces %d/%d addresses %d", len(got.Devices), len(next.Devices),
			len(got.Links), len(next.Links), len(got.Interfaces), len(next.Interfaces), len(got.Addresses))
	}
	byID := map[string]diff.Device{}
	for _, d := range next.Devices {
		byID[d.ID] = d
	}
	for _, d := range got.Devices {
		w := byID[d.ID]
		if !reflect.DeepEqual(d.MACs, w.MACs) || d.Name != w.Name || d.ParentID != w.ParentID ||
			d.Status != w.Status || !d.FirstSeen.Equal(w.FirstSeen) || d.Present != w.Present || !maps.Equal(d.HomeLabels, w.HomeLabels) || d.PortNote != w.PortNote || d.AttachedID != w.AttachedID {
			t.Errorf("device %s round trip:\n got %+v\nwant %+v", d.ID, d, w)
		}
	}

	// A second cycle from the loaded state: nothing changed → no events.
	next2, evs2 := diff.Diff(got, labResult(t), diff.Options{Now: now.Add(5 * time.Minute), GoneAfter: 2})
	if len(evs2) != 0 {
		t.Fatalf("unchanged cycle after reload produced %d events: %v", len(evs2), evs2)
	}
	if _, err := s.SaveCycle(ctx, next2, evs2, nil); err != nil {
		t.Fatal(err)
	}
	list, err := s.Events(ctx, EventQuery{})
	if err != nil || len(list) != 1 {
		t.Errorf("events: %v %v", list, err)
	}
	runs, err := s.LastRuns(ctx)
	if err != nil || len(runs) != 1 || !runs[0].OK || runs[0].Counts["devices"] != 3 {
		t.Errorf("runs: %+v %v", runs, err)
	}
}

// The store itself refuses to overwrite locked fields, whatever the caller sends.
func TestManualFieldsLockedInSQL(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Now()
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: now, GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	id := next.Devices[0].ID
	if _, err := s.DB().ExecContext(ctx, `UPDATE device SET name = 'my-name' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := s.SetManualFields(ctx, id, []string{"name"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetManualFields(ctx, id, []string{"present"}); err == nil {
		t.Error("tracking columns must not be lockable")
	}
	next.Devices[0].Name = "discovered-name"
	if _, err := s.SaveCycle(ctx, next, nil, nil); err != nil {
		t.Fatal(err)
	}
	var name, manual string
	if err := s.DB().QueryRowContext(ctx, `SELECT name, manual_fields FROM device WHERE id = ?`, id).Scan(&name, &manual); err != nil {
		t.Fatal(err)
	}
	if name != "my-name" || manual != `["name"]` {
		t.Errorf("name %q manual %s", name, manual)
	}
}

func TestSaveCycleIsAtomic(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: time.Now(), GoneAfter: 2})
	// A link to a device that isn't in the state is skipped, not a broken FK.
	next.Links = append(next.Links, diff.Link{ID: "lnk_x", Status: diff.LinkUp,
		Link: model.Link{A: model.Endpoint{DeviceID: "dev_nope"}, B: model.Endpoint{DeviceID: next.Devices[0].ID}, Source: "fdb"}})
	// An invalid event kind constraint doesn't exist, so force a failure with a
	// cancelled context mid-way: nothing may be written.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.SaveCycle(cctx, next, evs, nil); err == nil {
		t.Fatal("cancelled save succeeded")
	}
	st, err := s.LoadState(ctx)
	if err != nil || len(st.Devices) != 0 {
		t.Errorf("partial write: %d devices, %v", len(st.Devices), err)
	}
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatalf("save: %v", err)
	}
}

// Two failed runs in a row: the source doesn't answer, since the first of them (decision 0115).
func TestLastRunsSilentFrom(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	t0 := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: t0, GoneAfter: 2})
	for i, c := range []struct{ ok, silent bool }{{true, false}, {false, false}, {false, true}, {false, true}, {true, false}, {false, false}} {
		at := t0.Add(time.Duration(i) * time.Minute)
		runs := []Run{{Collector: "nas", Started: at, Finished: at, OK: true}, {Collector: "sw", Started: at, Finished: at, OK: c.ok}}
		if _, err := s.SaveCycle(ctx, next, evs, runs); err != nil {
			t.Fatal(err)
		}
		evs = nil
		got, err := s.LastRuns(ctx)
		if err != nil || len(got) != 2 || got[0].Collector != "nas" || !got[0].SilentFrom.IsZero() || !got[1].Started.Equal(at) {
			t.Fatalf("run %d: %+v %v", i, got, err)
		}
		want := time.Time{}
		if c.silent {
			want = at.Add(-time.Minute)
		}
		if !got[1].SilentFrom.Equal(want) {
			t.Errorf("run %d: silent from %v, want %v", i, got[1].SilentFrom, want)
		}
	}
}

// A name the user gave survives scans; a reset takes back what the source says now, also when a scan that
// began before the change ends after it (decision 0142).
func TestRenameDevice(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: time.Now(), GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	id, was := next.Devices[0].ID, next.Devices[0].Name
	load := func() (*diff.State, *diff.Device) {
		t.Helper()
		st, err := s.LoadState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(st.Devices, func(d diff.Device) bool { return d.ID == id })
		return st, &st.Devices[i]
	}
	check := func(when, name, reported string, renamed bool) {
		t.Helper()
		if _, d := load(); d.Name != name || d.ReportedName != reported || d.Renamed() != renamed {
			t.Errorf("%s: name %q, reported %q, renamed %v", when, d.Name, d.ReportedName, d.Renamed())
		}
	}
	rename := func(name string) {
		t.Helper()
		if err := s.RenameDevice(ctx, id, name); err != nil {
			t.Fatal(err)
		}
	}
	save := func(st *diff.State) {
		t.Helper()
		if _, err := s.SaveCycle(ctx, st, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	check("first seen", was, was, false)

	before, _ := load()
	rename("  My name ")
	check("renamed", "My name", was, true)
	save(before) // a scan that knew nothing of it
	check("after an older scan", "My name", was, true)

	st, d := load()
	d.ReportedName = "new-at-source"
	save(st)
	check("renamed at its source too", "My name", "new-at-source", true)

	st, _ = load()
	rename("")
	check("reset", "new-at-source", "new-at-source", false)
	save(st) // a scan that still had the user's name
	check("reset, after an older scan", "new-at-source", "new-at-source", false)

	rename("Other")
	rename("new-at-source")
	check("given its own name", "new-at-source", "new-at-source", false)

	for _, bad := range []string{strings.Repeat("x", MaxDeviceName+1), "two\nlines"} {
		if err := s.RenameDevice(ctx, id, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if err := s.RenameDevice(ctx, id, strings.Repeat("é", MaxDeviceName)); err != nil {
		t.Errorf("the limit is in characters: %v", err)
	}
	if err := s.RenameDevice(ctx, "dev_nope", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such device: %v", err)
	}

	hand, err := s.AddManualDevice(ctx, ManualDevice{Name: "desk switch", Kind: model.KindUnmanaged})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RenameDevice(ctx, hand, "Desk"); err != nil {
		t.Errorf("one added by hand: %v", err)
	}
	if err := s.RenameDevice(ctx, hand, ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("one added by hand has no other name: %v", err)
	}
}

// A type the user chose survives scans, also one that began before the change; the source's comes back at once (decision 0209).
func TestSetDeviceKind(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	next, evs := diff.Diff(nil, labResult(t), diff.Options{Now: time.Now(), GoneAfter: 2})
	if _, err := s.SaveCycle(ctx, next, evs, nil); err != nil {
		t.Fatal(err)
	}
	pick := func(ok func(*diff.Device) bool) string {
		t.Helper()
		i := slices.IndexFunc(next.Devices, func(d diff.Device) bool { return ok(&d) })
		if i < 0 {
			t.Fatal("no such device in the lab")
		}
		return next.Devices[i].ID
	}
	id := pick(func(d *diff.Device) bool { return d.Kind == model.KindClient && !d.IsGuest() })
	guest := pick(func(d *diff.Device) bool { return d.IsGuest() })
	load := func() *diff.State {
		t.Helper()
		st, err := s.LoadState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	check := func(when string, kind model.DeviceKind, retyped bool) {
		t.Helper()
		st := load()
		d := &st.Devices[slices.IndexFunc(st.Devices, func(d diff.Device) bool { return d.ID == id })]
		if d.Kind != kind || d.SourceKind() != model.KindClient || d.Retyped() != retyped {
			t.Errorf("%s: %s, source %s, retyped %v", when, d.Kind, d.SourceKind(), d.Retyped())
		}
	}
	set := func(k model.DeviceKind) {
		t.Helper()
		if err := s.SetDeviceKind(ctx, id, k); err != nil {
			t.Fatal(err)
		}
	}
	save := func(st *diff.State) {
		t.Helper()
		if _, err := s.SaveCycle(ctx, st, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	check("first seen", model.KindClient, false)
	before := load()
	if err := s.SetFineOff(ctx, []string{id}, true); err != nil {
		t.Fatal(err)
	}
	set(model.KindRouter)
	check("changed", model.KindRouter, true)
	if load().FineOff[id] {
		t.Error("a router may still be off")
	}
	save(before)
	check("after an older scan", model.KindRouter, true)
	with := load()
	set("")
	check("reset", model.KindClient, false)
	save(with)
	check("reset, after an older scan", model.KindClient, false)
	set(model.KindAP)
	set(model.KindClient)
	check("given its own type", model.KindClient, false)

	hand, err := s.AddManualDevice(ctx, ManualDevice{Name: "desk switch", Kind: model.KindUnmanaged})
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		id   string
		kind model.DeviceKind
		want error
	}{{id, "toaster", ErrInvalid}, {id, model.KindUnmanaged, ErrInvalid}, {guest, model.KindServer, ErrInvalid},
		{hand, model.KindSwitch, ErrInvalid}, {"dev_nope", model.KindSwitch, ErrNotFound}} {
		if err := s.SetDeviceKind(ctx, x.id, x.kind); !errors.Is(err, x.want) {
			t.Errorf("%s → %s: %v", x.id, x.kind, err)
		}
	}
}
