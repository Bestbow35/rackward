package store

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// A device dropped from the state takes its services and their checks; a
// config service stays; what was already on its way for them is ignored.
func TestRemovedDevice(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	dev := func(id, name string) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Kind: model.KindOther, Name: name, Source: "proxmox"},
			Present: true, FirstSeen: now, LastSeen: now}
	}
	save := func(st *diff.State) {
		t.Helper()
		if _, err := s.SaveCycle(ctx, st, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	save(&diff.State{Devices: []diff.Device{dev("dev_a", "web-01"), dev("dev_b", "db-01")}})
	found := []Discovered{{DeviceID: "dev_b", Name: "HTTP :80", Port: 80, Protocol: "http", Kind: "http", Target: "http://10.0.0.12/"}}
	if _, err := s.SaveDiscovered(ctx, found, now, 60, 5); err != nil {
		t.Fatal(err)
	}
	if err := s.SyncManualServices(ctx, []ManualService{{Name: "health", DeviceID: "dev_b", Kind: "tcp",
		Target: "10.0.0.12:5432", IntervalS: 60, TimeoutS: 5}}); err != nil {
		t.Fatal(err)
	}
	svcs, err := s.Services(ctx)
	if err != nil || len(svcs) != 2 {
		t.Fatalf("services = %d, %v", len(svcs), err)
	}
	var scanned Service
	for _, v := range svcs {
		if v.Source == ServiceScan {
			scanned = v
		}
	}
	key := "service:" + strconv.FormatInt(scanned.ID, 10)
	if err := s.SetHomeTile(ctx, HomeTile{Key: key, Name: "Database"}); err != nil {
		t.Fatal(err)
	}

	save(&diff.State{Devices: []diff.Device{dev("dev_a", "web-01")},
		Removed: []diff.RemovedMAC{{MAC: "02:00:00:00:01:02", SeenAt: now}}})

	if svcs, err = s.Services(ctx); err != nil || len(svcs) != 1 || svcs[0].Name != "health" || svcs[0].DeviceID != "" {
		t.Fatalf("after removal: %+v, %v", svcs, err)
	}
	for table, n := range map[string]int{`"check"`: 1, "home_tile": 0} {
		var got int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&got); err != nil || got != n {
			t.Errorf("%s: %d rows, want %d (%v)", table, got, n, err)
		}
	}
	st, err := s.LoadState(ctx)
	if err != nil || len(st.Removed) != 1 || !st.Removed[0].SeenAt.Equal(now) {
		t.Fatalf("removed MACs = %+v, %v", st.Removed, err)
	}

	// A probe and a check round that were running when it went.
	if added, err := s.SaveDiscovered(ctx, found, now, 60, 5); err != nil || len(added) != 0 {
		t.Errorf("discovery for a removed device: %v, %v", added, err)
	}
	saved, err := s.SaveCheckResults(ctx, []Outcome{{CheckID: scanned.Check.ID, TS: now, Status: "down"}},
		[]model.Event{{TS: now, Kind: model.EventServiceDown, DeviceID: "dev_b", ServiceID: strconv.FormatInt(scanned.ID, 10), Summary: "down"}})
	if err != nil || len(saved) != 0 {
		t.Errorf("results for a removed check: %v, %v", saved, err)
	}
}

// Decision 0162: a device that is gone can be removed by hand, one that a source sees can't, and a scan that was running meanwhile
// doesn't write it back.
func TestRemoveGoneDevice(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	state := func(present bool) *diff.State {
		dev := func(id, name string, present bool) diff.Device {
			return diff.Device{Device: model.Device{ID: id, Kind: model.KindOther, Name: name, Source: "portainer"}, Present: present, FirstSeen: now, LastSeen: now}
		}
		return &diff.State{Devices: []diff.Device{dev("dev_a", "web", true), dev("dev_b", "db", present)},
			Interfaces: []model.Interface{{DeviceID: "dev_b", Name: "eth0", Kind: model.IfVirtual, Source: "portainer"}}}
	}
	save := func(st *diff.State) {
		t.Helper()
		if _, err := s.SaveCycle(ctx, st, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	names := func() string {
		t.Helper()
		st, err := s.LoadState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range st.Devices {
			out = append(out, d.Name)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	save(state(true))
	if _, err := s.SaveDiscovered(ctx, []Discovered{{DeviceID: "dev_b", Name: "HTTP :80", Port: 80, Protocol: "http", Kind: "http", Target: "http://10.0.0.12/"}}, now, 60, 5); err != nil {
		t.Fatal(err)
	}
	if err := s.RemoveDevice(ctx, "dev_b"); !errors.Is(err, ErrConflict) || names() != "db web" {
		t.Fatalf("one that is there: %v, %s", err, names())
	}
	save(state(false))
	if err := s.RemoveDevice(ctx, "dev_b"); err != nil || names() != "web" {
		t.Fatalf("%v, %s", err, names())
	}
	if svcs, err := s.Services(ctx); err != nil || len(svcs) != 0 {
		t.Errorf("its services stayed: %+v, %v", svcs, err)
	}
	evs, err := s.Events(ctx, EventQuery{Kinds: []string{"device_removed"}})
	if err != nil || len(evs) != 1 || evs[0].Summary != "removed by hand: db" {
		t.Errorf("events = %+v, %v", evs, err)
	}
	save(state(false)) // a scan that began before
	if names() != "web" {
		t.Errorf("the scan brought it back: %s", names())
	}
	save(state(true)) // a source sees it again
	if names() != "db web" {
		t.Errorf("seen again: %s", names())
	}
	if err := s.RemoveDevice(ctx, "dev_x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
}
