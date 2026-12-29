package feeds

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/about"
	"github.com/Bestbow35/rackward/internal/appver"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/updates"
)

// RackwardKey is the cache key of Rackward's own newest release.
const RackwardKey = "rackward:release"

// Store is what the loop reads and writes.
type Store interface {
	Versions(ctx context.Context) ([]diff.VersionState, error)
	LoadMedia(ctx context.Context) (*store.MediaState, error)
	ReleaseCache(ctx context.Context) (map[string]store.Cached, error)
	PutReleaseCache(ctx context.Context, cs []store.Cached, before time.Time) error
	Setting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string) error
	IgnoredUpdates(ctx context.Context) (map[string]updates.Ignore, error)
	AppVersions(ctx context.Context) ([]store.AppVersion, error)
}

// Setting keys (the switches in the app; the config gives the defaults).
const (
	SettingOnline   = "updates.online"
	SettingRackward = "updates.rackward_releases"
	// SettingReleaseAlerts: also tell the alert targets about a new release
	// (on unless switched off; only with the release check).
	SettingReleaseAlerts = "updates.release_alerts"
	// settingAnnounced is the release the alert targets were told about.
	settingAnnounced = "updates.release_announced"
)

// Settings are the two opt-in switches.
type Settings struct {
	Store           Store
	OnlineDefault   bool // updates.online in the config
	RackwardDefault bool // updates.rackward_releases in the config
}

func (s *Settings) get(ctx context.Context, key string, def bool) bool {
	if s == nil || s.Store == nil {
		return false
	}
	v, ok, err := s.Store.Setting(ctx, key)
	if err != nil || !ok {
		return def
	}
	return v == "on"
}

// Online reports whether online version and CVE lookups are on.
func (s *Settings) Online(ctx context.Context) bool {
	return s.get(ctx, SettingOnline, s.OnlineDefault)
}

// Rackward reports whether Rackward's own release check is on.
func (s *Settings) Rackward(ctx context.Context) bool {
	return s.get(ctx, SettingRackward, s.RackwardDefault)
}

// Answered reports whether someone has said yes or no to the release check
// (in the app), or the config switches it on. Until then the app asks
// (decision 0047). An unreadable setting counts as answered: never nag over
// an error.
func (s *Settings) Answered(ctx context.Context) bool {
	if s == nil || s.Store == nil || s.RackwardDefault {
		return true
	}
	_, ok, err := s.Store.Setting(ctx, SettingRackward)
	return ok || err != nil
}

// ReleaseAlerts reports whether new releases also go to the alert targets.
func (s *Settings) ReleaseAlerts(ctx context.Context) bool {
	return s.get(ctx, SettingReleaseAlerts, true)
}

// Set turns a switch on or off.
func (s *Settings) Set(ctx context.Context, key string, on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	return s.Store.SetSetting(ctx, key, v)
}

// Loop runs the lookups: at most once per Every for each thing (Rackward's own
// releases hourly), only while its switch is on, one request at a time.
type Loop struct {
	Store    Store
	Fetch    *Fetcher
	Settings *Settings
	CVEs     bool          // with online lookups, NVD too (updates.cves)
	Every    time.Duration // between lookups of one thing (default 24h)
	Delay    time.Duration // before the first round (default 1m: let the first cycle run)
	Log      *slog.Logger
	Now      func() time.Time
	// Changed is called after a round that fetched something.
	Changed func()
	// Version is the Rackward that runs: a newer release is announced.
	Version string
	// Announce tells the alert targets about a release: how many there are,
	// and how many it reached. Optional.
	Announce func(ctx context.Context, r updates.Release) (targets, sent int)

	once    sync.Once
	ownMu   sync.Mutex // one look at Rackward's own releases at a time
	trigger chan struct{}
	wake    chan struct{}
	mu      sync.Mutex
	running bool
	logged  string // the newer release already logged since the start
}

func (l *Loop) init() {
	l.once.Do(func() {
		l.trigger, l.wake = make(chan struct{}, 1), make(chan struct{}, 1)
		if l.Every <= 0 {
			l.Every = 24 * time.Hour
		}
		if l.Log == nil {
			l.Log = slog.Default()
		}
		if l.Now == nil {
			l.Now = time.Now
		}
		if l.Fetch == nil {
			l.Fetch = &Fetcher{}
		}
	})
}

// Trigger asks for a round now (a switch was turned on, "Check now").
func (l *Loop) Trigger() {
	l.init()
	select {
	case l.trigger <- struct{}{}:
	default:
	}
}

// Wake asks for a round of what was never looked up or is due: something new
// runs. Unlike Trigger it asks nothing again.
func (l *Loop) Wake() {
	l.init()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// Running reports whether a round is in progress.
func (l *Loop) Running() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.running
}

// Run does a round after Delay, then checks hourly what's due.
func (l *Loop) Run(ctx context.Context) error {
	l.init()
	delay := l.Delay
	if delay <= 0 {
		delay = time.Minute
	}
	t := time.NewTimer(delay)
	defer t.Stop()
	force := false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		case <-l.wake:
		case <-l.trigger:
			force = true
		}
		l.Round(ctx, force)
		force = false
		t.Reset(time.Hour)
	}
}

// retryAfter: a failed lookup is tried again after this long.
const retryAfter = 6 * time.Hour

// minGap: even "Check now" doesn't fetch a thing again sooner.
const minGap = 10 * time.Minute

// ownEvery is how often Rackward's own releases are looked at, a failed look
// too: new ones come often, and it is one small request (decision 0177).
// ownGap: somebody asking doesn't make it look again sooner.
const (
	ownEvery = time.Hour
	ownGap   = time.Minute
)

// CheckOwn looks for a newer Rackward now, unless that was done in the last
// minute: before the Update button says what it would install (decision 0177).
// Does nothing with the release check off.
func (l *Loop) CheckOwn(ctx context.Context) error {
	l.init()
	return l.own(ctx, ownGap)
}

// own looks at Rackward's own releases when the last look is older than gap.
// It is saved and told at once: the other lookups of a round can take minutes.
func (l *Loop) own(ctx context.Context, gap time.Duration) error {
	l.ownMu.Lock()
	defer l.ownMu.Unlock()
	if !l.Settings.Rackward(ctx) {
		return nil
	}
	cache, err := l.Store.ReleaseCache(ctx)
	if err != nil {
		return err
	}
	now := l.Now().UTC()
	prev, known := cache[RackwardKey]
	if known && now.Sub(prev.FetchedAt) < gap {
		l.announce(ctx, cache) // a message that failed is tried again
		return nil
	}
	jctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	rel, lookErr := l.Fetch.Rackward(jctx, l.Version)
	cancel()
	c := store.Cached{Key: RackwardKey, FetchedAt: now, Data: "{}"}
	if lookErr != nil {
		if ctx.Err() != nil {
			return ctx.Err() // whoever asked left: says nothing about GitHub
		}
		c.Error = lookErr.Error()
		if known {
			c.Data = prev.Data // keep the last good answer, say it's old
		}
		l.Log.Warn("updates: lookup failed", "what", RackwardKey, "err", lookErr)
	} else if b, err := json.Marshal(rel); err == nil {
		c.Data = string(b)
	}
	if err := l.Store.PutReleaseCache(ctx, []store.Cached{c}, now.Add(-30*24*time.Hour)); err != nil {
		return err
	}
	l.announce(ctx, map[string]store.Cached{RackwardKey: c})
	if l.Changed != nil {
		l.Changed()
	}
	return lookErr
}

// Round fetches what's due. force fetches everything not fetched in the
// last minGap.
func (l *Loop) Round(ctx context.Context, force bool) {
	l.init()
	online, own := l.Settings.Online(ctx), l.Settings.Rackward(ctx)
	if !online && !own {
		return
	}
	l.mu.Lock()
	l.running = true
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.running = false
		l.mu.Unlock()
	}()
	if own {
		gap := ownEvery
		if force {
			gap = ownGap
		}
		_ = l.own(ctx, gap) // logged there; the cache keeps the error
	}
	if !online {
		return
	}
	cache, err := l.Store.ReleaseCache(ctx)
	if err != nil {
		l.Log.Warn("updates: cache not read", "err", err)
		return
	}
	now := l.Now().UTC()
	due := func(key string) bool {
		c, ok := cache[key]
		switch {
		case !ok:
			return true
		case force:
			return now.Sub(c.FetchedAt) >= minGap
		case c.Error != "":
			return now.Sub(c.FetchedAt) >= retryAfter
		}
		return now.Sub(c.FetchedAt) >= l.Every
	}
	var jobs []job
	want, err := l.wanted(ctx)
	if err != nil {
		l.Log.Warn("updates: versions not read", "err", err)
	}
	for _, j := range want {
		if due(j.key) {
			jobs = append(jobs, j)
		}
	}
	if len(jobs) == 0 {
		return
	}
	var out []store.Cached
	nvdCalls := 0
	wait := func(ctx context.Context) error {
		gap := 6500 * time.Millisecond // NVD: 5 requests per 30 s without a key
		if l.Fetch.NVDKey != "" {
			gap = 700 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(gap):
			return nil
		}
	}
	for _, j := range jobs {
		if ctx.Err() != nil {
			return
		}
		if j.nvd {
			if nvdCalls > 0 && wait(ctx) != nil {
				return
			}
			nvdCalls++
		}
		jctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		v, err := j.run(jctx, wait)
		cancel()
		c := store.Cached{Key: j.key, FetchedAt: l.Now().UTC(), Data: "{}"}
		if err != nil {
			c.Error = err.Error()
			if prev, ok := cache[j.key]; ok && prev.Error == "" {
				c.Data = prev.Data // keep the last good answer, say it's old
			}
			l.Log.Warn("updates: lookup failed", "what", j.key, "err", err)
		} else if b, err := json.Marshal(v); err == nil {
			c.Data = string(b)
		}
		out = append(out, c)
	}
	if err := l.Store.PutReleaseCache(ctx, out, now.Add(-30*24*time.Hour)); err != nil {
		l.Log.Warn("updates: cache not saved", "err", err)
		return
	}
	l.Log.Info("updates: looked up", "lookups", len(out))
	if l.Changed != nil {
		l.Changed()
	}
}

// announce says that a newer Rackward is out: once per start in the server's
// log, and once per release to the alert targets. With no target, or none
// reached, the next round tries again.
func (l *Loop) announce(ctx context.Context, cache map[string]store.Cached) {
	if !l.Settings.Rackward(ctx) || !about.IsRelease(l.Version) {
		return
	}
	var r updates.Release
	if json.Unmarshal([]byte(cache[RackwardKey].Data), &r) != nil || r.Version == "" ||
		updates.Compare(l.Version, r.Version) >= 0 {
		return
	}
	if l.logged != r.Version {
		l.logged = r.Version
		l.Log.Warn("a newer Rackward is available", "running", l.Version, "newest", r.Version, "notes", r.URL)
	}
	if l.Announce == nil || !l.Settings.ReleaseAlerts(ctx) {
		return
	}
	if told, ok, err := l.Store.Setting(ctx, settingAnnounced); err != nil || (ok && told == r.Version) {
		return
	}
	targets, sent := l.Announce(ctx, r)
	if targets == 0 || sent == 0 {
		return
	}
	if err := l.Store.SetSetting(ctx, settingAnnounced, r.Version); err != nil {
		l.Log.Warn("updates: announced release not saved", "err", err)
	}
}

type waitFunc = func(context.Context) error

type job struct {
	key string
	nvd bool // NVD: spaced out (rate limit)
	run func(ctx context.Context, wait waitFunc) (any, error)
}

// wanted lists the lookups what runs needs: each product's feed and CVEs,
// each image's registry answer. Nothing is looked up twice.
func (l *Loop) wanted(ctx context.Context) ([]job, error) {
	running, err := RunningNow(ctx, l.Store)
	seen := map[string]bool{}
	var out []job
	add := func(j job) {
		if !seen[j.key] {
			seen[j.key] = true
			out = append(out, j)
		}
	}
	for _, r := range running {
		if r.Kind == "container" {
			if im, ok := updates.ParseImage(r.Version); ok {
				add(job{key: updates.ImageKey(im), run: func(ctx context.Context, _ waitFunc) (any, error) { return l.Fetch.Image(ctx, im) }})
			}
			continue
		}
		p := updates.ProductFor(r.Kind, r.Name)
		if p == nil {
			continue
		}
		if feed := p.FeedFor(r.Version); feed != "" {
			add(job{key: updates.FeedKey(feed), run: func(ctx context.Context, _ waitFunc) (any, error) { return l.Fetch.Release(ctx, feed) }})
		}
		if p.CPE != "" && l.CVEs {
			cpe := p.CPE
			add(job{key: updates.CVEKey(cpe), nvd: true,
				run: func(ctx context.Context, wait waitFunc) (any, error) { return l.Fetch.CVEs(ctx, cpe, wait) }})
		}
	}
	return out, err
}

// RunningNow is what runs now: every stored version, the media apps, and the
// web apps that say theirs and that nothing else reads (decision 0147).
func RunningNow(ctx context.Context, st Store) ([]updates.Running, error) {
	vs, err := st.Versions(ctx)
	if err != nil {
		return nil, err
	}
	var out []updates.Running
	for _, v := range vs {
		out = append(out, updates.Running{Key: v.Key, DeviceID: v.DeviceID, Kind: v.Kind, Name: v.Name, Version: v.Version,
			Digest: v.Digest, Since: v.Since})
	}
	m, err := st.LoadMedia(ctx)
	if err != nil {
		return out, err
	}
	if m != nil {
		for _, a := range m.Apps {
			if a.Version != "" {
				out = append(out, updates.Running{Key: "media:" + a.Name, DeviceID: a.DeviceID, Kind: "media", Name: a.Kind,
					Version: a.Version})
			}
		}
	}
	apps, err := st.AppVersions(ctx)
	if err != nil {
		return out, err
	}
	return append(out, appver.Running(apps, appver.Covered(vs, m))...), nil
}

// UnreadNow lists the web apps that are recognised but didn't say their version.
func UnreadNow(ctx context.Context, st Store) ([]appver.Unread, error) {
	apps, err := st.AppVersions(ctx)
	if err != nil || len(apps) == 0 {
		return nil, err
	}
	vs, err := st.Versions(ctx)
	if err != nil {
		return nil, err
	}
	m, err := st.LoadMedia(ctx)
	if err != nil {
		return nil, err
	}
	return appver.UnreadApps(apps, appver.Covered(vs, m)), nil
}

// KnownFrom decodes the cache into what Assess reads.
func KnownFrom(cache map[string]store.Cached) updates.Known {
	k := updates.Known{Releases: map[string]updates.Release{}, Images: map[string]updates.ImageInfo{},
		CVEs: map[string][]updates.CVE{}, Checked: map[string]time.Time{}}
	for key, c := range cache {
		if c.Data == "" || c.Data == "{}" {
			continue
		}
		k.Checked[key] = c.FetchedAt
		switch {
		case strings.HasPrefix(key, "feed:"):
			var r updates.Release
			if json.Unmarshal([]byte(c.Data), &r) == nil {
				k.Releases[key] = r
			}
		case strings.HasPrefix(key, "image:"):
			var i updates.ImageInfo
			if json.Unmarshal([]byte(c.Data), &i) == nil {
				k.Images[key] = i
			}
		case strings.HasPrefix(key, "cve:"):
			var cs []updates.CVE
			if json.Unmarshal([]byte(c.Data), &cs) == nil {
				k.CVEs[key] = cs
			}
		}
	}
	return k
}
