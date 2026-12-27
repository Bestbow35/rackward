package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/updates"
)

func TestServicePorts(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	g := guestID(t, cycleOnce(t, s, now), "121")
	for _, p := range []int{9000, 8123, 8123} { // twice: added again
		if err := s.AddServicePort(ctx, g, p, now); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ServicePorts(ctx)
	if err != nil || len(got) != 2 || got[0] != (ServicePort{DeviceID: g, Port: 8123, Added: now}) || got[1].Port != 9000 {
		t.Fatalf("ports = %+v, %v", got, err)
	}
	if err := s.AddServicePort(ctx, "nobody", 80, now); err == nil {
		t.Error("a port of a device that doesn't exist was kept")
	}
	if err := s.AddServicePort(ctx, g, 70000, now); err == nil {
		t.Error("port 70000 was kept")
	}

	// Removing the service forgets the port too, or it would come back.
	ids, err := s.SaveDiscovered(ctx, []Discovered{{DeviceID: g, Name: "HTTP :8123", Port: 8123, Protocol: "http", Kind: "http",
		Target: "http://10.0.0.9:8123/"}}, now, 60, 5)
	if err != nil || len(ids) != 1 {
		t.Fatalf("found = %v, %v", ids, err)
	}
	if err := s.DeleteService(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.ServicePorts(ctx); len(got) != 1 || got[0].Port != 9000 {
		t.Errorf("after removing the service: %+v", got)
	}
	if err := s.RemoveServicePort(ctx, g, 9000); err != nil {
		t.Error(err)
	}
	if err := s.RemoveServicePort(ctx, g, 9000); !errors.Is(err, ErrNotFound) {
		t.Errorf("removed twice: %v", err)
	}

	// It goes with its device.
	if err := s.AddServicePort(ctx, g, 9000, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM device WHERE id = ?`, g); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.ServicePorts(ctx); len(got) != 0 {
		t.Errorf("after its device went: %+v", got)
	}
}

// Removed by hand: it stays away until it's brought back, or its port is asked for (decision 0135).
func TestRemovedService(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	g := guestID(t, cycleOnce(t, s, now), "121")
	found := func() int {
		t.Helper()
		ids, err := s.SaveDiscovered(ctx, []Discovered{{DeviceID: g, Name: "SSH", Port: 22, Protocol: "tcp", Kind: "tcp", Target: "10.0.0.9:22"}}, now, 60, 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) == 1 {
			if err := s.RemoveService(ctx, ids[0], now); err != nil {
				t.Fatal(err)
			}
		}
		return len(ids)
	}
	if found() != 1 || found() != 0 {
		t.Fatal("a removed service came back")
	}
	if got, err := s.RemovedServices(ctx); err != nil || len(got) != 1 || got[0] != (RemovedService{DeviceID: g, Port: 22, Name: "SSH", Removed: now}) {
		t.Fatalf("removed = %+v, %v", got, err)
	}
	if err := s.RestoreService(ctx, g, 22, ""); err != nil || found() != 1 {
		t.Errorf("brought back: %v", err)
	}
	if err := s.AddServicePort(ctx, g, 22, now); err != nil || found() != 1 {
		t.Errorf("port asked for: %v", err)
	}
}

func TestIgnored(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	if err := s.IgnoreBackup(ctx, "guest:g1", true); err != nil {
		t.Fatal(err)
	}
	st, err := s.LoadState(ctx)
	if err != nil || !st.IgnoredBackups["guest:g1"] {
		t.Fatalf("ignored %v, %v", st.IgnoredBackups, err)
	}
	if err := s.IgnoreUpdate(ctx, "os:d1", &updates.Ignore{Latest: "2.0@", CVEs: []string{"CVE-1"}}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.IgnoredUpdates(ctx); err != nil || got["os:d1"].Latest != "2.0@" || len(got) != 1 {
		t.Errorf("updates %v, %v", got, err)
	}
	if err := errors.Join(s.IgnoreBackup(ctx, "guest:g1", false), s.IgnoreUpdate(ctx, "os:d1", nil)); err != nil {
		t.Fatal(err)
	}
	st, _ = s.LoadState(ctx)
	if got, _ := s.IgnoredUpdates(ctx); len(got) != 0 || len(st.IgnoredBackups) != 0 {
		t.Errorf("still ignored: %v %v", got, st.IgnoredBackups)
	}
}
