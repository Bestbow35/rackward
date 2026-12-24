package store

import (
	"context"
	"errors"
	"testing"
	"time"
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
