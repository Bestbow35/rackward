package store

import (
	"context"
	"strconv"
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
