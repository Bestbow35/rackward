package health

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestFullIn(t *testing.T) {
	const day = 24 * time.Hour
	for d, want := range map[time.Duration]string{
		-day:          "full within a day",
		5 * time.Hour: "full within a day",
		day:           "full in about 1 day",
		9 * day:       "full in about 9 days",
		14 * day:      "full in about 2 weeks",
		24 * day:      "full in about 3 weeks",
		59 * day:      "full in about 8 weeks",
		60 * day:      "full in about 2 months",
		244 * day:     "full in about 8 months",
	} {
		if got := FullIn(d); got != want || !IsFullIn(got) {
			t.Errorf("%s: %q, want %q", d, got, want)
		}
	}
	if IsFullIn("90% full") {
		t.Error("a fill level isn't a forecast")
	}
	for perDay, want := range map[float64]string{1.5: "1.5 % more a day over the last 30 days", 2: "2 % more a day over the last 30 days",
		0.17: "0.17 % more a day over the last 30 days", 0.021: "0.021 % more a day over the last 30 days"} {
		if got := FullWhy(&model.Forecast{PerDay: perDay, Days: 30}); got != want {
			t.Errorf("%g: %q, want %q", perDay, got, want)
		}
	}
}
