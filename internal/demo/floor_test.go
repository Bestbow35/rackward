package demo_test

import (
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/floorplan"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

// M23's Done-when on the demo: a wall jack traces to its switch port (and
// what's plugged in there), and the APs show coverage on the plan.
func TestFloorPlanDoneWhen(t *testing.T) {
	ctx := context.Background()
	log := slog.New(slog.DiscardHandler)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "demo.db"), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg, err := demo.Config(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	l := demo.New(c.Now)
	sched := &scheduler.Scheduler{Collectors: l.Collectors(), Store: st, Interval: cfg.Schedule.Collectors,
		Timeout: cfg.Schedule.CollectorTimeout, GoneAfter: cfg.Schedule.GoneAfterCycles, HealthEvery: cfg.Schedule.Health,
		HealthRules: cfg.Health, Log: log, Now: c.Now}
	if _, err := sched.RunCycle(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second time does nothing
		if err := demo.SeedFloor(ctx, st); err != nil {
			t.Fatal(err)
		}
	}
	floors, err := st.Floors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(floors) != 1 || floors[0].Name != demo.FloorName {
		t.Fatalf("floors = %+v", floors)
	}
	in := floorplan.Input{Floors: floors}
	if in.Racks, err = st.Racks(ctx); err != nil {
		t.Fatal(err)
	}
	if in.Rooms, err = st.Rooms(ctx); err != nil {
		t.Fatal(err)
	}
	gear := 0
	for _, r := range in.Rooms {
		gear += len(r.Items)
	}
	if len(in.Rooms) != 7 || gear != 2 {
		t.Errorf("%d rooms with %d things in them", len(in.Rooms), gear)
	}
	if in.Cables, err = st.RackCables(ctx); err != nil {
		t.Fatal(err)
	}
	if in.State, err = st.LoadState(ctx); err != nil {
		t.Fatal(err)
	}

	traces := floorplan.Traces(in)
	byJack := map[string]floorplan.Trace{}
	for _, tr := range traces {
		byJack[tr.Jack] = tr
	}
	want := map[string]struct{ port, peer string }{
		"hall ceiling":    {"Port 18", "ap-hall-01"},
		"office ceiling":  {"Port 20", "ap-office-01"},
		"office desk / 1": {"Port 13", "sw-desk-01"},
		"hall 1":          {"Port 12", "Office printer"},
		"front door":      {"Port 1", "cam-door-01"},
		"living tv / 1":   {"Port 7", ""}, // two clients behind an unmanaged switch: no link
		"living room":     {"Port 17", "sw-access-01"},
	}
	for jack, w := range want {
		tr, ok := byJack[jack]
		if !ok || tr.End == nil {
			t.Errorf("%s: no trace end (%+v)", jack, tr)
			continue
		}
		if tr.End.Name != "sw-core-01" || tr.End.Iface != w.port || !tr.End.Known || tr.Problem != "" {
			t.Errorf("%s ends at %s %s known=%v problem=%q", jack, tr.End.Name, tr.End.Iface, tr.End.Known, tr.Problem)
		}
		var peers []string
		for _, p := range tr.End.Peers {
			peers = append(peers, p.Name)
		}
		if !strings.Contains(strings.Join(peers, ","), w.peer) {
			t.Errorf("%s: peers %v, want %s", jack, peers, w.peer)
		}
		kinds := ""
		for _, h := range tr.Hops {
			kinds += h.Kind + " "
		}
		if kinds != "jack run panel cord port " {
			t.Errorf("%s hops = %q", jack, kinds)
		}
	}
	for _, jack := range []string{"bedroom 1", "office desk / 2"} {
		if tr := byJack[jack]; tr.End != nil || !strings.HasPrefix(tr.Problem, "not wired") {
			t.Errorf("%s: %+v, want not wired", jack, tr)
		}
	}
	// The switch port's page names the jack.
	at := floorplan.JacksAt(in, traces)
	var core string
	for _, d := range in.State.Devices {
		if d.Name == "sw-core-01" {
			core = d.ID
		}
	}
	if refs := at[core+"/Port 1"]; len(refs) != 1 || refs[0].Jack != "front door" {
		t.Errorf("jacks at Port 1 = %+v", refs)
	}
	// The rack shows where the runs go.
	exits := 0
	for _, c := range in.Cables {
		if c.JackID != 0 {
			exits++
			if !strings.HasPrefix(c.Exit, demo.FloorName+" · ") {
				t.Errorf("run exit = %q", c.Exit)
			}
		}
	}
	if exits != 7 {
		t.Errorf("in-wall runs = %d, want 7", exits)
	}

	covs := floorplan.Coverages(in)
	if len(covs) != 1 || len(covs[0].APs) != 3 {
		t.Fatalf("coverage = %+v", covs)
	}
	for _, a := range covs[0].APs {
		if len(a.Radios) != 3 || len(a.Clients) == 0 || !a.Up {
			t.Errorf("AP %s: radios %d clients %d up %v", a.Name, len(a.Radios), len(a.Clients), a.Up)
		}
		for _, r := range a.Radios {
			if r.ReachM < 5 || r.ReachM > 150 || r.Assumed {
				t.Errorf("AP %s %s GHz: reach %.1f m assumed %v", a.Name, r.Band, r.ReachM, r.Assumed)
			}
		}
	}
	for _, f := range covs[0].Fits {
		if f.Basis != "measured" || f.Exponent < 2 || f.Exponent > 5 || f.MAEdB == nil || *f.MAEdB > 6 {
			t.Errorf("fit %+v", f)
		}
	}
	if len(covs[0].Clients) != 4 { // one per band at least, so every band's fit is measured
		t.Errorf("placed wireless clients = %+v", covs[0].Clients)
	}
}
