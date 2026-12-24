package store

import (
	"context"
	"maps"
	"path/filepath"
	"reflect"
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
			d.Status != w.Status || !d.FirstSeen.Equal(w.FirstSeen) || d.Present != w.Present || !maps.Equal(d.HomeLabels, w.HomeLabels) || d.PortNote != w.PortNote {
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
