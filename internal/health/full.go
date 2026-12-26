package health

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// FullIn says when something will be full (decision 0133): "full in about
// 3 weeks". The reason, the API and the pages all use this one text.
func FullIn(d time.Duration) string {
	const day = 24 * time.Hour
	days := d.Hours() / 24
	n, unit := 0.0, ""
	switch {
	case d < day:
		return "full within a day"
	case d < 14*day:
		n, unit = days, "day"
	case d < 60*day:
		n, unit = days/7, "week"
	default:
		n, unit = days/30.44, "month"
	}
	if n = math.Round(n); n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("full in about %.0f %s", n, unit)
}

// IsFullIn reports whether a reason is one FullIn made.
func IsFullIn(reason string) bool {
	return strings.HasPrefix(reason, "full in about ") || reason == "full within a day"
}

// FullWhy is what a forecast rests on: "1.5 % more a day over the last 30 days".
func FullWhy(f *model.Forecast) string {
	p := fmt.Sprintf("%.1f", f.PerDay)
	if f.PerDay < 0.95 {
		p = fmt.Sprintf("%.2g", f.PerDay)
	}
	return fmt.Sprintf("%s %% more a day over the last %d days", strings.TrimSuffix(p, ".0"), f.Days)
}
