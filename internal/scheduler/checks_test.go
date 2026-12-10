package scheduler

import (
	"context"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

type service struct {
	t    *testing.T
	addr string
	ln   net.Listener
}

func (s *service) start() {
	ln, err := net.Listen("tcp", s.addr)
	if err != nil {
		s.t.Fatal(err)
	}
	s.ln, s.addr = ln, ln.Addr().String()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
}

func (s *service) stop() { _ = s.ln.Close() }

// TestCheckLoopDownAndUp: a checked service stops → service_down after 3
// failures, within 3 minutes of check time; it starts → service_up once; the
// uptime rollup counts the failures.
func TestCheckLoopDownAndUp(t *testing.T) {
	ctx := context.Background()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "p.db"), quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()

	svc := &service{t: t, addr: "127.0.0.1:0"}
	svc.start()
	defer svc.stop()

	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.UTC)
	var published []model.Event
	rounds := 0
	l := &CheckLoop{
		Store: st, Interval: time.Minute, Retry: 20 * time.Second, Timeout: time.Second, Log: quiet,
		Manual: []ManualService{{ManualService: store.ManualService{Name: "app", Kind: "tcp", Target: svc.addr,
			IntervalS: 60, TimeoutS: 1}}},
		Now:     func() time.Time { return now },
		Publish: func(e []model.Event) { published = append(published, e...) },
		Done:    func(*Round) { rounds++ },
	}
	if _, err := l.Discover(ctx); err != nil { // discovery off: only syncs the manual service
		t.Fatal(err)
	}
	step := func(d time.Duration) *Round {
		t.Helper()
		now = now.Add(d)
		r, err := l.RunRound(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := step(0); r.Ran != 1 || r.Up != 1 || len(r.Events) != 0 {
		t.Fatalf("first round: %+v", r)
	} else if r.Took <= 0 || r.Took > time.Minute { // wall time, for /metrics (M28), not the fake clock's
		t.Fatalf("a round that ran a check took %s", r.Took)
	}
	if r := step(30 * time.Second); r.Ran != 0 || r.Took != 0 {
		t.Fatalf("not due yet, ran %d in %s", r.Ran, r.Took)
	}

	svc.stop()
	stopped := now
	var down time.Time
	for i := 0; i < 60 && down.IsZero(); i++ { // 5 s ticks
		r := step(5 * time.Second)
		for _, e := range r.Events {
			if e.Kind == model.EventServiceDown {
				down = now
			}
		}
	}
	if down.IsZero() {
		t.Fatal("never went down")
	}
	if d := down.Sub(stopped); d > 3*time.Minute {
		t.Fatalf("down after %s", d)
	}
	t.Logf("down %s after the service stopped", down.Sub(stopped))

	// Down checks go back to the normal interval: no event storm.
	for i := 0; i < 24; i++ {
		if r := step(5 * time.Second); len(r.Events) != 0 {
			t.Fatalf("repeat event %+v", r.Events)
		}
	}

	svc.start() // same port
	var up []model.Event
	for i := 0; i < 15 && len(up) == 0; i++ {
		r := step(5 * time.Second)
		for _, e := range r.Events {
			if e.Kind == model.EventServiceUp {
				up = append(up, e)
			}
		}
	}
	if len(up) != 1 {
		t.Fatalf("service_up events: %+v", up)
	}
	if up[0].ServiceID == "" || up[0].After["down_for_s"] == nil {
		t.Fatalf("up event = %+v", up[0])
	}
	kinds := ""
	for _, e := range published {
		kinds += string(e.Kind) + " "
	}
	if kinds != "service_down service_up " {
		t.Fatalf("published: %s", kinds)
	}
	if rounds == 0 {
		t.Fatal("Done never called")
	}

	// The rollup for this hour counts the failures: uptime dropped below 100 %.
	rolls, err := st.Rollups(ctx, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	ok, fail := 0, 0
	for _, rs := range rolls {
		for _, r := range rs {
			ok, fail = ok+r.OK, fail+r.Fail
		}
	}
	if fail < 3 || ok < 2 {
		t.Fatalf("rollups ok=%d fail=%d", ok, fail)
	}

	// Disabled → paused, not checked.
	svcs, _ := st.Services(ctx)
	off := false
	if err := st.EditCheck(ctx, svcs[0].ID, store.CheckEdit{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if r := step(2 * time.Minute); r.Ran != 0 {
		t.Fatalf("disabled check ran")
	}
	if v, _ := st.ServiceByID(ctx, svcs[0].ID); v.Check.Status != "paused" {
		t.Fatalf("status %s", v.Check.Status)
	}
}

// M30: services.checks: false pauses every stored check, down ones included,
// so nothing stays up or down on a check that no longer runs; a second call
// finds nothing to pause. With checks on again the loop runs them as before.
func TestPauseAll(t *testing.T) {
	ctx := context.Background()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "p.db"), quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	svc := &service{t: t, addr: "127.0.0.1:0"}
	svc.start()
	defer svc.stop()
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	l := &CheckLoop{Store: st, Interval: time.Minute, Timeout: time.Second, Log: quiet, Now: func() time.Time { return now },
		Manual: []ManualService{{ManualService: store.ManualService{Name: "app", Kind: "tcp", Target: svc.addr, IntervalS: 60, TimeoutS: 1}}}}
	if _, err := l.Discover(ctx); err != nil {
		t.Fatal(err)
	}
	if r, err := l.RunRound(ctx); err != nil || r.Up != 1 {
		t.Fatalf("first round: %+v %v", r, err)
	}
	if n, err := l.PauseAll(ctx); err != nil || n != 1 {
		t.Fatalf("PauseAll = %d, %v", n, err)
	}
	svcs, _ := st.Services(ctx)
	if svcs[0].Check.Status != "paused" {
		t.Errorf("status after PauseAll = %q", svcs[0].Check.Status)
	}
	if n, err := l.PauseAll(ctx); err != nil || n != 0 {
		t.Errorf("second PauseAll = %d, %v", n, err)
	}
	now = now.Add(2 * time.Minute)
	if r, err := l.RunRound(ctx); err != nil || r.Ran != 1 || r.Up != 1 || len(r.Events) != 0 {
		t.Errorf("checks on again: %+v %v (no service_up for a paused check)", r, err)
	}
}
