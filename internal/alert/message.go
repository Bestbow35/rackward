package alert

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

const maxListed = 8

// affected lists what an incident's alerts were about, apart from its roots,
// one entry per subject, in arrival order.
func affected(in *store.Incident, g *Graph) []string {
	roots := map[string]bool{}
	for _, r := range in.Roots {
		roots[r] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, a := range in.Alerts {
		if roots[a.Subject] || seen[a.Subject] || a.State == store.AlertDropped {
			continue
		}
		seen[a.Subject] = true
		out = append(out, g.Name(a.Subject))
	}
	return out
}

// started is when the trouble began: the earliest alert that joined the
// incident (the incident itself opens after the fresh look).
func started(in *store.Incident) time.Time {
	t := in.OpenedAt
	for _, a := range in.Alerts {
		if a.State != store.AlertDropped && !a.CreatedAt.IsZero() && a.CreatedAt.Before(t) {
			t = a.CreatedAt
		}
	}
	return t
}

// counted says how many of each kind of thing: "36 services", "2 services and 1 link".
func counted(in *store.Incident) string {
	roots := map[string]bool{}
	for _, r := range in.Roots {
		roots[r] = true
	}
	seen := map[string]bool{}
	n := map[string]int{}
	for _, a := range in.Alerts {
		if roots[a.Subject] || seen[a.Subject] || a.State == store.AlertDropped {
			continue
		}
		seen[a.Subject] = true
		switch {
		case isService(a.Subject):
			n["service"]++
		case isLink(a.Subject):
			n["link"]++
		default:
			n["device"]++
		}
	}
	var parts []string
	for _, k := range []string{"service", "device", "link"} {
		if n[k] > 0 {
			parts = append(parts, plural(n[k], k, k+"s"))
		}
	}
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

func list(names []string) string {
	if len(names) <= maxListed {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:maxListed], ", ") + fmt.Sprintf(" (+%d more)", len(names)-maxListed)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func clock(t time.Time) string { return t.Local().Format("15:04:05 MST") }

func link(base string, in *store.Incident) string {
	if base == "" {
		return ""
	}
	return fmt.Sprintf("%s/#/alerts/%d", strings.TrimSuffix(base, "/"), in.ID)
}

// problemMessage is the first message about an incident.
func problemMessage(in *store.Incident, g *Graph, base string) (title, body string) {
	switch {
	case in.Notice:
		title = in.Title
	case in.Warning:
		if title = in.Title; in.Cause != "" {
			title += ": " + in.Cause
		}
	default:
		title = "DOWN: " + in.Title
	}
	var b strings.Builder
	if in.Cause != "" && !in.Warning {
		b.WriteString(in.Cause)
		b.WriteString("\n")
	}
	if names := affected(in, g); len(names) > 0 {
		fmt.Fprintf(&b, "Affected so far: %s: %s\n", counted(in), list(names))
	}
	if !in.Notice {
		fmt.Fprintf(&b, "Since %s.\n", clock(started(in)))
	}
	if l := link(base, in); l != "" {
		b.WriteString(l)
	}
	return title, strings.TrimSpace(b.String())
}

// recoveryMessage is the last one: the root cause cleared.
func recoveryMessage(in *store.Incident, g *Graph, base string, now time.Time) (title, body string) {
	title = "RESOLVED: " + in.Title
	var b strings.Builder
	if in.Warning {
		title = "FINE AGAIN: " + g.Name(in.Key)
		if g.healthOf(in.Key) == "" {
			title = "NO LONGER REPORTED: " + g.Name(in.Key)
			b.WriteString("Removed, replaced, or its source is gone. ")
		}
		fmt.Fprintf(&b, "It needed a look for %s.\n%s", lasting(cmp.Or(in.ClearedAt, now).Sub(started(in))), link(base, in))
		return title, strings.TrimSpace(b.String())
	}
	end := in.ClearedAt
	if end.IsZero() {
		end = now
	}
	removed := len(in.Roots) > 0 && !slices.ContainsFunc(in.Roots, func(k string) bool { return !g.removed(k) })
	gone := len(in.Roots) > 0 && !slices.ContainsFunc(in.Roots, func(k string) bool { return !g.removed(k) && !g.uncheckable(k) })
	lost := len(in.Roots) > 0 && !slices.ContainsFunc(in.Roots, func(k string) bool { return !isDevice(k) || !g.lostSight(deviceOf(k)) })
	switch {
	case removed:
		b.WriteString("Removed from the inventory: there is nothing left to watch.\n")
	case gone:
		b.WriteString("Not back: what it ran on is gone, so it is no longer checked.\n")
	case lost:
		b.WriteString("Not known to be back: nothing behind it answers, and too little is still checked there to tell.\n")
	default:
		fmt.Fprintf(&b, "Back after %s.\n", end.Sub(started(in)).Round(time.Second))
	}
	for _, n := range in.Notifications {
		if n.Kind == store.NotifyProblem && n.Again == "" && n.State == store.NotifySent && n.Title != "DOWN: "+in.Title {
			fmt.Fprintf(&b, "First reported as %q.\n", strings.TrimPrefix(n.Title, "DOWN: "))
			break
		}
	}
	for _, k := range in.Roots {
		if isHealth(k) && g.healthOf(k) == model.HealthWarning {
			fmt.Fprintf(&b, "Still needs a look: %s: %s\n", g.Name(k), g.why(k))
		}
	}
	switch names := affected(in, g); {
	case in.Note != "":
		b.WriteString(in.Note + "\n")
	case removed, gone, lost:
	case len(names) == 1:
		fmt.Fprintf(&b, "The %s it affected is back too.\n", counted(in)[2:])
	case len(names) > 1:
		fmt.Fprintf(&b, "All %s it affected are back too.\n", counted(in))
	}
	if l := link(base, in); l != "" {
		b.WriteString(l)
	}
	return title, strings.TrimSpace(b.String())
}

// TestMessage is what the test button sends.
func TestMessage(base string) (title, body string) {
	body = "Test message from Rackward. If you can read this, the target works."
	if base != "" {
		body += "\n" + strings.TrimSuffix(base, "/") + "/#/alerts"
	}
	return "Rackward test", body
}

// ReleaseMessage says that a newer Rackward is out (decision 0047). between is
// how many other releases came out since the one that runs (decision 0177).
func ReleaseMessage(running, newest string, between int, notes, base string) (title, body string) {
	body = "Rackward " + newest + " is available. This installation runs " + running + "."
	if between > 0 {
		body += fmt.Sprintf(" %d releases came out since; an update goes straight to the newest.", between+1)
	}
	if notes != "" {
		body += "\nWhat's new: " + notes
	}
	if base != "" {
		body += "\nHow to update: " + strings.TrimSuffix(base, "/") + "/#/about"
	} else {
		body += "\nHow to update: open Rackward's About page."
	}
	return "Rackward " + newest + " is available", body
}
