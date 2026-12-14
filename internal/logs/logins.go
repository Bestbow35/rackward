package logs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Failed logins (decision 0081): an address that fails to sign in or log in
// over SSH this many times within loginFailWindow raises one login_failures
// event, at most once per loginFailQuiet. Counted by when the attempts
// happened, so a first read of a source's older log doesn't raise one.
const (
	loginFailCount  = 5
	loginFailWindow = 10 * time.Minute
	loginFailQuiet  = time.Hour
	loginFailEvery  = 30 * time.Second
)

// loginFailures raises login_failures for the addresses over the limit now.
func (l *Loop) loginFailures(ctx context.Context) {
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	now := l.Now().UTC()
	groups, err := l.Store.FailedLogins(c, now.Add(-loginFailWindow), loginFailCount)
	if err != nil {
		if ctx.Err() == nil {
			l.Log.Warn("logs: failed logins not counted", "err", err)
		}
		return
	}
	if len(groups) == 0 {
		return
	}
	evs := make([]model.Event, 0, len(groups))
	for _, g := range groups {
		evs = append(evs, LoginFailuresEvent(g, now, loginFailWindow))
	}
	saved, err := l.Store.SaveEventsOnce(c, evs, loginFailQuiet)
	if err != nil {
		l.Log.Warn("logs: failed-login event not saved", "err", err)
		return
	}
	if len(saved) > 0 && l.Publish != nil {
		l.Publish(saved)
	}
}

// LoginFailuresEvent is the event for one address that kept failing:
// "6 failed logins from 10.0.0.9 on web-01 in 10 minutes, as root, admin".
func LoginFailuresEvent(g store.LoginFailures, now time.Time, window time.Duration) model.Event {
	e := model.Event{TS: now, Kind: model.EventLoginFailures, Subject: "login:" + g.Remote,
		After: map[string]any{"address": g.Remote, "failures": g.N, "window_minutes": int(window.Minutes())}}
	if len(g.Devices) == 1 && len(g.Names) == 1 { // every attempt on that one device
		e.DeviceID = g.Devices[0]
	}
	if len(g.Names) > 0 {
		e.After["on"] = g.Names
	}
	if len(g.Actors) > 0 {
		e.After["users"] = g.Actors
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d failed logins from %s", g.N, g.Remote)
	switch n := len(g.Names); {
	case n == 1:
		b.WriteString(" on " + g.Names[0])
	case n > 1:
		fmt.Fprintf(&b, " on %d devices (%s)", n, short(g.Names, 3))
	}
	fmt.Fprintf(&b, " in %d minutes", int(window.Minutes()))
	if len(g.Actors) > 0 {
		b.WriteString(", as " + short(g.Actors, 5))
	}
	e.Summary = b.String()
	return e
}

// short joins the first max items and says how many more there are.
func short(xs []string, max int) string {
	if len(xs) <= max {
		return strings.Join(xs, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(xs[:max], ", "), len(xs)-max)
}
