package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/backend"
	"github.com/Bestbow35/rackward/internal/checks"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
	"github.com/Bestbow35/rackward/internal/store"
)

// CheckStore is what the check loop needs from the database.
type CheckStore interface {
	LoadState(ctx context.Context) (*diff.State, error)
	Services(ctx context.Context) ([]store.Service, error)
	ServicePorts(ctx context.Context) ([]store.ServicePort, error)
	RemovedServices(ctx context.Context) ([]store.RemovedService, error)
	DropServices(ctx context.Context, ids []int64) error
	SaveDiscovered(ctx context.Context, found []store.Discovered, now time.Time, intervalS, timeoutS int) ([]int64, error)
	SaveNames(ctx context.Context, found []store.Discovered, now time.Time, intervalS, timeoutS int) ([]int64, error)
	SyncManualServices(ctx context.Context, list []store.ManualService) error
	SetCheckStatus(ctx context.Context, ids []int64, status string, now time.Time) error
	SaveCheckResults(ctx context.Context, outs []store.Outcome, events []model.Event) ([]model.Event, error)
	PruneChecks(ctx context.Context, resultsBefore, rollupsBefore time.Time) (int64, int64, error)
}

// ManualService is a config service; Device (a name or ID) is resolved
// against the inventory on every discovery pass.
type ManualService struct {
	store.ManualService
	Device string
}

// CheckLoop runs service checks (plan §8, decision 0011): every Tick it runs
// the checks that are due, in parallel, and saves results + state + rollups
// + events in one transaction. Every DiscoverEvery it probes guests that are
// new, changed their IPs, or weren't probed for Rescan (youngRescan in a
// guest's first day: it is usually made before its app is installed).
type CheckLoop struct {
	Store    CheckStore
	Interval time.Duration // new discovered checks' interval (schedule.checks)
	Retry    time.Duration // re-run a failing, not-yet-down check after this
	Timeout  time.Duration // new discovered checks' timeout
	Tick     time.Duration // how often due checks are looked for; default 5s
	Parallel int           // checks in flight; default 16

	Discoverer    Prober        // nil = discovery off
	Rescan        time.Duration // re-probe a guest this often; default 24h
	DiscoverEvery time.Duration // look for guests to probe; default 30s
	Manual        []ManualService

	// RunCheck runs one check; nil = checks.Run (the demo lab answers its own, M9).
	RunCheck func(context.Context, checks.Check) checks.Result

	KeepResults time.Duration // retention.check_results
	KeepRollups time.Duration // retention.check_rollups

	Log *slog.Logger
	// Publish receives each round's saved events (SSE). Optional.
	Publish func([]model.Event)
	// Done is called after every round that ran a check. Optional.
	Done func(*Round)
	Now  func() time.Time

	once   sync.Once
	mu     sync.Mutex // one round at a time
	dmu    sync.Mutex // one discovery pass at a time
	pmu    sync.Mutex // guards probed
	probed map[string]probeMark
	fmu    sync.Mutex // guards forced
	forced map[int64]bool
}

// Prober finds the services listening on a guest (*checks.Discoverer).
type Prober interface {
	Probe(ctx context.Context, t checks.Target) []checks.Found
}

// A guest first seen less than youngFor ago is probed every youngRescan.
const (
	youngFor    = 24 * time.Hour
	youngRescan = 5 * time.Minute
)

// NameProber asks a domain name (*checks.Discoverer; decisions 0143, 0169). A Prober without it leaves names alone.
type NameProber interface {
	ProbeName(ctx context.Context, n checks.Name, own func(netip.Addr) bool) (checks.Found, bool)
}

type probeMark struct {
	key string
	at  time.Time
}

// Round is one check round's outcome.
type Round struct {
	At     time.Time
	Took   time.Duration // wall time of a round that ran checks (the real clock, not Now)
	Ran    int
	Up     int // checks up after the round (all checks, not only those that ran)
	Down   int
	Events []model.Event
}

func (l *CheckLoop) init() {
	l.once.Do(func() {
		if l.Log == nil {
			l.Log = slog.Default()
		}
		if l.Now == nil {
			l.Now = time.Now
		}
		if l.RunCheck == nil {
			l.RunCheck = checks.Run
		}
		if l.Tick <= 0 {
			l.Tick = 5 * time.Second
		}
		if l.Parallel <= 0 {
			l.Parallel = 16
		}
		if l.Interval <= 0 {
			l.Interval = time.Minute
		}
		if l.Timeout <= 0 {
			l.Timeout = checks.DefaultTimeout
		}
		if l.Rescan <= 0 {
			l.Rescan = 24 * time.Hour
		}
		if l.DiscoverEvery <= 0 {
			l.DiscoverEvery = 30 * time.Second
		}
		l.probed = map[string]probeMark{}
		l.forced = map[int64]bool{}
	})
}

// Recheck makes these checks due on the next tick, whatever their interval.
// The alert loop uses it to look again at a host's checks before it decides
// a problem's root cause (M6, decision 0013).
func (l *CheckLoop) Recheck(ids []int64) {
	l.init()
	l.fmu.Lock()
	for _, id := range ids {
		l.forced[id] = true
	}
	l.fmu.Unlock()
}

// PauseAll pauses every check that isn't paused yet: services.checks is false
// (M30), so the loop doesn't run, and nothing should stay up or down on a
// check that no longer runs (the alert engine and Home skip paused checks).
// With checks on again, the loop runs them like re-enabled ones.
func (l *CheckLoop) PauseAll(ctx context.Context) (int, error) {
	l.init()
	svcs, err := l.Store.Services(ctx)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for _, v := range svcs {
		if v.Check.Status != checks.StatusPaused {
			ids = append(ids, v.Check.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return len(ids), l.Store.SetCheckStatus(ctx, ids, checks.StatusPaused, l.Now().UTC())
}

// Run loops until ctx is done.
func (l *CheckLoop) Run(ctx context.Context) error {
	l.init()
	if l.Discoverer == nil {
		l.Log.Info("service discovery is off (services.discover: false)")
	}
	var wg safe.Group
	defer wg.Wait() // let a discovery pass finish before the DB closes
	tick := time.NewTicker(l.Tick)
	defer tick.Stop()
	var lastDiscover, lastPrune time.Time
	for {
		now := l.Now()
		if now.Sub(lastDiscover) >= l.DiscoverEvery {
			lastDiscover = now
			wg.Go(func() {
				err := safe.Do(l.Log, "service discovery", func() error { _, err := l.Discover(ctx); return err })
				if err != nil && !errors.Is(err, context.Canceled) {
					l.Log.Error("service discovery failed", "err", err)
				}
			})
		}
		if _, err := l.RunRound(ctx); err != nil && !errors.Is(err, context.Canceled) {
			l.Log.Error("check round failed", "err", err)
		}
		if now.Sub(lastPrune) >= time.Hour && l.KeepResults > 0 && l.KeepRollups > 0 {
			lastPrune = now
			if r, u, err := l.Store.PruneChecks(ctx, now.Add(-l.KeepResults), now.Add(-l.KeepRollups)); err != nil {
				l.Log.Error("check retention failed", "err", err)
			} else if r+u > 0 {
				l.Log.Info("check retention", "results_deleted", r, "rollups_deleted", u)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}

// RunRound runs every check that is due now.
func (l *CheckLoop) RunRound(ctx context.Context) (*Round, error) {
	l.init()
	l.mu.Lock()
	defer l.mu.Unlock()
	svcs, err := l.Store.Services(ctx)
	if err != nil {
		return nil, err
	}
	now := l.Now().UTC()
	l.fmu.Lock()
	forced := l.forced
	l.forced = map[int64]bool{}
	l.fmu.Unlock()
	var due []store.Service
	var pause []int64
	for _, v := range svcs {
		c := v.Check
		if !c.Enabled || (v.DeviceID != "" && !v.DevicePresent) || v.DeviceMayBeOff {
			if c.Status != checks.StatusPaused {
				pause = append(pause, c.ID)
			}
			continue
		}
		st := checks.State{Status: c.Status, Fails: c.Fails, Since: c.Since}
		if forced[c.ID] || checks.Due(c.LastTS, st, time.Duration(c.IntervalS)*time.Second, l.Retry, now) {
			due = append(due, v)
		}
	}
	if len(pause) > 0 {
		if err := l.Store.SetCheckStatus(ctx, pause, checks.StatusPaused, now); err != nil {
			return nil, err
		}
	}
	round := &Round{At: now}
	if len(due) == 0 {
		return round, nil
	}
	began := time.Now()

	results := make([]checks.Result, len(due))
	at := make([]time.Time, len(due))
	sem := make(chan struct{}, l.Parallel)
	var wg safe.Group
	for i, v := range due {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			start := l.Now().UTC()
			err := safe.Do(l.Log, "checking "+v.Check.Target, func() error {
				results[i] = l.RunCheck(ctx, checks.Check{Kind: checks.Kind(v.Check.Kind), Target: v.Check.Target,
					Timeout: time.Duration(v.Check.TimeoutS) * time.Second, Expect: v.Check.Expect, Insecure: v.Check.Insecure})
				return nil
			})
			if err == nil {
				at[i] = start // else: a bug says nothing about the service, so nothing is recorded
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err // shutting down: results may be cut short, don't record them
	}

	var outs []store.Outcome
	var events []model.Event
	status := map[int64]string{}
	for _, v := range svcs {
		status[v.Check.ID] = v.Check.Status
	}
	for i, v := range due {
		if at[i].IsZero() {
			continue
		}
		r := results[i]
		prev := checks.State{Status: v.Check.Status, Fails: v.Check.Fails, Since: v.Check.Since}
		next, tr := checks.Next(prev, r, at[i])
		outs = append(outs, store.Outcome{CheckID: v.Check.ID, TS: at[i], OK: r.OK,
			LatencyMS: float64(r.Latency.Microseconds()) / 1000, Detail: r.Detail,
			Status: next.Status, Fails: next.Fails, Since: next.Since})
		status[v.Check.ID] = next.Status
		if ev, ok := serviceEvent(v, prev, next, tr, r, at[i]); ok {
			events = append(events, ev)
		}
	}
	saved, err := l.Store.SaveCheckResults(ctx, outs, events)
	if err != nil {
		return nil, fmt.Errorf("save check results: %w", err)
	}
	round.Ran, round.Events, round.Took = len(due), saved, time.Since(began)
	for _, s := range status {
		switch s {
		case checks.StatusUp:
			round.Up++
		case checks.StatusDown:
			round.Down++
		}
	}
	for _, e := range saved {
		l.Log.Info("event", "kind", e.Kind, "summary", e.Summary)
	}
	l.Log.Debug("check round", "ran", round.Ran, "up", round.Up, "down", round.Down, "events", len(saved))
	if l.Publish != nil && len(saved) > 0 {
		l.Publish(saved)
	}
	if l.Done != nil {
		l.Done(round)
	}
	return round, nil
}

func serviceLabel(v store.Service) string {
	if v.DeviceName != "" {
		return v.DeviceName + " · " + v.Name
	}
	return v.Name
}

func serviceEvent(v store.Service, prev, next checks.State, tr checks.Transition, r checks.Result, at time.Time) (model.Event, bool) {
	e := model.Event{TS: at, DeviceID: v.DeviceID, ServiceID: strconv.FormatInt(v.ID, 10),
		Before: map[string]any{"status": prev.Status}, After: map[string]any{"status": next.Status, "detail": r.Detail}}
	switch tr {
	case checks.WentDown:
		e.Kind = model.EventServiceDown
		e.Summary = fmt.Sprintf("%s down: %s (%d checks failed in a row)", serviceLabel(v), r.Detail, next.Fails)
	case checks.CameBackUp:
		e.Kind = model.EventServiceUp
		e.Summary = serviceLabel(v) + " up again"
		if !prev.Since.IsZero() {
			d := at.Sub(prev.Since).Round(time.Second)
			e.Summary += " after " + d.String()
			e.After["down_for_s"] = int(d.Seconds())
		}
	default:
		return e, false
	}
	return e, true
}

// Discover probes the guests that need it and saves what it finds. It
// returns how many new services were added.
func (l *CheckLoop) Discover(ctx context.Context) (int, error) {
	l.init()
	if !l.dmu.TryLock() {
		return 0, nil // a pass is still running
	}
	defer l.dmu.Unlock()
	return l.discover(ctx)
}

// Rediscover probes every guest again now, whenever it was last probed, after
// a pass that is still running (the Media page's "look again").
func (l *CheckLoop) Rediscover(ctx context.Context) error {
	l.init()
	l.dmu.Lock()
	defer l.dmu.Unlock()
	l.pmu.Lock()
	clear(l.probed)
	l.pmu.Unlock()
	_, err := l.discover(ctx)
	return err
}

func (l *CheckLoop) discover(ctx context.Context) (int, error) {
	st, err := l.Store.LoadState(ctx)
	if err != nil {
		return 0, err
	}
	if err := l.syncManual(ctx, st); err != nil {
		l.Log.Error("manual services", "err", err)
	}
	if l.Discoverer == nil {
		return 0, nil
	}
	// Ports added by hand (decision 0125) are hints like a source's. One where
	// nothing answered yet is looked at every youngRescan, not once a day.
	ports, err := l.Store.ServicePorts(ctx)
	if err != nil {
		return 0, err
	}
	st = store.WithServicePorts(st, ports)
	waiting, err := l.waiting(ctx, ports)
	if err != nil {
		return 0, err
	}
	// Services removed by hand stay removed (decision 0135).
	gone, err := l.Store.RemovedServices(ctx)
	if err != nil {
		return 0, err
	}
	removed := map[string][]int{}
	for _, r := range gone {
		if r.Host == "" {
			removed[r.DeviceID] = append(removed[r.DeviceID], r.Port)
		}
	}
	firstSeen := map[string]time.Time{}
	for _, d := range st.Devices {
		firstSeen[d.ID] = d.FirstSeen
	}
	added := 0
	for _, t := range checks.Targets(st) {
		t.Skip = append(t.Skip, removed[t.DeviceID]...)
		now := l.Now()
		l.pmu.Lock()
		mark, seen := l.probed[t.DeviceID]
		l.pmu.Unlock()
		every := l.Rescan
		if waiting[t.DeviceID] || now.Sub(firstSeen[t.DeviceID]) < youngFor {
			every = min(every, youngRescan)
		}
		if seen && mark.key == t.Key() && now.Sub(mark.at) < every {
			continue
		}
		start := time.Now()
		found := l.Discoverer.Probe(ctx, t)
		if err := ctx.Err(); err != nil {
			return added, err
		}
		list := make([]store.Discovered, 0, len(found))
		for _, f := range found {
			list = append(list, store.Discovered{DeviceID: f.DeviceID, Name: f.Name, Port: f.Port, Protocol: f.Protocol,
				Kind: string(f.Kind), Target: f.Target, Insecure: f.Insecure, Claim: f.Claim})
		}
		ids, err := l.Store.SaveDiscovered(ctx, list, now.UTC(), int(l.Interval/time.Second), int(l.Timeout/time.Second))
		if err != nil {
			return added, err
		}
		added += len(ids)
		l.pmu.Lock()
		l.probed[t.DeviceID] = probeMark{key: t.Key(), at: now}
		l.pmu.Unlock()
		var ports []string
		for _, f := range found {
			ports = append(ports, f.Protocol+":"+strconv.Itoa(f.Port))
		}
		l.Log.Info("probed guest", "guest", t.Name, "ips", strings.Join(t.IPs, ","), "open", strings.Join(ports, " "),
			"new", len(ids), "took", time.Since(start).Round(time.Millisecond))
	}
	if err := l.dropMisplaced(ctx, st); err != nil {
		return added, err
	}
	n, err := l.names(ctx, st, gone)
	return added + n, err
}

// names keeps a check for every name that leads to a cluster's app (decision 0143), or through a proxy to something without
// a check of its own (0169): new ones once they answer, asked every
// youngRescan until then and every Rescan after; those the cluster or proxy no longer has go, whether they answer or not.
func (l *CheckLoop) names(ctx context.Context, st *diff.State, gone []store.RemovedService) (int, error) {
	prober, ok := l.Discoverer.(NameProber)
	if !ok {
		return 0, nil
	}
	svcs, err := l.Store.Services(ctx)
	if err != nil {
		return 0, err
	}
	type key struct{ device, name string }
	have := map[key]int64{}
	for _, v := range svcs {
		if v.Source == store.ServiceName {
			have[key{v.DeviceID, v.Name}] = v.ID
		}
	}
	find := backend.New(st, svcs)
	list := checks.Names(st, func(r model.Route) (string, bool) {
		dev, svc := find.Route(r)
		return dev, svc != nil && svc.Source != store.ServiceName
	})
	if len(have) == 0 && len(list) == 0 {
		return 0, nil
	}
	skip := map[key]bool{} // removed by hand, or its app isn't running: nothing answers then
	for _, r := range gone {
		if r.Host != "" {
			skip[key{r.DeviceID, r.Host}] = true
		}
	}
	up := map[string]bool{}
	for i := range st.Devices {
		up[st.Devices[i].ID] = st.Devices[i].Present && st.Devices[i].Status == model.StatusUp
	}
	drop := maps.Clone(have)
	// A name whose app is gone stays with it, like every other check of a guest that was deleted.
	for k := range drop {
		if host, _, _ := strings.Cut(k.name, "/"); slices.ContainsFunc(st.Routes, func(r model.Route) bool {
			return r.Proxy == model.ProxyKubernetes && strings.EqualFold(r.Host, host) && st.ClusterApp(r) == ""
		}) {
			delete(drop, k)
		}
	}
	var due []checks.Name
	now := l.Now()
	l.pmu.Lock()
	for _, n := range list {
		k := key{n.DeviceID, n.Label()}
		_, known := have[k]
		delete(drop, k)
		if skip[k] || !up[n.DeviceID] {
			continue
		}
		every := l.Rescan
		if !known {
			every = min(every, youngRescan)
		}
		if mark, seen := l.probed["name:"+n.DeviceID+"|"+n.Label()]; !seen || mark.key != n.Key() || now.Sub(mark.at) >= every {
			due = append(due, n)
		}
	}
	l.pmu.Unlock()
	if len(drop) > 0 {
		if err := l.Store.DropServices(ctx, slices.Sorted(maps.Values(drop))); err != nil {
			return 0, err
		}
		l.Log.Info("names removed: no longer served, or checked at a port now", "names", len(drop))
	}
	if len(due) == 0 {
		return 0, nil
	}
	own := checks.OwnAddresses(st)
	found := make([]store.Discovered, len(due))
	sem := make(chan struct{}, 8)
	var wg safe.Group
	for i, n := range due {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			if f, ok := prober.ProbeName(ctx, n, own); ok {
				found[i] = store.Discovered{DeviceID: f.DeviceID, Name: f.Name, Port: f.Port, Protocol: f.Protocol, Kind: string(f.Kind),
					Target: f.Target, Insecure: f.Insecure}
			}
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	found = slices.DeleteFunc(found, func(f store.Discovered) bool { return f.DeviceID == "" })
	ids, err := l.Store.SaveNames(ctx, found, now.UTC(), int(l.Interval/time.Second), int(l.Timeout/time.Second))
	if err != nil {
		return 0, err
	}
	l.pmu.Lock()
	for _, n := range due {
		l.probed["name:"+n.DeviceID+"|"+n.Label()] = probeMark{key: n.Key(), at: now}
	}
	l.pmu.Unlock()
	l.Log.Info("asked the names of clusters and proxies", "names", len(due), "answered", len(found), "new", len(ids))
	return len(ids), nil
}

// dropMisplaced deletes the services earlier versions found at an address that
// is inside its device (checks.InternalIPs): what answered there was the
// machine Rackward runs on (decision 0135). It runs after every guest was
// probed, so one that also answers on the network has its new address by then.
// A check edited by hand stays.
func (l *CheckLoop) dropMisplaced(ctx context.Context, st *diff.State) error {
	inside := checks.InternalIPs(st)
	if len(inside) == 0 {
		return nil
	}
	parent := map[string]string{}
	for i := range st.Devices {
		if d := &st.Devices[i]; d.IsGuest() {
			parent[d.ID] = d.ParentID
		}
	}
	svcs, err := l.Store.Services(ctx)
	if err != nil {
		return err
	}
	var drop []int64
	for _, v := range svcs {
		if v.Source != store.ServiceScan || v.Check.Manual {
			continue
		}
		ip := checks.TargetHost(v.Check.Target)
		if inside[v.DeviceID][ip] || inside[parent[v.DeviceID]][ip] {
			drop = append(drop, v.ID)
		}
	}
	if len(drop) == 0 {
		return nil
	}
	if err := l.Store.DropServices(ctx, drop); err != nil {
		return err
	}
	l.Log.Info("services removed: they were checked at an address inside their machine", "services", len(drop))
	return nil
}

// waiting are the devices with a port added by hand and no service there.
func (l *CheckLoop) waiting(ctx context.Context, ports []store.ServicePort) (map[string]bool, error) {
	if len(ports) == 0 {
		return nil, nil
	}
	svcs, err := l.Store.Services(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, p := range ports {
		if !slices.ContainsFunc(svcs, func(v store.Service) bool { return v.OnPort(p.DeviceID, p.Port) }) {
			out[p.DeviceID] = true
		}
	}
	return out, nil
}

// syncManual resolves manual services' devices (by ID, then name) and writes them.
func (l *CheckLoop) syncManual(ctx context.Context, st *diff.State) error {
	byName := map[string]string{}
	ids := map[string]bool{}
	for _, d := range st.Devices {
		ids[d.ID] = true
		for _, n := range d.Names() {
			if _, dup := byName[strings.ToLower(n)]; !dup {
				byName[strings.ToLower(n)] = d.ID
			}
		}
	}
	list := make([]store.ManualService, 0, len(l.Manual))
	for _, m := range l.Manual {
		ms := m.ManualService
		switch {
		case m.Device == "":
		case ids[m.Device]:
			ms.DeviceID = m.Device
		case byName[strings.ToLower(m.Device)] != "":
			ms.DeviceID = byName[strings.ToLower(m.Device)]
		default:
			l.Log.Debug("manual service: device not known (yet)", "service", m.Name, "device", m.Device)
		}
		list = append(list, ms)
	}
	return l.Store.SyncManualServices(ctx, list)
}
