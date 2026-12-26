package forecast

import (
	"math"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

var day0 = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

// series is one level a day for n days, of a disk of size(d).
func series(n int, level, size func(d float64) float64) []model.StorageDay {
	var out []model.StorageDay
	for i := range n {
		d := float64(i)
		u, t := level(d), size(d)
		out = append(out, model.StorageDay{Day: day0.AddDate(0, 0, i), UsedPct: u / t * 100, Used: int64(u * 1e9), Total: int64(t * 1e9)})
	}
	return out
}

func hundred(float64) float64 { return 100 }

func TestOf(t *testing.T) {
	after := func(from float64, a, b func(d float64) float64) func(float64) float64 {
		return func(d float64) float64 {
			if d < from {
				return a(d)
			}
			return b(d)
		}
	}
	line := func(a, b float64) func(float64) float64 { return func(d float64) float64 { return a + b*d } }
	for _, tc := range []struct {
		name  string
		n     int
		level func(float64) float64
		size  func(float64) float64
		days  float64 // until full; 0 = no forecast
	}{
		{"steady", 30, line(35, 1), hundred, 36},
		{"a weekly backup", 30, func(d float64) float64 { return 40 + 5*math.Floor(d/7) }, hundred, 57},
		{"one big copy", 30, after(15, line(40, 0), line(60, 0)), hundred, 0},
		{"growing, and one big copy", 30, after(15, line(40, 0.3), line(60, 0.3)), hundred, 110},
		{"a clean-up", 30, after(19, line(55, 0.5), line(11, 1)), hundred, 60},
		{"a clean-up five days ago", 30, after(25, line(60, 0.5), line(5, 1)), hundred, 0},
		{"too new", 7, line(50, 1), hundred, 0},
		{"shrinking", 30, line(60, -0.3), hundred, 0},
		{"a bigger disk", 30, line(50, 0.8), after(16, hundred, line(200, 0)), 158.5},
		{"full already", 30, line(71, 1), hundred, 0},
		{"over two years", 30, line(20, 0.05), hundred, 0},
		{"next to nothing", 30, line(50, 0.01), hundred, 0},
	} {
		days := series(tc.n, tc.level, tc.size)
		f := Of(days)
		got := 0.0
		if f != nil {
			got = f.FullAt.Sub(days[len(days)-1].Day).Hours() / 24
		}
		if math.Abs(got-tc.days) > 0.6 {
			t.Errorf("%s: full in %.1f days, want %g (%+v)", tc.name, got, tc.days, f)
		}
	}
}

// Percentages only, missing days, days out of order and older ones than the window.
func TestOfPercentAndGaps(t *testing.T) {
	var days []model.StorageDay
	for i := 59; i >= 0; i-- {
		if i%5 == 3 {
			continue
		}
		u := 20.0 // two months ago: flat, and out of the window
		if i >= 30 {
			u = 35 + float64(i-30)
		}
		days = append(days, model.StorageDay{Day: day0.AddDate(0, 0, i), UsedPct: u})
	}
	f := Of(days)
	if f == nil || math.Abs(f.PerDay-1) > 0.001 || f.Days != 24 || math.Round(f.FullAt.Sub(day0.AddDate(0, 0, 59)).Hours()/24) != 36 {
		t.Fatalf("%+v", f)
	}
	if Of(nil) != nil {
		t.Error("nothing known, yet a forecast")
	}
}
