// Package alert turns events into notifications (plan §8, decision 0013):
// rules pick events, dependency suppression finds one root cause for many
// problems, and each root cause gets one message per target and one recovery
// message when it clears.
//
// The flow for a problem event (service_down, guest_stopped, link_down…):
//  1. Every rule that matches it records a pending alert. Rackward asks for a
//     collection cycle and re-runs the checks on the same host, so the root
//     cause is decided on a fresh look (a VM shows as stopped, a switch port
//     as down) rather than on minutes-old inventory.
//  2. Once that look is in (or CycleWait passed), the dependency chain
//     service → device → host → uplink → upstream switch… is walked, and the
//     topmost thing that is down is the root cause. An alert joins an open
//     incident that already covers that root; otherwise it opens one. Problems
//     under the same host or device that arrive within the group window join
//     the same incident too.
//  3. An incident's first message goes out GroupWait after it opened, once per
//     target, unless a rule's cooldown for the same thing is still running
//     (then it waits; if the problem clears first, nothing is sent).
//  4. When every root of an incident is up again and everything it took down
//     is back (or RecoveryWait passed), it is resolved, and each target that
//     got the problem message gets one recovery message.
package alert

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

// Store is what the alert loop needs from the database.
type Store interface {
	LoadState(ctx context.Context) (*diff.State, error)
	Services(ctx context.Context) ([]store.Service, error)
	LoadMedia(ctx context.Context) (*store.MediaState, error)
	EventsAfter(ctx context.Context, id int64, limit int) ([]model.Event, error)
	LastEvent(ctx context.Context) (int64, error)
	AlertCursor(ctx context.Context) (id int64, ok bool, err error)
	AddAlertsThrough(ctx context.Context, as []store.Alert, through int64) error
	AddAlerts(ctx context.Context, as []store.Alert) ([]store.Alert, error)
	UpdateAlert(ctx context.Context, a store.Alert) error
	CreateIncident(ctx context.Context, in store.Incident) (int64, error)
	UpdateIncident(ctx context.Context, in store.Incident) error
	AddNotification(ctx context.Context, n store.Notification) (int64, error)
	UpdateNotification(ctx context.Context, n store.Notification) error
	LastProblemSent(ctx context.Context, rule string, incidentID int64) (time.Time, error)
	LiveAlerts(ctx context.Context) (*store.LiveAlerts, error)
	Acknowledge(ctx context.Context, id int64, by string, at time.Time) error
}

// Defaults.
const (
	DefaultSettle    = 15 * time.Second // re-run checks get this long before a root cause is decided
	DefaultCycleWait = 90 * time.Second // the longest a problem waits for a fresh collection cycle
	DefaultTick      = 5 * time.Second
	// groupWindow: an open incident absorbs problems under the same host or
	// device for this long after it opened (one message for a host shutting
	// down guest by guest).
	groupWindow = 5 * time.Minute
	recheckGap  = 30 * time.Second
	// A message that couldn't be sent is tried again as long as its incident is
	// open; a recovery or a notice for giveUpAfter (decision 0131).
	giveUpAfter = 24 * time.Hour
	// catchUp: events missed while Rackward was off alert only this long after
	// they happened.
	catchUp    = 24 * time.Hour
	eventBatch = 500
	// unlistedWait: the longest a problem waits to learn whether its guest or
	// app was deleted (decision 0124); after it, it is told like any other.
	unlistedWait = 5 * time.Minute
)

// retryIn is the pause after a message's nth failed attempt: a minute twice,
// then twice as long each time, up to half an hour.
func retryIn(attempts int) time.Duration {
	return min(time.Minute<<min(max(attempts-2, 0), 5), 30*time.Minute)
}

// Loop runs the alert engine.
type Loop struct {
	Store   Store
	Rules   []Rule
	Targets map[string]string // config.yaml targets: name → shoutrrr URL
	// TargetStore + Box: targets added in the UI, URLs sealed (decision 0015). Optional.
	TargetStore TargetStore
	Box         *secret.Box
	// RuleStore: rules added in the app (decision 0027). Optional.
	RuleStore RuleStore
	// ChoiceStore keeps what was chosen on the Alerts page (decision 0122). Optional.
	ChoiceStore ChoiceStore
	Sender      Sender

	GroupWait    time.Duration
	RecoveryWait time.Duration
	Settle       time.Duration
	CycleWait    time.Duration
	Tick         time.Duration

	// Trigger asks for a collection cycle now (scheduler.Trigger). Optional.
	Trigger func()
	// Recheck asks the check loop to run these checks now. Optional.
	Recheck func(checkIDs []int64)
	BaseURL string // server.base_url, for links in messages
	Log     *slog.Logger
	// Changed is called after a step that changed alert state (SSE). Optional.
	Changed func()
	Now     func() time.Time

	once      sync.Once
	mu        sync.Mutex // guards oldest, lastCycle, cycles, rechecked
	oldest    int64      // the first event published before the cursor was known
	cursor    int64      // the last event matched against the rules (guarded by step)
	begun     bool       // cursor is known (guarded by step)
	lastCycle time.Time
	cycles    int // finished since the start
	rechecked map[string]time.Time
	looked    time.Time // when open alerts were last followed, and after how many cycles (guarded by step)
	lookedAt  int
	confirmed time.Time // when confirmDeleted last asked for a cycle (guarded by step)
	active    []Rule    // config + app rules as of the last load
	wake      chan struct{}
	held      map[int64]bool // pending warnings that wait for their device, as of the last assign (guarded by step)
	step      sync.Mutex     // one step at a time
	choose    sync.Mutex     // one change of the choices at a time
}

func (l *Loop) init() {
	l.once.Do(func() {
		if l.Log == nil {
			l.Log = slog.Default()
		}
		if l.Now == nil {
			l.Now = time.Now
		}
		if l.Sender == nil {
			l.Sender = Shoutrrr{}
		}
		if l.Settle <= 0 {
			l.Settle = DefaultSettle
		}
		if l.CycleWait <= 0 {
			l.CycleWait = DefaultCycleWait
		}
		if l.Tick <= 0 {
			l.Tick = DefaultTick
		}
		if l.RecoveryWait <= 0 {
			l.RecoveryWait = 10 * time.Minute
		}
		l.rechecked = map[string]time.Time{}
		l.wake = make(chan struct{}, 1)
	})
}

func (l *Loop) poke() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// Events says that events were saved (the scheduler's and check loop's
// Publish). They are read from the store, so none is lost to an error or a
// restart (decision 0131).
func (l *Loop) Events(evs []model.Event) {
	l.init()
	if len(evs) == 0 {
		return
	}
	l.mu.Lock()
	for _, e := range evs {
		if e.ID > 0 && (l.oldest == 0 || e.ID < l.oldest) {
			l.oldest = e.ID
		}
	}
	l.mu.Unlock()
	l.poke()
}

// Begin reads how far the events were matched before the last stop. The first
// time ever, it starts with the events from now on. main calls it before
// anything saves an event; a Step does it too.
func (l *Loop) Begin(ctx context.Context) error {
	l.init()
	l.step.Lock()
	defer l.step.Unlock()
	return l.begin(ctx)
}

func (l *Loop) begin(ctx context.Context) error {
	if l.begun {
		return nil
	}
	last, err := l.Store.LastEvent(ctx)
	if err != nil {
		return err
	}
	at, ok, err := l.Store.AlertCursor(ctx)
	if err != nil {
		return err
	}
	if !ok {
		at = last
		l.mu.Lock()
		if l.oldest > 0 {
			at = min(at, l.oldest-1)
		}
		l.mu.Unlock()
		if err := l.Store.AddAlertsThrough(ctx, nil, at); err != nil {
			return err
		}
	}
	l.cursor, l.begun = min(at, last), true
	return nil
}

// CycleDone records a finished collection cycle that started at started.
func (l *Loop) CycleDone(started time.Time) {
	l.init()
	l.mu.Lock()
	if started.After(l.lastCycle) {
		l.lastCycle = started
	}
	l.cycles++
	l.mu.Unlock()
	l.poke()
}

// ChecksDone wakes the loop after a check round.
func (l *Loop) ChecksDone() {
	l.init()
	l.poke()
}

// Run steps until ctx is done: on every wake-up and every Tick.
func (l *Loop) Run(ctx context.Context) error {
	l.init()
	if len(l.loadRules(ctx)) == 0 {
		l.Log.Info("alerts: no rules yet (add them on the Alerts page); events are not sent anywhere")
	}
	t := time.NewTicker(l.Tick)
	defer t.Stop()
	for {
		if err := l.Step(ctx); err != nil && !errors.Is(err, context.Canceled) {
			l.Log.Error("alerts step failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		case <-l.wake:
		}
	}
}

// working is one step's view: the live set plus a lazily loaded graph.
type working struct {
	l       *Loop
	ctx     context.Context
	now     time.Time
	g       *Graph
	incs    []*store.Incident
	queued  []*store.Notification
	pending []store.Alert // as of assign
	changed bool
}

func (w *working) graph() (*Graph, error) {
	if w.g == nil {
		st, err := w.l.Store.LoadState(w.ctx)
		if err != nil {
			return nil, err
		}
		svcs, err := w.l.Store.Services(w.ctx)
		if err != nil {
			return nil, err
		}
		med, err := w.l.Store.LoadMedia(w.ctx)
		if err != nil {
			return nil, err
		}
		w.g = NewGraph(st, svcs, med, w.now)
	}
	return w.g, nil
}

// Step does one round: record new matches, decide root causes, track
// recoveries, deliver due messages.
func (l *Loop) Step(ctx context.Context) error {
	l.init()
	l.step.Lock()
	defer l.step.Unlock()
	w := &working{l: l, ctx: ctx, now: l.Now().UTC()}
	l.mu.Lock()
	lastCycle := l.lastCycle
	l.mu.Unlock()
	defer func() {
		if w.changed && l.Changed != nil {
			l.Changed()
		}
	}()

	// An error here doesn't hold back what is known already: the events stay
	// unread and the next step takes them.
	matchErr := l.matchNew(w)
	return errors.Join(matchErr, l.follow(w, lastCycle))
}

// matchNew matches the events saved since the last one matched.
func (l *Loop) matchNew(w *working) error {
	if err := l.begin(w.ctx); err != nil {
		return err
	}
	for {
		evs, err := l.Store.EventsAfter(w.ctx, l.cursor, eventBatch)
		if err != nil {
			return err
		}
		if len(evs) == 0 {
			return nil
		}
		through := evs[len(evs)-1].ID
		var add []store.Alert
		if len(l.loadRules(w.ctx)) > 0 {
			if add, err = l.match(w, evs); err != nil {
				return err
			}
		}
		if err := l.Store.AddAlertsThrough(w.ctx, add, through); err != nil {
			return err
		}
		l.cursor = through
		if len(add) > 0 {
			w.changed = true
			l.freshLook(w.g, add, w.now)
		}
		if len(evs) < eventBatch {
			return nil
		}
	}
}

// follow takes the open alerts, incidents and messages one step on.
func (l *Loop) follow(w *working, lastCycle time.Time) error {
	ctx := w.ctx
	live, err := l.Store.LiveAlerts(ctx)
	if err != nil {
		return err
	}
	if len(live.Pending)+len(live.Incidents)+len(live.Queued) == 0 {
		return nil
	}
	l.mu.Lock()
	cycles := l.cycles
	l.mu.Unlock()
	if l.onlyWarnings(live, w.now) && cycles == l.lookedAt && w.now.Sub(l.looked) < quietLook {
		return nil // one can stay open for months: no need to read the whole lab every few seconds
	}
	l.looked, l.lookedAt = w.now, cycles
	g, err := w.graph()
	if err != nil {
		return err
	}
	for i := range live.Incidents {
		w.incs = append(w.incs, &live.Incidents[i])
	}
	for i := range live.Queued {
		w.queued = append(w.queued, &live.Queued[i])
	}
	if err := l.assign(w, g, live.Pending, lastCycle); err != nil {
		return err
	}
	if err := l.track(w, g); err != nil {
		return err
	}
	if err := l.worse(w, g); err != nil {
		return err
	}
	if err := l.remind(w, g); err != nil {
		return err
	}
	return l.deliver(w, g)
}

// onlyWarnings: warnings are all that is open or waiting, and nothing is due to be sent.
func (l *Loop) onlyWarnings(live *store.LiveAlerts, now time.Time) bool {
	return !slices.ContainsFunc(live.Pending, func(a store.Alert) bool { return !l.held[a.ID] }) &&
		!slices.ContainsFunc(live.Incidents, func(in store.Incident) bool { return !in.Warning }) &&
		!slices.ContainsFunc(live.Queued, func(n store.Notification) bool { return !n.Due.After(now) })
}

// match makes a pending alert for every rule that matches an event.
func (l *Loop) match(w *working, evs []model.Event) ([]store.Alert, error) {
	g, err := w.graph()
	if err != nil {
		return nil, err
	}
	var add []store.Alert
	for _, e := range evs {
		subj := SubjectOf(e)
		if subj == "" || w.now.Sub(e.TS) > catchUp {
			continue
		}
		for _, r := range l.activeRules() {
			if r.Matches(e, g) {
				add = append(add, store.Alert{Rule: r.Name, EventID: e.ID, Kind: string(e.Kind), Subject: subj,
					Summary: e.Summary, State: store.AlertPending, CreatedAt: w.now})
			}
		}
	}
	return add, nil
}

// freshLook asks for a collection cycle and re-runs the checks on the hosts
// the new problems are on, so their root cause is decided on current data.
func (l *Loop) freshLook(g *Graph, add []store.Alert, now time.Time) {
	var ids []int64
	problem := false
	l.mu.Lock()
	for _, a := range add {
		if !IsProblem(model.EventKind(a.Kind)) {
			continue
		}
		problem = true
		host, checkIDs := g.related(a.Subject)
		if host == "" || now.Sub(l.rechecked[host]) < recheckGap {
			continue
		}
		l.rechecked[host] = now
		ids = append(ids, checkIDs...)
	}
	l.mu.Unlock()
	if problem && l.Trigger != nil {
		l.Trigger()
	}
	if len(ids) > 0 && l.Recheck != nil {
		l.Recheck(ids)
	}
}

func (l *Loop) rule(name string) (Rule, bool) {
	for _, r := range l.activeRules() {
		if r.Name == name {
			return r, true
		}
	}
	return Rule{}, false
}

// --- assign: decide pending alerts' root causes ---

func (l *Loop) assign(w *working, g *Graph, pending []store.Alert, lastCycle time.Time) error {
	w.pending = pending
	l.held = map[int64]bool{}
	for i := range pending {
		a := &pending[i]
		var in *store.Incident
		var err error
		switch {
		case IsWarning(model.EventKind(a.Kind)):
			if g.mustWait(a.Subject) || w.closing(g, a.Subject) {
				l.held[a.ID] = true
				continue
			}
			if in, err = l.warning(w, g, a); in == nil && err == nil {
				a.State = store.AlertDropped
				if err := l.Store.UpdateAlert(w.ctx, *a); err != nil {
					return err
				}
				w.changed = true
				continue
			}
		case IsNotice(model.EventKind(a.Kind)):
			in, err = l.notice(w, a)
		default:
			age := w.now.Sub(a.CreatedAt)
			r, _ := l.rule(a.Rule)
			if !r.Immediate && (age < l.Settle || (lastCycle.Before(a.CreatedAt) && age < l.CycleWait)) {
				continue // waiting for a fresh look (an immediate rule decides on what is stored now)
			}
			if g.Healthy(a.Subject) {
				a.State = store.AlertDropped
				if err := l.Store.UpdateAlert(w.ctx, *a); err != nil {
					return err
				}
				w.changed = true
				l.Log.Info("alert dropped: cleared before it was sent", "rule", a.Rule, "subject", g.Name(a.Subject))
				continue
			}
			if age < unlistedWait && g.Unlisted(a.Subject) {
				l.confirmDeleted(w.now)
				continue // probably deleted on purpose: dropped once that's certain
			}
			in, err = l.place(w, g, a)
		}
		if err != nil {
			return err
		}
		a.IncidentID = in.ID
		if a.State == store.AlertPending {
			a.State = store.AlertRoot
		}
		if err := l.Store.UpdateAlert(w.ctx, *a); err != nil {
			return err
		}
		in.Alerts = append(in.Alerts, *a)
		w.changed = true
		if err := l.queueProblem(w, in, a.Rule); err != nil {
			return err
		}
	}
	return nil
}

// confirmDeleted asks for another cycle, so a guest that its system no longer
// lists is removed (or back) within seconds instead of a whole interval.
func (l *Loop) confirmDeleted(now time.Time) {
	if l.Trigger != nil && now.Sub(l.confirmed) >= recheckGap {
		l.confirmed = now
		l.Trigger()
	}
}

// notice files a one-off event (device_new…) as a resolved incident, one per
// event however many rules matched it.
func (l *Loop) notice(w *working, a *store.Alert) (*store.Incident, error) {
	for _, in := range w.incs {
		if in.Notice && len(in.Alerts) > 0 && in.Alerts[0].EventID == a.EventID {
			return in, nil
		}
	}
	in := &store.Incident{Key: a.Subject, Title: a.Summary, Notice: true, State: store.IncidentResolved,
		OpenedAt: w.now, ResolvedAt: w.now, Roots: []string{a.Subject}, Covers: []string{a.Subject}}
	l.refs(in, a.Subject)
	id, err := l.Store.CreateIncident(w.ctx, *in)
	if err != nil {
		return nil, err
	}
	in.ID = id
	w.incs = append(w.incs, in)
	return in, nil
}

// refs fills an incident's device/service/link from its key (for UI links).
func (l *Loop) refs(in *store.Incident, key string) {
	in.DeviceID, in.ServiceID, in.LinkID = "", 0, ""
	switch {
	case isDevice(key):
		in.DeviceID = deviceOf(key)
	case isService(key):
		in.ServiceID = serviceOf(key)
	case isLink(key):
		in.LinkID = linkOf(key)
	}
}

func addUnique(list []string, keys ...string) []string {
	for _, k := range keys {
		if k != "" && !slices.Contains(list, k) {
			list = append(list, k)
		}
	}
	return list
}

// place finds or opens the incident for a problem alert.
func (l *Loop) place(w *working, g *Graph, a *store.Alert) (*store.Incident, error) {
	root := g.Root(a.Subject)
	if a.Subject != root.Key {
		a.State = store.AlertSuppressed
		if isDevice(root.Key) {
			a.SuppressedBy = root.DeviceID
		}
	}
	grp := g.GroupOf(root.Key)
	for _, in := range w.incs {
		if in.Notice || in.Warning || in.State == store.IncidentResolved {
			continue
		}
		covered := slices.Contains(in.Covers, root.Key) || slices.Contains(in.Covers, a.Subject)
		recent := w.now.Sub(in.OpenedAt) < groupWindow
		// The root is the device this incident's problems are grouped under,
		// soon after it opened (a host whose guests alerted is now unreachable),
		// or one above that (the alert was about a container in a VM).
		parent := recent && g.under(in.Key, root.Key)
		// A sibling under the same host or device, soon after it opened.
		sibling := recent && grp != "" && (in.Key == grp || g.GroupOf(in.Key) == grp)
		if !covered && !parent && !sibling {
			continue
		}
		if !slices.Contains(in.Roots, root.Key) {
			in.Roots = append(in.Roots, root.Key)
		}
		in.Covers = addUnique(in.Covers, root.Key)
		in.Covers = addUnique(in.Covers, root.Covers...)
		// The incident's title follows what it now knows, even after its
		// message went out (the recovery message names both).
		switch {
		case parent || root.Key == in.Key:
			in.Key, in.Title, in.Cause = root.Key, root.Title, root.Cause
			l.refs(in, root.Key)
		case sibling:
			in.Key = grp
			in.Title, in.Cause = groupTitle(g, grp, in.Roots)
			in.Covers = addUnique(in.Covers, grp)
			l.refs(in, grp)
		}
		if err := l.Store.UpdateIncident(w.ctx, *in); err != nil {
			return nil, err
		}
		return in, nil
	}
	in := &store.Incident{Key: root.Key, Title: root.Title, Cause: root.Cause, Roots: []string{root.Key},
		Covers: addUnique([]string{root.Key}, root.Covers...), State: store.IncidentOpen, OpenedAt: w.now}
	l.refs(in, root.Key)
	id, err := l.Store.CreateIncident(w.ctx, *in)
	if err != nil {
		return nil, err
	}
	in.ID = id
	w.incs = append(w.incs, in)
	l.Log.Info("incident opened", "id", id, "title", in.Title, "cause", in.Cause)
	return in, nil
}

// groupTitle describes several problems under one host or device.
func groupTitle(g *Graph, grp string, roots []string) (title, cause string) {
	name := g.Name(grp)
	guests, services, requests, healths := 0, 0, 0, 0
	var titles []string
	for _, r := range roots {
		f := g.Check(r)
		titles = append(titles, f.Title)
		switch {
		case isRequest(r):
			requests++
		case isHealth(r):
			healths++
		case isService(r):
			services++
		case isDevice(r) && g.dev[deviceOf(r)] != nil && g.dev[deviceOf(r)].IsGuest():
			guests++
		}
	}
	switch len(roots) {
	case guests:
		title = fmt.Sprintf("%s: %d guests down", name, guests)
	case services:
		title = fmt.Sprintf("%s: %d services down", name, services)
	case requests:
		title = fmt.Sprintf("%s: %d requests stuck", name, requests)
	case healths:
		title = fmt.Sprintf("%s: %d health problems", name, healths)
	default:
		title = fmt.Sprintf("%s: %d problems", name, len(roots))
	}
	return title, list(titles)
}

// queueProblem queues the incident's problem message for a rule's targets
// that don't have one yet.
func (l *Loop) queueProblem(w *working, in *store.Incident, ruleName string) error {
	r, ok := l.rule(ruleName)
	if !ok {
		return nil // rule removed from the config since the alert was recorded
	}
	due := in.OpenedAt.Add(l.GroupWait)
	if in.Notice || in.Warning || r.Immediate {
		due = w.now
	}
	for _, t := range r.Notify {
		dup := false
		for i := range in.Notifications {
			n := &in.Notifications[i]
			if n.Kind != store.NotifyProblem || n.Target != t || n.State == store.NotifyCancelled {
				continue
			}
			dup = true
			// An immediate rule pulls a message that is still waiting forward.
			if r.Immediate && n.State == store.NotifyQueued && n.Due.After(due) {
				n.Due = due
				if err := l.Store.UpdateNotification(w.ctx, *n); err != nil {
					return err
				}
				for _, q := range w.queued {
					if q.ID == n.ID {
						q.Due = due
					}
				}
			}
			break
		}
		if dup {
			continue
		}
		n := &store.Notification{IncidentID: in.ID, Rule: r.Name, Target: t, Kind: store.NotifyProblem,
			State: store.NotifyQueued, Due: due, CreatedAt: w.now}
		if in.Notice {
			n.Title, n.Body = problemMessage(in, w.g, l.BaseURL)
		}
		id, err := l.Store.AddNotification(w.ctx, *n)
		if err != nil {
			return err
		}
		n.ID = id
		in.Notifications = append(in.Notifications, *n)
		w.queued = append(w.queued, n)
	}
	return nil
}

// --- track: recoveries ---

func (l *Loop) track(w *working, g *Graph) error {
	for _, in := range w.incs {
		if in.Notice || in.State == store.IncidentResolved {
			continue
		}
		if in.Warning {
			if err := l.trackWarning(w, g, in); err != nil {
				return err
			}
			continue
		}
		down := false
		for _, k := range in.Roots {
			if g.Check(k).Down {
				down = true
				break
			}
		}
		allBack := true
		for i := range in.Alerts {
			a := &in.Alerts[i]
			if a.State == store.AlertDropped {
				continue
			}
			healthy := g.Healthy(a.Subject)
			if !healthy {
				allBack = false
			}
			switch {
			case healthy && a.RecoveredAt.IsZero():
				a.RecoveredAt = w.now
			case !healthy && !a.RecoveredAt.IsZero():
				a.RecoveredAt = time.Time{} // went down again
			default:
				continue
			}
			if err := l.Store.UpdateAlert(w.ctx, *a); err != nil {
				return err
			}
			w.changed = true
		}
		prev := in.State
		switch {
		case in.State == store.IncidentOpen && !down:
			in.State, in.ClearedAt = store.IncidentRecovering, w.now
		case in.State == store.IncidentRecovering && down:
			in.State, in.ClearedAt = store.IncidentOpen, time.Time{}
		}
		if in.State == store.IncidentRecovering && (allBack || w.now.Sub(in.ClearedAt) >= l.RecoveryWait) {
			if err := l.resolve(w, g, in, allBack); err != nil {
				return err
			}
			continue
		}
		if in.State != prev {
			if err := l.Store.UpdateIncident(w.ctx, *in); err != nil {
				return err
			}
			w.changed = true
		}
	}
	return nil
}

// resolve closes an incident: unsent problem messages are cancelled, targets
// that got one get a recovery message, and whatever is still down alerts on
// its own from now on.
func (l *Loop) resolve(w *working, g *Graph, in *store.Incident, allBack bool) error {
	in.State, in.ResolvedAt = store.IncidentResolved, w.now
	var again []store.Alert
	if !allBack {
		var names []string
		seen := map[string]bool{}
		for _, a := range in.Alerts {
			if a.State == store.AlertDropped || g.Healthy(a.Subject) || seen[a.Subject+"|"+a.Rule] {
				continue
			}
			seen[a.Subject+"|"+a.Rule] = true
			if !slices.Contains(names, g.Name(a.Subject)) {
				names = append(names, g.Name(a.Subject))
			}
			// Same event, same rule, ready at once: decided again on its own.
			again = append(again, store.Alert{Rule: a.Rule, EventID: a.EventID, Kind: a.Kind, Subject: a.Subject,
				Summary: a.Summary, State: store.AlertPending, CreatedAt: a.CreatedAt})
		}
		in.Note = fmt.Sprintf("Still down after %s: %s. These now alert on their own.", l.RecoveryWait, list(names))
	}
	// Closed because the user said it may be off: it isn't back, and they know (decision 0141).
	quiet := allBack && len(in.Roots) > 0 && !slices.ContainsFunc(in.Roots, func(k string) bool { return !g.offOnPurpose(k) && !g.accepted(k) })
	if quiet {
		in.Note = "Closed: it may be off."
		if g.accepted(in.Roots[0]) {
			in.Note = "Closed: it is fine as it is."
		}
	}
	if err := l.Store.UpdateIncident(w.ctx, *in); err != nil {
		return err
	}
	if len(again) > 0 {
		if _, err := l.Store.AddAlerts(w.ctx, again); err != nil {
			return err
		}
	}
	targets := map[string]bool{}
	for i := range in.Notifications {
		n := &in.Notifications[i]
		if n.Kind != store.NotifyProblem {
			continue
		}
		switch n.State {
		case store.NotifyQueued:
			tried := n.Attempts > 0
			n.State, n.Error = store.NotifyCancelled, "cleared before it was sent"
			if err := l.Store.UpdateNotification(w.ctx, *n); err != nil {
				return err
			}
			if !tried {
				continue
			}
			fallthrough // it couldn't leave (no internet): say now that it was down (decision 0122)
		case store.NotifySent, store.NotifyFailed:
			if quiet || targets[n.Target] {
				continue
			}
			targets[n.Target] = true
			r := store.Notification{IncidentID: in.ID, Rule: n.Rule, Target: n.Target, Kind: store.NotifyRecovery,
				State: store.NotifyQueued, Due: w.now, CreatedAt: w.now}
			r.Title, r.Body = recoveryMessage(in, g, l.BaseURL, w.now)
			id, err := l.Store.AddNotification(w.ctx, r)
			if err != nil {
				return err
			}
			r.ID = id
			w.queued = append(w.queued, &r)
		}
	}
	w.changed = true
	l.Log.Info("incident resolved", "id", in.ID, "title", in.Title, "recovery_messages", len(targets),
		"still_down", len(again))
	return nil
}

// --- deliver ---

type job struct {
	n   *store.Notification
	err error
}

func (l *Loop) deliver(w *working, g *Graph) error {
	byID := map[int64]*store.Incident{}
	for _, in := range w.incs {
		byID[in.ID] = in
	}
	var jobs []*job
	for _, n := range w.queued {
		if n.State != store.NotifyQueued || n.Due.After(w.now) {
			continue
		}
		in := byID[n.IncidentID]
		if n.Kind == store.NotifyProblem && n.Title == "" {
			if in == nil || in.State == store.IncidentResolved {
				n.State, n.Error = store.NotifyCancelled, "cleared before it was sent"
				if err := l.Store.UpdateNotification(w.ctx, *n); err != nil {
					return err
				}
				continue
			}
		}
		if n.Again != "" {
			if in == nil || in.State == store.IncidentResolved || n.Again == store.AgainReminder && !in.AckedAt.IsZero() {
				n.State, n.Error = store.NotifyCancelled, "no longer needed"
				if err := l.Store.UpdateNotification(w.ctx, *n); err != nil {
					return err
				}
				continue
			}
			n.Title, n.Body = againMessage(in, g, n.Again, l.BaseURL, w.now)
		} else if n.Kind == store.NotifyProblem {
			if wait, err := l.cooldown(w, n); err != nil {
				return err
			} else if !wait.IsZero() {
				if in == nil || in.Notice { // a notice: late is pointless, drop it
					n.State, n.Error = store.NotifyCancelled, "cooldown"
				} else {
					n.Due = wait
				}
				if err := l.Store.UpdateNotification(w.ctx, *n); err != nil {
					return err
				}
				w.changed = true
				continue
			}
			if n.Title == "" || (in != nil && !in.Notice) { // tried again: say what is known now
				n.Title, n.Body = problemMessage(in, g, l.BaseURL)
			}
		}
		jobs = append(jobs, &job{n: n})
	}
	if len(jobs) == 0 {
		return nil
	}
	targets := l.allTargets(w.ctx)
	var wg safe.Group
	for _, j := range jobs {
		wg.Go(func() {
			j.err = safe.Do(l.Log, "sending to "+j.n.Target, func() error {
				return sendTo(w.ctx, l.Sender, targets, j.n.Target, j.n.Title, j.n.Body)
			})
		})
	}
	wg.Wait()
	var failed error // every result is saved, whatever happens to another one
	for _, j := range jobs {
		n := j.n
		n.Attempts++
		if j.err == nil {
			n.State, n.SentAt, n.Error = store.NotifySent, l.Now().UTC(), ""
			l.Log.Info("notification sent", "target", n.Target, "kind", n.Kind, "title", n.Title)
		} else {
			n.Error = j.err.Error()
			in := byID[n.IncidentID]
			open := n.Kind == store.NotifyProblem && in != nil && !in.Notice && in.State != store.IncidentResolved
			if !open && w.now.Sub(n.CreatedAt) >= giveUpAfter {
				n.State = store.NotifyFailed
			} else {
				n.Due = w.now.Add(retryIn(n.Attempts))
			}
			l.Log.Warn("notification failed", "target", n.Target, "kind", n.Kind, "attempt", n.Attempts, "err", n.Error)
		}
		if err := l.Store.UpdateNotification(w.ctx, *n); err != nil {
			failed = errors.Join(failed, err)
		}
		if in := byID[n.IncidentID]; in != nil {
			for i := range in.Notifications {
				if in.Notifications[i].ID == n.ID {
					in.Notifications[i] = *n
				}
			}
		}
	}
	w.changed = true
	return failed
}

// cooldown returns when a problem message may go out, or zero for now.
func (l *Loop) cooldown(w *working, n *store.Notification) (time.Time, error) {
	r, ok := l.rule(n.Rule)
	if !ok || r.Cooldown <= 0 {
		return time.Time{}, nil
	}
	last, err := l.Store.LastProblemSent(w.ctx, n.Rule, n.IncidentID)
	if err != nil || last.IsZero() {
		return time.Time{}, err
	}
	if until := last.Add(r.Cooldown); until.After(w.now) {
		return until, nil
	}
	return time.Time{}, nil
}

// TargetStore holds the targets added in the UI.
type TargetStore interface {
	AlertTargets(ctx context.Context) ([]store.AlertTarget, error)
	SaveAlertTarget(ctx context.Context, t store.AlertTarget) error
	DeleteAlertTarget(ctx context.Context, name string) error
}

func targetContext(name string) string { return "target:" + strings.ToLower(name) }

// allTargets is config.yaml's targets plus the UI's (config wins a name).
func (l *Loop) allTargets(ctx context.Context) map[string]string {
	out := map[string]string{}
	if l.TargetStore != nil && l.Box != nil {
		ts, err := l.TargetStore.AlertTargets(ctx)
		if err != nil {
			l.Log.Warn("alert targets", "err", err)
		}
		for _, t := range ts {
			url, err := l.Box.Open(t.URL, targetContext(t.Name))
			if err != nil {
				l.Log.Warn("alert target skipped: its stored URL can't be read; enter it again", "target", t.Name)
				continue
			}
			out[t.Name] = url
		}
	}
	for k, v := range l.Targets {
		out[k] = v
	}
	return out
}

// Test sends a test message to a named target now and records it.
func (l *Loop) Test(ctx context.Context, target string) error {
	l.init()
	targets := l.allTargets(ctx)
	if _, ok := targets[target]; !ok {
		return fmt.Errorf("no target named %q", target)
	}
	title, body := TestMessage(l.BaseURL)
	err := sendTo(ctx, l.Sender, targets, target, title, body)
	now := l.Now().UTC()
	n := store.Notification{Target: target, Kind: store.NotifyTest, State: store.NotifySent, Due: now, SentAt: now,
		Attempts: 1, Title: title, Body: body, CreatedAt: now}
	if err != nil {
		n.State, n.SentAt, n.Error = store.NotifyFailed, time.Time{}, err.Error()
	}
	if _, serr := l.Store.AddNotification(ctx, n); serr != nil {
		l.Log.Warn("recording test message", "err", serr)
	}
	if l.Changed != nil {
		l.Changed()
	}
	if err != nil {
		l.Log.Warn("test message failed", "target", target, "err", err)
		return err
	}
	l.Log.Info("test message sent", "target", target)
	return nil
}

// Broadcast sends one message to every target, outside any rule: how many
// targets there are and how many it reached.
func (l *Loop) Broadcast(ctx context.Context, title, body string) (targets, sent int) {
	l.init()
	all := l.allTargets(ctx)
	for name := range all {
		if err := sendTo(ctx, l.Sender, all, name, title, body); err != nil {
			l.Log.Warn("message not sent", "target", name, "err", err)
			continue
		}
		sent++
	}
	return len(all), sent
}

// TestURL sends a test message to a URL that isn't saved yet.
func (l *Loop) TestURL(ctx context.Context, url string) error {
	l.init()
	if err := ValidateURL(url); err != nil {
		return err
	}
	title, body := TestMessage(l.BaseURL)
	return sendTo(ctx, l.Sender, map[string]string{"new": url}, "new", title, body)
}

// Target sources.
const (
	FromConfig = "config"
	FromUI     = "ui"
)

// TargetInfo is a target as the UI may show it: never its URL.
type TargetInfo struct {
	Name    string   `json:"name"`
	Service string   `json:"service"`
	From    string   `json:"from"`
	Rules   []string `json:"rules"`
	Choices int      `json:"choices"` // how many chosen topics go there (decision 0122)
}

var reTarget = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ErrTargetInUse: rules made in the app still send to the target.
var ErrTargetInUse = errors.New("rules still send to this target; change or remove them first")

// ErrTargetFromConfig: the target is in config.yaml.
var ErrTargetFromConfig = errors.New("this target is defined in config.yaml: edit it there")

// TargetList describes every target (config.yaml's and the UI's).
func (l *Loop) TargetList(ctx context.Context) []TargetInfo {
	l.init()
	out := []TargetInfo{} // never nil: the UI reads targets.length
	add := func(name, service, from string) {
		t := TargetInfo{Name: name, Service: service, From: from, Rules: []string{}}
		for _, r := range l.activeRules() {
			switch {
			case !slices.Contains(r.Notify, name):
			case r.topic != nil:
				t.Choices++
			default:
				t.Rules = append(t.Rules, r.Name)
			}
		}
		out = append(out, t)
	}
	for name, url := range l.Targets {
		add(name, Service(url), FromConfig)
	}
	if l.TargetStore != nil {
		if ts, err := l.TargetStore.AlertTargets(ctx); err == nil {
			for _, t := range ts {
				if _, cfg := l.Targets[t.Name]; !cfg {
					add(t.Name, t.Service, FromUI)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b TargetInfo) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// SaveTarget adds or replaces a UI target (its URL sealed).
func (l *Loop) SaveTarget(ctx context.Context, name, url string) error {
	l.init()
	name, url = strings.TrimSpace(name), strings.TrimSpace(url)
	switch {
	case l.TargetStore == nil || l.Box == nil:
		return errors.New("targets can't be added in the UI (no secret key)")
	case !reTarget.MatchString(name):
		return errors.New("name: letters, digits, '-' and '_' only (up to 64)")
	}
	if _, cfg := l.Targets[name]; cfg {
		return ErrTargetFromConfig
	}
	if err := ValidateURL(url); err != nil {
		return fmt.Errorf("url: %w", err)
	}
	sealed, err := l.Box.Seal(url, targetContext(name))
	if err != nil {
		return err
	}
	if err := l.TargetStore.SaveAlertTarget(ctx, store.AlertTarget{Name: name, URL: sealed, Service: Service(url)}); err != nil {
		return err
	}
	l.loadRules(ctx) // choices that go everywhere go there too
	l.Log.Info("alert target saved", "target", name, "service", Service(url))
	return nil
}

// RemoveTarget deletes a UI target.
func (l *Loop) RemoveTarget(ctx context.Context, name string) error {
	l.init()
	if _, cfg := l.Targets[name]; cfg {
		return ErrTargetFromConfig
	}
	if l.TargetStore == nil {
		return store.ErrNotFound
	}
	var users []string
	for _, r := range l.RuleList(ctx) {
		if r.From == FromUI && slices.Contains(r.Notify, name) {
			users = append(users, r.Name)
		}
	}
	only, err := l.onlyTo(ctx, name)
	if err != nil {
		return err
	}
	users = append(users, only...)
	if len(users) > 0 {
		return fmt.Errorf("%w: %s", ErrTargetInUse, strings.Join(users, ", "))
	}
	if err := l.TargetStore.DeleteAlertTarget(ctx, name); err != nil {
		return err
	}
	l.loadRules(ctx)
	l.Log.Info("alert target removed", "target", name)
	return nil
}
