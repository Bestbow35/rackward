package appver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/safe"
	"github.com/Bestbow35/rackward/internal/store"
)

// LoopStore is what the loop reads and writes (app_version, and events).
type LoopStore interface {
	Services(ctx context.Context) ([]store.Service, error)
	WebIdents(ctx context.Context) (map[string]store.WebIdent, error)
	Versions(ctx context.Context) ([]diff.VersionState, error)
	LoadMedia(ctx context.Context) (*store.MediaState, error)
	AppVersions(ctx context.Context) ([]store.AppVersion, error)
	SaveAppVersions(ctx context.Context, rows []store.AppVersion, drop []int64, evs []model.Event) ([]model.Event, error)
}

// Getter sends one GET to an app (home.HTTPReader): no redirects, no login.
type Getter interface {
	Fetch(ctx context.Context, target string, insecure bool) (status int, body []byte, err error)
}

// Logins reads the version of apps that tell it only after a login, with the
// login of the widget someone put on the app's card (widgets.Manager).
type Logins interface {
	// VersionApps are the apps it can ask.
	VersionApps() map[string]bool
	// AppVersion asks through the widget on a card. found: there is one.
	AppVersion(ctx context.Context, card, app string) (version string, found bool, err error)
}

// Loop asks the apps for their version, each at most once per Every.
type Loop struct {
	Store   LoopStore
	Get     Getter
	Logins  Logins        // nil = only what needs no login
	Tick    time.Duration // how often to look for work; default 1 min
	Every   time.Duration // between two reads of one app; default 1 h
	PerApp  time.Duration // for one app; default 10 s
	Log     *slog.Logger
	Now     func() time.Time
	Publish func([]model.Event)
	Changed func() // another version, or another app

	once sync.Once
	trig chan struct{}
	all  atomic.Bool
}

func (l *Loop) init() {
	l.once.Do(func() {
		l.trig = make(chan struct{}, 1)
		if l.Tick <= 0 {
			l.Tick = time.Minute
		}
		if l.Every <= 0 {
			l.Every = time.Hour
		}
		if l.PerApp <= 0 {
			l.PerApp = 10 * time.Second
		}
		if l.Log == nil {
			l.Log = slog.Default()
		}
		if l.Now == nil {
			l.Now = time.Now
		}
	})
}

// Trigger asks for a look now: an app was recognised.
func (l *Loop) Trigger() {
	l.init()
	select {
	case l.trig <- struct{}{}:
	default:
	}
}

// Refresh asks for every app to be read now ("Check now" on Updates).
func (l *Loop) Refresh() {
	l.all.Store(true)
	l.Trigger()
}

// Run reads until ctx ends.
func (l *Loop) Run(ctx context.Context) error {
	l.init()
	t := time.NewTicker(l.Tick)
	defer t.Stop()
	for {
		if err := l.Round(ctx, l.all.Swap(false)); err != nil && ctx.Err() == nil {
			l.Log.Warn("app versions: not read", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		case <-l.trig:
		}
	}
}

// again: even "Check now" doesn't ask an app again sooner.
const again = 30 * time.Second

// parallel is how many apps are asked at once.
const parallel = 8

// port is one port an app answers at.
type port struct {
	svc   store.Service
	ident store.WebIdent
	prev  store.AppVersion
	had   bool
}

// Round reads the apps that are due (all of them with force).
func (l *Loop) Round(ctx context.Context, force bool) error {
	l.init()
	svcs, err := l.Store.Services(ctx)
	if err != nil {
		return err
	}
	idents, err := l.Store.WebIdents(ctx)
	if err != nil {
		return err
	}
	rows, err := l.Store.AppVersions(ctx)
	if err != nil {
		return err
	}
	versions, err := l.Store.Versions(ctx)
	if err != nil {
		return err
	}
	media, err := l.Store.LoadMedia(ctx)
	if err != nil {
		return err
	}
	covered := Covered(versions, media)
	var withLogin map[string]bool
	if l.Logins != nil {
		withLogin = l.Logins.VersionApps()
	}
	have := map[int64]store.AppVersion{}
	for _, r := range rows {
		have[r.ServiceID] = r
	}
	// An app that answers at several ports of a device is read as one: http
	// and https then never disagree for an hour.
	groups := map[string][]port{}
	var order []string
	keep := map[int64]bool{}
	for _, s := range svcs {
		id, ok := idents[home.ServiceKey(s.ID)]
		if !ok || s.DeviceID == "" || (!Reads(id.App) && !withLogin[id.App]) || covered(s.DeviceID, id.App) {
			continue
		}
		keep[s.ID] = true
		if !s.DevicePresent || s.DeviceMayBeOff {
			continue // keeps what it last said
		}
		p := port{svc: s, ident: id}
		p.prev, p.had = have[s.ID]
		if p.had && p.prev.App != id.App {
			p.prev, p.had = store.AppVersion{}, false
		}
		k := Key(s.DeviceID, id.App)
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], p)
	}
	var drop []int64
	for _, r := range rows {
		if !keep[r.ServiceID] {
			drop = append(drop, r.ServiceID)
		}
	}

	now := l.Now().UTC()
	due := func(p port) bool {
		if !p.had || p.prev.Error == store.NeedsLogin { // no widget yet: that costs no request
			return true
		}
		age := now.Sub(p.prev.ReadAt)
		return age >= l.Every || (force && age >= again)
	}
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		out  []store.AppVersion
		evs  []model.Event
		sem  = make(chan struct{}, parallel)
		news = len(drop) > 0
	)
	for _, k := range order {
		ports := groups[k]
		if !slices.ContainsFunc(ports, due) {
			continue
		}
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			var got []store.AppVersion
			if err := safe.Do(l.Log, "reading an app's version", func() error { got = l.read(ctx, ports, now); return nil }); err != nil || ctx.Err() != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			evs = append(evs, changes(k, ports, got, now)...)
			for i, g := range got {
				prev := ports[i].prev
				if ports[i].had && g.Error == store.NeedsLogin && prev.Error == store.NeedsLogin {
					continue // still no widget: nothing to write every minute
				}
				out = append(out, g)
				news = news || g.Version != prev.Version || g.Error != prev.Error
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(out) == 0 && len(drop) == 0 {
		return nil
	}
	saved, err := l.Store.SaveAppVersions(ctx, out, drop, evs)
	if err != nil {
		return err
	}
	if len(saved) > 0 && l.Publish != nil {
		l.Publish(saved)
	}
	if news && l.Changed != nil {
		l.Changed()
	}
	return nil
}

// read asks an app at each of its ports. What didn't answer keeps the version
// it last said, with the reason.
func (l *Loop) read(ctx context.Context, ports []port, now time.Time) []store.AppVersion {
	ctx, cancel := context.WithTimeout(ctx, l.PerApp)
	defer cancel()
	out := make([]store.AppVersion, len(ports))
	asked := false
	for i, p := range ports {
		app := p.ident.App
		r := store.AppVersion{ServiceID: p.svc.ID, App: app, ReadAt: now}
		var v string
		var err error
		if Reads(app) {
			asked = true
			v, err = l.open(ctx, p)
		} else {
			var found bool
			v, found, err = l.Logins.AppVersion(ctx, home.ServiceKey(p.svc.ID), app)
			asked = asked || found
			if !found {
				r.Error = store.NeedsLogin
				out[i] = r
				continue
			}
			if v = Clean(app, v); v == "" && err == nil {
				err = errors.New("it doesn't say a version")
			}
		}
		if err != nil {
			r.Error = err.Error()
			r.Version, r.Since = p.prev.Version, p.prev.Since
		} else {
			r.Version, r.Since = v, now
			if p.prev.Version == v {
				r.Since = p.prev.Since
			}
		}
		out[i] = r
	}
	if asked { // the widget sits on another port of the same app
		for i := range out {
			if out[i].Error == store.NeedsLogin {
				out[i].Error = anotherPort
			}
		}
	}
	return out
}

// open asks an app that needs no login.
func (l *Loop) open(ctx context.Context, p port) (string, error) {
	src := sources[p.ident.App]
	last := errors.New("no address to ask")
	for _, base := range bases(p) {
		for _, path := range src.paths {
			code, body, err := l.Get.Fetch(ctx, base+path, p.svc.Check.Insecure)
			switch {
			case err != nil:
				last = err
			case code != http.StatusOK:
				last = fmt.Errorf("%s: HTTP %d", path, code)
			default:
				said := src.find(body)
				if v := Clean(p.ident.App, said); v != "" {
					return v, nil
				}
				last = fmt.Errorf("%s: no version in the answer", path)
				if said != "" && len(said) <= 60 {
					last = fmt.Errorf("it runs a build without a number (%s)", said)
				}
			}
			if ctx.Err() != nil {
				return "", last
			}
		}
	}
	return "", last
}

// bases are where the app may live: at the root of the address its page ended
// at (the same host: internal/home follows nothing else), or in the folder.
func bases(p port) []string {
	u, err := url.Parse(cmp.Or(p.ident.FinalURL, p.svc.Check.Target))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil
	}
	root := u.Scheme + "://" + u.Host
	out := []string{root}
	folder, _, more := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	if folder != "" && more {
		out = append(out, root+"/"+(&url.URL{Path: folder}).EscapedPath())
	}
	return out
}

// changes is the news of one app: another version than before, said once
// however many ports it answers at. Never on first sight.
func changes(key string, ports []port, got []store.AppVersion, now time.Time) []model.Event {
	var out []model.Event
	told := map[string]bool{}
	for i, g := range got {
		p := ports[i]
		was := p.prev.Version
		if was == "" || g.Version == "" || g.Version == was || told[was+"|"+g.Version] {
			continue
		}
		told[was+"|"+g.Version] = true
		name := Name(g.App)
		out = append(out, model.Event{TS: now, Kind: model.EventVersionChanged, DeviceID: p.svc.DeviceID, ServiceID: strconv.FormatInt(p.svc.ID, 10),
			Subject: diff.VersionSubject(key), Summary: fmt.Sprintf("%s: %s %s → %s", cmp.Or(p.svc.DeviceName, "?"), name, was, g.Version),
			Before: map[string]any{"version": was, "since": p.prev.Since}, After: map[string]any{"version": g.Version, "kind": "app", "name": name}})
	}
	return out
}
