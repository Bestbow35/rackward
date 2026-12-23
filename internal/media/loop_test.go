package media

import (
	"context"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// Rounds come sooner while someone looks at the page, and go back to the
// interval when they leave (decision 0121).
func TestNextRound(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name                   string
		interval, viewed, took time.Duration // viewed: how long ago; 0 = never
		want                   time.Duration
	}{
		{"nobody looks", time.Minute, 0, 0, time.Minute},
		{"someone looks", time.Minute, time.Second, 0, LiveEvery},
		{"they left", time.Minute, time.Minute, 0, time.Minute},
		{"slow apps get more rest", time.Minute, time.Second, 6 * time.Second, 30 * time.Second},
		{"never later than the interval", time.Minute, time.Second, 40 * time.Second, time.Minute},
		{"a shorter interval stays", 10 * time.Second, time.Second, 0, 10 * time.Second},
	} {
		l := &Loop{Interval: c.interval, started: now, counted: now, took: c.took}
		if c.viewed > 0 {
			l.viewed.Store(now.Add(-c.viewed).UnixNano())
		}
		if got := l.next(now).Sub(now); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// Someone opens the page long after the last round: it is read at once.
func TestViewedWakesTheLoop(t *testing.T) {
	old := time.Now().Add(-40 * time.Second)
	l := &Loop{Interval: time.Hour, started: old, counted: old}
	l.init()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		time.Sleep(20 * time.Millisecond)
		l.Viewed()
	}()
	if err := l.wait(ctx); err != nil {
		t.Fatal("still waiting: ", err)
	}
}

// An early round that gets no answer doesn't bring an app closer to "down".
func TestQuickRoundsDontCountFailures(t *testing.T) {
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	st := &store.MediaState{Apps: []store.MediaApp{{Name: "r", Kind: "radarr", Status: "up", Since: at}}}
	round := func(quick bool) store.MediaApp {
		at = at.Add(15 * time.Second)
		next, _ := Build(&Snapshot{At: at, Apps: []*AppState{{Name: "r", Kind: "radarr", Error: "timeout"}}}, st, Inventory{}, Options{Quick: quick})
		st = next
		return next.Apps[0]
	}
	for range 5 {
		if a := round(true); a.Status != "up" || a.Fails != 0 {
			t.Fatalf("early round: %+v", a)
		}
	}
	if a := round(false); a.Status != "up" || a.Fails != 1 {
		t.Fatalf("first regular round: %+v", a)
	}
	if a := round(true); a.Status != "up" || a.Fails != 1 {
		t.Fatalf("early round after it: %+v", a)
	}
	if a := round(false); a.Status != "down" {
		t.Fatalf("second regular round: %+v", a)
	}
}
