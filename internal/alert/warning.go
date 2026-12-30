package alert

import (
	"cmp"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// A warning (health_warning) is told at once, like a notice, but stays open
// until what it is about is fine again (decision 0173). It never joins a
// problem and no problem joins it: something that works isn't a root cause.

// quietLook is how often a loop with nothing but open warnings looks at them.
const quietLook = time.Minute

// goneFor: an item that is missing may only be missing from one reading.
const goneFor = time.Hour

// growAgain: a count that grows (bad sectors) is told at most this often.
const growAgain = 24 * time.Hour

// IsWarning: the kind opens a warning.
func IsWarning(k model.EventKind) bool { return k == model.EventHealthWarning }

// healthOf is a health item's, "" when it isn't reported any more.
func (g *Graph) healthOf(key string) model.HealthStatus {
	if h := g.health[key]; h != nil {
		return h.Status
	}
	return ""
}

// needsLook: the item is still in the state a warning is about, or a worse one.
func (g *Graph) needsLook(key string) bool {
	return g.healthOf(key).Rank() >= model.HealthWarning.Rank()
}

// mustWait: the item needs a look, but it is told when the device is back, if it
// still holds then. Its machine is down, which says enough (a USB device), or
// it is off on purpose.
func (g *Graph) mustWait(key string) bool {
	h := g.attachedTo(healthDevice(key))
	return g.needsLook(key) && (g.offOnPurpose(key) || h != "" && g.look(DeviceKey(h)).Down)
}

// closing: the machine a USB device is plugged into is back, and its alert is
// about to say so. That goes first: messages of one step go out in any order.
// An alert that stays open for something else that is down isn't waited for.
func (w *working) closing(g *Graph, key string) bool {
	h := g.attachedTo(healthDevice(key))
	return h != "" && slices.ContainsFunc(w.incs, func(in *store.Incident) bool {
		return !in.Warning && !in.Notice && in.State != store.IncidentResolved && slices.Contains(in.Roots, DeviceKey(h)) &&
			!slices.ContainsFunc(in.Roots, func(k string) bool { return g.Check(k).Down })
	})
}

// warning finds or opens the incident of a warning, one per health item. nil:
// it was over before it was looked at.
func (l *Loop) warning(w *working, g *Graph, a *store.Alert) (*store.Incident, error) {
	for _, in := range w.incs {
		if in.Warning && in.State != store.IncidentResolved && in.Key == a.Subject {
			return in, nil
		}
	}
	if !g.needsLook(a.Subject) {
		return nil, nil
	}
	in := &store.Incident{Key: a.Subject, Title: g.Name(a.Subject) + " needs a look", Cause: g.why(a.Subject), Warning: true,
		State: store.IncidentOpen, OpenedAt: w.now, Roots: []string{a.Subject}, Covers: []string{a.Subject}, DeviceID: healthDevice(a.Subject)}
	id, err := l.Store.CreateIncident(w.ctx, *in)
	if err != nil {
		return nil, err
	}
	in.ID = id
	w.incs = append(w.incs, in)
	return in, nil
}

// why is a health item's reasons, "" when there is nothing to say.
func (g *Graph) why(key string) string {
	if h := g.health[key]; h != nil && len(h.Reasons) > 0 {
		return health.Summary(&h.Health)
	}
	return ""
}

// trackWarning closes a warning once its item has been fine for RecoveryWait,
// and at two readings in a row, or gone for an hour: one that comes and goes
// is one warning. So is one about a printer that is off on purpose.
func (l *Loop) trackWarning(w *working, g *Graph, in *store.Incident) error {
	if g.needsLook(in.Key) && !g.offOnPurpose(in.Key) {
		why := g.why(in.Key)
		if in.State == store.IncidentOpen && in.Cause == why {
			return nil
		}
		in.State, in.ClearedAt, in.Cause = store.IncidentOpen, time.Time{}, why
		w.changed = true
		return l.Store.UpdateIncident(w.ctx, *in)
	}
	if g.healthOf(in.Key) == model.HealthUnknown {
		return nil // can't tell isn't fine
	}
	if in.State == store.IncidentOpen {
		in.State, in.ClearedAt = store.IncidentRecovering, w.now
		w.changed = true
		return l.Store.UpdateIncident(w.ctx, *in)
	}
	wait := l.RecoveryWait
	if h := g.health[in.Key]; h == nil {
		wait = max(wait, goneFor)
	} else if !h.ReadAt.After(in.ClearedAt) {
		return nil // health is read every quarter of an hour or so: one good reading isn't "over"
	}
	if w.now.Sub(in.ClearedAt) < wait {
		return nil
	}
	for i := range in.Alerts {
		if a := &in.Alerts[i]; a.RecoveredAt.IsZero() && a.State != store.AlertDropped {
			a.RecoveredAt = in.ClearedAt
			if err := l.Store.UpdateAlert(w.ctx, *a); err != nil {
				return err
			}
		}
	}
	return l.resolve(w, g, in, true)
}

// toldApart: a problem of its own says that the item is degraded, or is about to.
func (w *working) toldApart(key string) bool {
	about := func(a store.Alert) bool {
		return a.Subject == key && IsProblem(model.EventKind(a.Kind)) && a.State != store.AlertDropped
	}
	for _, in := range w.incs {
		if !in.Warning && !in.Notice && in.State != store.IncidentResolved && slices.ContainsFunc(in.Alerts, about) {
			return true
		}
	}
	return slices.ContainsFunc(w.pending, about)
}

// --- getting worse ---

var (
	reNumber = regexp.MustCompile(`\d+(?:[.,]\d+)?`)
	// Times count down and change their unit: "in 2 days", "in 40 h".
	reUnit   = regexp.MustCompile(`# (?:days?|h|min)\b`)
	rePlural = regexp.MustCompile(`([a-z]{3,})s\b`)
	reCounts = regexp.MustCompile(`(?i)error|sector|defect|missing|failed`)
)

// reasonKey is a reason without what changes from one reading to the next, and
// how much it counts (0 unless it counts something that is broken).
func reasonKey(reason string) (key string, n float64) {
	if health.IsFullIn(reason) {
		return "full in", 0
	}
	if reCounts.MatchString(reason) {
		for _, x := range reNumber.FindAllString(reason, -1) {
			v, _ := strconv.ParseFloat(strings.ReplaceAll(x, ",", ""), 64)
			n += v
		}
	}
	key = reUnit.ReplaceAllString(reNumber.ReplaceAllString(strings.ToLower(reason), "#"), "#")
	return strings.TrimSpace(rePlural.ReplaceAllString(key, "$1")), n
}

const degradedKey = "degraded"

// trouble is what is known now about each root of an incident: for a disk or a
// pool its reasons, for a warning also that it became a problem.
func (w *working) trouble(g *Graph, in *store.Incident) store.Told {
	now := store.Told{}
	for _, k := range in.Roots {
		h := g.health[k]
		degraded := in.Warning && h != nil && h.Status == model.HealthDegraded
		if degraded && w.toldApart(k) {
			continue // the problem says it
		}
		m := map[string]float64{}
		now[k] = m
		if h == nil {
			continue
		}
		if degraded {
			m[degradedKey] = 0
		}
		// Only what these say is known to be about broken parts; the words of
		// an app or a sensor change without it getting worse.
		if (h.Kind == model.HealthDisk || h.Kind == model.HealthPool) && h.Status.Rank() >= model.HealthWarning.Rank() {
			for _, r := range h.Reasons {
				key, n := reasonKey(r)
				m[key] = math.Max(m[key], n)
			}
		}
	}
	return now
}

// worse tells again about a problem that got worse since the last message: a
// disk with another fault or more bad sectors, a pool that lost one more disk.
// What was acknowledged was less than this, so that ends.
func (l *Loop) worse(w *working, g *Graph) error {
	for _, in := range w.incs {
		if in.Notice || in.State != store.IncidentOpen {
			continue
		}
		now := w.trouble(g, in)
		told, first := in.Told, in.Told == nil
		if first {
			told = store.Told{}
		}
		lately := w.now.Sub(cmp.Or(lastSent(in, ""), in.OpenedAt)) < growAgain
		worse, news := false, first
		for k, reasons := range now {
			was, known := told[k]
			if !known {
				// It joined after the message. The first minutes of a problem
				// are one message, unless somebody already said they know.
				worse = worse || !first && !in.AckedAt.IsZero()
				told[k], news = reasons, true
				continue
			}
			for r, n := range reasons {
				had, ok := was[r]
				switch {
				case !ok:
				case n > had && !lately:
				default:
					continue
				}
				was[r], worse, news = n, true, true
			}
		}
		if !news {
			continue
		}
		in.Told = told
		if worse {
			if len(in.Roots) == 1 && isHealth(in.Key) {
				in.Cause = g.why(in.Key)
			}
			if !in.AckedAt.IsZero() {
				if err := l.Store.Acknowledge(w.ctx, in.ID, "", time.Time{}); err != nil {
					return err
				}
				in.AckedAt, in.AckedBy = time.Time{}, ""
			}
			w.changed = true
		}
		if err := l.Store.UpdateIncident(w.ctx, *in); err != nil {
			return err
		}
		if !worse {
			continue
		}
		l.Log.Info("incident got worse", "id", in.ID, "title", in.Title, "cause", in.Cause)
		by := l.tellers(in)
		for _, t := range slices.Sorted(maps.Keys(by)) {
			if lastSent(in, t).IsZero() || waiting(in, t) {
				continue // the message that is on its way says what is known when it leaves
			}
			if err := l.tellAgain(w, in, by[t].Name, t, store.AgainWorse); err != nil {
				return err
			}
		}
	}
	return nil
}

// tellers are the targets of an incident and, for each, the rule that sends
// there: the one that reminds most often, if any does.
func (l *Loop) tellers(in *store.Incident) map[string]Rule {
	by := map[string]Rule{}
	for _, a := range in.Alerts {
		r, ok := l.rule(a.Rule)
		if !ok || a.State == store.AlertDropped || !a.RecoveredAt.IsZero() {
			continue
		}
		for _, t := range r.Notify {
			if cur, ok := by[t]; !ok || r.Remind > 0 && (cur.Remind <= 0 || r.Remind < cur.Remind) {
				by[t] = r
			}
		}
	}
	return by
}

// lastSent is when the last message about the problem arrived at a target ("" = at any).
func lastSent(in *store.Incident, target string) time.Time {
	var last time.Time
	for _, n := range in.Notifications {
		if n.Kind == store.NotifyProblem && n.State == store.NotifySent && (target == "" || n.Target == target) && n.SentAt.After(last) {
			last = n.SentAt
		}
	}
	return last
}

// waiting: a message about the problem is still on its way to the target.
func waiting(in *store.Incident, target string) bool {
	return slices.ContainsFunc(in.Notifications, func(n store.Notification) bool {
		return n.Kind == store.NotifyProblem && n.State == store.NotifyQueued && n.Target == target
	})
}

// tellAgain queues one more message about an open problem.
func (l *Loop) tellAgain(w *working, in *store.Incident, rule, target, again string) error {
	n := &store.Notification{IncidentID: in.ID, Rule: rule, Target: target, Kind: store.NotifyProblem, Again: again,
		State: store.NotifyQueued, Due: w.now, CreatedAt: w.now}
	id, err := l.Store.AddNotification(w.ctx, *n)
	if err != nil {
		return err
	}
	n.ID = id
	in.Notifications = append(in.Notifications, *n)
	w.queued = append(w.queued, n)
	w.changed = true
	return nil
}

// remind tells again about each problem that is still there, where the rule
// asks for it. The time runs from the last message that arrived, so it
// survives a restart; an acknowledged problem is left alone.
func (l *Loop) remind(w *working, g *Graph) error {
	for _, in := range w.incs {
		if in.Notice || in.State != store.IncidentOpen || !in.AckedAt.IsZero() {
			continue
		}
		if in.Warning && g.healthOf(in.Key) == model.HealthDegraded && w.toldApart(in.Key) {
			continue // the problem does it
		}
		by := l.tellers(in)
		for _, t := range slices.Sorted(maps.Keys(by)) {
			last := lastSent(in, t)
			if by[t].Remind <= 0 || last.IsZero() || w.now.Sub(last) < by[t].Remind || waiting(in, t) {
				continue
			}
			if err := l.tellAgain(w, in, by[t].Name, t, store.AgainReminder); err != nil {
				return err
			}
		}
	}
	return nil
}
