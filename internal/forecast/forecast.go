// Package forecast works out when a pool, storage or filesystem will be full,
// from how full it was each day (decision 0133). Pure: no I/O, no clock.
//
// It draws a straight line through the last 30 days. Two things would bend
// that line and are taken out first: a clean-up (the line starts again after
// it) and one big copy (the days before it are raised by it).
package forecast

import (
	"slices"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

const (
	day = 24 * time.Hour

	// Window is how far back it looks.
	Window = 30 * day
	// minDays: fewer readings, or less time between the first and the last, say nothing yet.
	minDays = 7
	// cleanup: a drop of more than this share of the size between two readings.
	cleanup = 0.10
	// bigCopy: one step that is more than this share of the whole growth.
	bigCopy = 0.50
	// flat: growing by less than this share of the size in a Window is not growing.
	flat = 0.005
	// horizon: further away than this isn't worth a word.
	horizon = 730 * day
)

// Of is when it will be full, nil when it isn't growing, there are too few
// days, or it is too far away to say. Days may be in any order; the newest one
// of each day counts.
func Of(days []model.StorageDay) *model.Forecast {
	days = latest(days)
	if len(days) == 0 {
		return nil
	}
	newest := days[len(days)-1]
	// In bytes when every day has them: a disk that was made bigger then moves the date and doesn't bend the line.
	size, level := 100.0, func(d model.StorageDay) float64 { return d.UsedPct }
	if !slices.ContainsFunc(days, func(d model.StorageDay) bool { return d.Total <= 0 }) {
		size, level = float64(newest.Total), func(d model.StorageDay) float64 { return float64(d.Used) }
	}
	x, y := make([]float64, len(days)), make([]float64, len(days))
	for i, d := range days {
		x[i], y[i] = d.Day.Sub(days[0].Day).Hours()/24, level(d)
	}
	for i := len(y) - 1; i > 0; i-- {
		if y[i-1]-y[i] > cleanup*size {
			x, y = x[i:], y[i:]
			break
		}
	}
	n := len(y)
	if n < minDays || x[n-1]-x[0] < minDays {
		return nil
	}
	left := size - y[n-1]
	evenOut(y)
	perDay := slope(x, y)
	if left <= 0 || perDay*Window.Hours()/24 < flat*size {
		return nil
	}
	in := left / perDay // days
	if in > horizon.Hours()/24 {
		return nil
	}
	return &model.Forecast{FullAt: newest.Day.Add(time.Duration(in * float64(day))), PerDay: perDay / size * 100, Days: n}
}

// latest are the days inside the Window, in order, one of each day.
func latest(days []model.StorageDay) []model.StorageDay {
	days = slices.Clone(days)
	slices.SortStableFunc(days, func(a, b model.StorageDay) int { return a.Day.Compare(b.Day) })
	var out []model.StorageDay
	for _, d := range days {
		if days[len(days)-1].Day.Sub(d.Day) >= Window {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Day.Equal(d.Day) {
			out[n-1] = d
			continue
		}
		out = append(out, d)
	}
	return out
}

// evenOut raises every earlier level by the one step that is most of the
// growth: something big copied once says nothing about every day. Once only.
func evenOut(y []float64) {
	at, step := 0, 0.0
	for i := 1; i < len(y); i++ {
		if d := y[i] - y[i-1]; d > step {
			at, step = i, d
		}
	}
	if step > bigCopy*(y[len(y)-1]-y[0]) {
		for i := range at {
			y[i] += step
		}
	}
}

// slope is the least-squares line's.
func slope(x, y []float64) float64 {
	var mx, my, a, b float64
	for i := range x {
		mx += x[i] / float64(len(x))
		my += y[i] / float64(len(y))
	}
	for i := range x {
		a += (x[i] - mx) * (y[i] - my)
		b += (x[i] - mx) * (x[i] - mx)
	}
	if b == 0 {
		return 0
	}
	return a / b
}
