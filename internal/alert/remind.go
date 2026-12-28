package alert

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/store"
)

// Reminders of a problem that is still there (decision 0173). Off unless asked
// for: one message per problem is the rule.
const (
	MinRemind = time.Hour
	MaxRemind = 30 * 24 * time.Hour
)

func checkRemind(s int) error {
	if d := time.Duration(s) * time.Second; s != 0 && (d < MinRemind || d > MaxRemind) {
		return errors.New("reminders: every 1 hour to 30 days, or 0 for none")
	}
	return nil
}

// Reminds: the topic has problems or warnings, which stay open until they are
// over. News is told once.
func (t *Topic) Reminds() bool {
	return !t.Own && (slices.ContainsFunc(t.Kinds, IsProblem) || slices.ContainsFunc(t.Kinds, IsWarning))
}

// causeNow is what is known about the roots now: a problem that got worse or
// lasts for days isn't what it was when it began.
func causeNow(in *store.Incident, g *Graph) string {
	var parts []string
	for _, k := range in.Roots {
		if why := g.why(k); isHealth(k) && why != "" && g.needsLook(k) {
			if len(in.Roots) > 1 {
				why = g.Name(k) + ": " + why
			}
			parts = append(parts, why)
		}
	}
	if len(parts) == 0 {
		return in.Cause
	}
	return list(parts)
}

// againMessage says that a problem is still there, or got worse.
func againMessage(in *store.Incident, g *Graph, again, base string, now time.Time) (title, body string) {
	var b strings.Builder
	cause := causeNow(in, g)
	switch {
	case again == store.AgainWorse:
		title = "WORSE: " + in.Title
	case in.Warning:
		title = "REMINDER: " + in.Title
	default:
		title = "STILL DOWN: " + in.Title
	}
	if in.Warning && cause != "" {
		title += ": " + cause
	} else if cause != "" {
		b.WriteString(cause + "\n")
	}
	if names := affected(in, g); len(names) > 0 {
		fmt.Fprintf(&b, "Affected: %s: %s\n", counted(in), list(names))
	}
	at := started(in)
	fmt.Fprintf(&b, "For %s now, since %s.\n", lasting(now.Sub(at)), at.Local().Format("Mon 2 Jan 15:04 MST"))
	l := link(base, in)
	if again == store.AgainReminder {
		b.WriteString("To stop these reminders, acknowledge it")
		if l == "" {
			b.WriteString(" on the Alerts page.")
		} else {
			b.WriteString(": ")
		}
	}
	b.WriteString(l)
	return title, strings.TrimSpace(b.String())
}

// lasting is a long time in its two largest units: "2 days 5 h", "6 h 10 min".
func lasting(d time.Duration) string {
	d = d.Round(time.Minute)
	days, h, m := int(d/(24*time.Hour)), int(d/time.Hour)%24, int(d/time.Minute)%60
	switch {
	case days > 0 && h > 0:
		return fmt.Sprintf("%s %d h", plural(days, "day", "days"), h)
	case days > 0:
		return plural(days, "day", "days")
	case h > 0 && m > 0:
		return fmt.Sprintf("%d h %d min", h, m)
	case h > 0:
		return fmt.Sprintf("%d h", h)
	}
	return fmt.Sprintf("%d min", m)
}
