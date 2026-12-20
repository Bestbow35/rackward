package scheduler

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

type guestStore struct {
	CheckStore
	st *diff.State
}

func (g guestStore) LoadState(context.Context) (*diff.State, error) { return g.st, nil }
func (g guestStore) SyncManualServices(context.Context, []store.ManualService) error {
	return nil
}
func (g guestStore) SaveDiscovered(context.Context, []store.Discovered, time.Time, int, int) ([]int64, error) {
	return nil, nil
}

type countProber map[string]int

func (c countProber) Probe(_ context.Context, t checks.Target) []checks.Found {
	c[t.DeviceID]++
	return nil
}

// An app is usually installed after its guest is made: a new guest is probed
// again within minutes, an old one once a day, and all of them on demand.
func TestRediscover(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	st := &diff.State{}
	for id, seen := range map[string]time.Time{"new": now.Add(-time.Minute), "old": now.Add(-240 * time.Hour)} {
		d := diff.Device{ID: id, Present: true, FirstSeen: seen}
		d.Name, d.GuestKind, d.Status = id, model.GuestLXC, model.StatusUp
		st.Devices = append(st.Devices, d)
		a := model.Address{DeviceID: id}
		a.IP = map[string]string{"new": "10.0.1.8", "old": "10.0.1.9"}[id]
		st.Addresses = append(st.Addresses, a)
	}
	n := countProber{}
	l := &CheckLoop{Store: guestStore{st: st}, Discoverer: n, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }}
	want := func(when string, newer, older int) {
		t.Helper()
		if n["new"] != newer || n["old"] != older {
			t.Errorf("%s: probed %v, want %d and %d", when, n, newer, older)
		}
	}
	pass := func(d time.Duration) {
		now = now.Add(d)
		if _, err := l.Discover(ctx); err != nil {
			t.Fatal(err)
		}
	}
	pass(0)
	want("first", 1, 1)
	pass(time.Minute)
	want("a minute later", 1, 1)
	pass(5 * time.Minute)
	want("minutes later", 2, 1)
	if err := l.Rediscover(ctx); err != nil {
		t.Fatal(err)
	}
	want("on demand", 3, 2)
	pass(25 * time.Hour)
	want("a day later", 4, 3)
	pass(10 * time.Minute)
	want("no longer new", 4, 3)
}
