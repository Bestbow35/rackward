// Package safe keeps a panic in one piece of work from ending the program
// (decision 0131): a bug met by one bad answer costs that answer, not the
// whole server.
package safe

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// Panic is a recovered panic with the stack it happened on.
type Panic struct {
	Value any
	Stack []byte
}

func (p *Panic) Error() string { return fmt.Sprintf("internal error (panic): %v", p.Value) }

func caught(v any) *Panic {
	if p, ok := v.(*Panic); ok { // handed on by Group.Wait: keep the first stack
		return p
	}
	return &Panic{Value: v, Stack: debug.Stack()}
}

// Do runs f and returns a panic in it as a *Panic error, logged with its stack.
func Do(log *slog.Logger, what string, f func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			p := caught(v)
			if log == nil {
				log = slog.Default()
			}
			log.Error("a bug was caught; the rest carries on. Please report it", "in", what, "panic", fmt.Sprint(p.Value), "stack", string(p.Stack))
			err = p
		}
	}()
	return f()
}

// Group is a sync.WaitGroup whose functions may panic: Wait hands the first
// panic to the goroutine that waits, where the caller's own guard sees it.
type Group struct {
	wg    sync.WaitGroup
	mu    sync.Mutex
	first *Panic
}

// Go runs f in a new goroutine.
func (g *Group) Go(f func()) {
	g.wg.Go(func() {
		defer func() {
			if v := recover(); v != nil {
				p := caught(v)
				g.mu.Lock()
				if g.first == nil {
					g.first = p
				}
				g.mu.Unlock()
			}
		}()
		f()
	})
}

// Wait waits for every function, then panics with the first panic, if any.
func (g *Group) Wait() {
	g.wg.Wait()
	g.mu.Lock()
	p := g.first
	g.first = nil
	g.mu.Unlock()
	if p != nil {
		panic(p)
	}
}

// Pauses before a loop that panicked starts again.
const (
	firstPause = 5 * time.Second
	maxPause   = 5 * time.Minute
)

// Loop runs one of the server's loops until it returns. After a panic it is
// started again, after a pause that grows while it keeps panicking.
func Loop(ctx context.Context, log *slog.Logger, name string, run func(context.Context) error) error {
	return loop(ctx, log, name, firstPause, run)
}

func loop(ctx context.Context, log *slog.Logger, name string, first time.Duration, run func(context.Context) error) error {
	pause := first
	for {
		start := time.Now()
		panicked := true
		err := Do(log, name, func() error {
			err := run(ctx)
			panicked = false
			return err
		})
		if !panicked {
			return err
		}
		if time.Since(start) > 2*maxPause {
			pause = first
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
		pause = min(2*pause, maxPause)
	}
}
