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
	st    *diff.State
	ports []store.ServicePort
	svcs  []store.Service
}

func (g guestStore) ServicePorts(context.Context) ([]store.ServicePort, error) { return g.ports, nil }
func (g guestStore) Services(context.Context) ([]store.Service, error)         { return g.svcs, nil }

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

// A port added by hand is one more hint: looked at within a pass, again every
// few minutes until it answers, then like any other.
func TestPortAddedByHand(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	host := diff.Device{ID: "host", Present: true, FirstSeen: now.Add(-240 * time.Hour)}
	host.Name = "docker-01"
	ct := diff.Device{ID: "ct", Present: true, FirstSeen: host.FirstSeen}
	ct.Name, ct.GuestKind, ct.ParentID, ct.Status = "smart-home", model.GuestContainer, "host", model.StatusUp
	st := &diff.State{Devices: []diff.Device{host, ct}, Addresses: []model.Address{{DeviceID: "host", IP: "10.0.1.9"}}}
	n := countProber{}
	gs := guestStore{st: st}
	l := &CheckLoop{Store: &gs, Discoverer: n, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return now }}
	pass := func(when string, d time.Duration, want int) {
		t.Helper()
		now = now.Add(d)
		if _, err := l.Discover(ctx); err != nil {
			t.Fatal(err)
		}
		if n["ct"] != want {
			t.Errorf("%s: probed %d times, want %d", when, n["ct"], want)
		}
	}
	pass("no port known", 0, 0)
	gs.ports = []store.ServicePort{{DeviceID: "ct", Port: 8123, Added: now}}
	pass("added", 30*time.Second, 1)
	pass("nothing answered", time.Minute, 1)
	pass("tried again", 5*time.Minute, 2)
	gs.svcs = []store.Service{{DeviceID: "ct", Port: 8123}}
	pass("found", 10*time.Minute, 2)
	if len(st.Services) != 0 {
		t.Errorf("the state was changed: %+v", st.Services)
	}
}
