package safe

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDo(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	want := errors.New("x")
	if err := Do(log, "work", func() error { return want }); !errors.Is(err, want) || buf.Len() > 0 {
		t.Errorf("plain error: %v, log %q", err, buf.String())
	}
	err := Do(log, "work", func() error {
		var s []int
		_ = s[len(s)]
		return nil
	})
	var p *Panic
	if !errors.As(err, &p) || !strings.Contains(err.Error(), "index out of range") {
		t.Fatalf("panic: %v", err)
	}
	if !strings.Contains(buf.String(), "TestDo") || !strings.Contains(buf.String(), "in=work") {
		t.Errorf("the log misses the stack or the place: %s", buf.String())
	}
}

func TestGroupHandsAPanicToTheWaiter(t *testing.T) {
	var g Group
	var ran atomic.Int32
	for i := range 5 {
		g.Go(func() {
			ran.Add(1)
			if i == 2 {
				panic("bad answer")
			}
		})
	}
	err := Do(slog.New(slog.DiscardHandler), "group", func() error { g.Wait(); return nil })
	if err == nil || !strings.Contains(err.Error(), "bad answer") {
		t.Fatalf("err = %v", err)
	}
	if ran.Load() != 5 {
		t.Errorf("%d of 5 ran", ran.Load())
	}
	g.Go(func() {}) // usable again
	g.Wait()
}

func TestLoopStartsAgain(t *testing.T) {
	quiet := slog.New(slog.DiscardHandler)
	n := 0
	err := loop(context.Background(), quiet, "x", time.Millisecond, func(context.Context) error {
		if n++; n < 3 {
			panic("once more")
		}
		return nil
	})
	if err != nil || n != 3 {
		t.Errorf("err %v after %d runs", err, n)
	}
	ctx, cancel := context.WithCancel(context.Background())
	err = loop(ctx, quiet, "x", time.Hour, func(context.Context) error { cancel(); panic("stopping") })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
}
