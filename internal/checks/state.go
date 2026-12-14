package checks

import (
	"math"
	"sort"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// FailAfter is how many failures in a row turn a check down (plan §8).
const FailAfter = 3

// Statuses a check can be in (the check table's CHECK constraint lists the same).
// Up, down and unknown are the words a device's model.Status uses.
const (
	StatusUnknown = string(model.StatusUnknown) // not checked yet
	StatusUp      = string(model.StatusUp)
	StatusDown    = string(model.StatusDown)
	StatusPaused  = "paused" // disabled, or its device is gone: not checked
)

// State is a check's running state.
type State struct {
	Status string
	Fails  int       // consecutive failures
	Since  time.Time // when Status last changed
}

// Transition is what a result changed.
type Transition int

// Transitions.
const (
	NoChange   Transition = iota
	WentDown              // the FailAfter-th failure in a row: service_down
	CameBackUp            // first success after being down: service_up
)

// Next applies one result. A success clears the failure count at once; a
// down check is up again after one success. Before FailAfter failures, a
// failing check keeps its status (an up service stays up through 1–2 blips).
func Next(prev State, r Result, now time.Time) (State, Transition) {
	next := prev
	if next.Status == "" || next.Status == StatusPaused {
		next.Status = StatusUnknown
	}
	if r.OK {
		next.Fails = 0
		switch next.Status {
		case StatusDown:
			next.Status, next.Since = StatusUp, now
			return next, CameBackUp
		case StatusUnknown:
			next.Status, next.Since = StatusUp, now
		}
		return next, NoChange
	}
	next.Fails++
	if next.Fails >= FailAfter && next.Status != StatusDown {
		next.Status, next.Since = StatusDown, now
		return next, WentDown
	}
	return next, NoChange
}

// Due reports whether a check should run now. A failing check that isn't down
// yet is retried after retry instead of interval, so a stopped service is
// reported down in about interval + 2×retry, not 3×interval (decision 0011).
func Due(last time.Time, st State, interval, retry time.Duration, now time.Time) bool {
	if last.IsZero() {
		return true
	}
	wait := interval
	if st.Fails > 0 && st.Status != StatusDown && retry > 0 && retry < interval {
		wait = retry
	}
	return !now.Before(last.Add(wait))
}

// P95 is the 95th percentile (nearest rank) of latencies, in ms; NaN if none.
func P95(ms []float64) float64 {
	if len(ms) == 0 {
		return math.NaN()
	}
	s := append([]float64(nil), ms...)
	sort.Float64s(s)
	rank := int(math.Ceil(0.95*float64(len(s)))) - 1
	return s[max(rank, 0)]
}
