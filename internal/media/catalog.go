package media

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/backend"
	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/safe"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

// CatalogStore is what the catalog needs from the database.
type CatalogStore interface {
	MediaSources(ctx context.Context) ([]store.MediaSource, error)
	AddMediaSource(ctx context.Context, m store.MediaSource) error
	UpdateMediaSource(ctx context.Context, m store.MediaSource, keepKey bool) error
	DeleteMediaSource(ctx context.Context, name string) error
	SetMediaIcon(ctx context.Context, app string, data []byte, typ, hash string) error
	MediaIcon(ctx context.Context, app string) (data []byte, typ string, err error)
	Services(ctx context.Context) ([]store.Service, error)
	LoadMedia(ctx context.Context) (*store.MediaState, error)
	LoadState(ctx context.Context) (*diff.State, error)
	Setting(ctx context.Context, key string) (value string, ok bool, err error)
	SetSetting(ctx context.Context, key, value string) error
}

// Catalog is the list of media apps: the ones in config.yaml (read-only)
// and the ones added in the UI (stored with their key encrypted, decision
// 0014). The media loop asks it for Sources every round, so changes apply
// without a restart.
type Catalog struct {
	Config  []config.MediaApp
	Store   CatalogStore
	Box     *secret.Box // nil: UI-added apps can't be stored
	Timeout time.Duration
	Log     *slog.Logger
	Changed func()        // an app was added, edited or removed (the loop reads again)
	Viewed  func()        // someone looks at the Media page (the loop reads more often)
	Every   time.Duration // between the loop's rounds while nobody looks
	// Transport, when set, replaces the network for every request: reads, tests and suggestions (the demo).
	Transport http.RoundTripper
	ProbeGap  time.Duration
	// Rediscover scans every guest's ports again (nil: discovery is off). LookAgain does it first.
	Rediscover func(context.Context) error

	mu      sync.Mutex
	clients map[string]*Source // fingerprint → source with its client
	smu     sync.Mutex
	sugAt   time.Time
	sug     []Suggestion
}

// Where an app comes from.
const (
	FromConfig = "config"
	FromUI     = "ui"
)

// AppInfo is an app as the UI may see it: never its key.
type AppInfo struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	URL      string `json:"url"`
	Insecure bool   `json:"insecure"`
	Enabled  bool   `json:"enabled"`
	From     string `json:"from"`
	KeySet   bool   `json:"key_set"`
	KeyError string `json:"key_error,omitempty"`
	NeedsKey bool   `json:"needs_key"`
	// A custom app's (decision 0134).
	RunsOn  string `json:"runs_on,omitempty"`
	SendsTo string `json:"sends_to,omitempty"`
	// Icon: a bundled icon's name, or "upload" with the image's hash (decision 0138).
	Icon     string `json:"icon,omitempty"`
	IconHash string `json:"icon_hash,omitempty"`
}

// AppInput is an add/edit from the UI. APIKey nil = keep the stored one.
type AppInput struct {
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	URL      string  `json:"url"`
	APIKey   *string `json:"api_key,omitempty"`
	Insecure bool    `json:"insecure"`
	Enabled  *bool   `json:"enabled,omitempty"`
	// A custom app's (decision 0134); nil in an edit = as it was. Its URL may be empty, so an edit always gives it.
	RunsOn  *string `json:"runs_on,omitempty"`
	SendsTo *string `json:"sends_to,omitempty"`
	Icon    *string `json:"icon,omitempty"`
}

func text(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

// ErrInvalid wraps field problems.
type ErrInvalid struct{ Problems []config.FieldProblem }

func (e *ErrInvalid) Error() string {
	var parts []string
	for _, p := range e.Problems {
		parts = append(parts, p.Field+": "+p.Message)
	}
	return strings.Join(parts, "; ")
}

// Errors for the API.
var (
	ErrFromConfig = errors.New("this app is defined in config.yaml: edit it there")
	ErrNoBox      = errors.New("no secret key: apps can't be added in the UI")
)

func (c *Catalog) log() *slog.Logger {
	if c.Log == nil {
		return slog.Default()
	}
	return c.Log
}

func context4(name string) string { return "media:" + strings.ToLower(name) }

func (c *Catalog) inConfig(name string) bool {
	for _, a := range c.Config {
		if strings.EqualFold(a.Name, name) {
			return true
		}
	}
	return false
}

// List returns every app, config ones first.
func (c *Catalog) List(ctx context.Context) ([]AppInfo, error) {
	var out []AppInfo
	for _, a := range c.Config {
		out = append(out, AppInfo{Name: a.Name, Kind: a.Kind, URL: a.URL, Insecure: a.Insecure, Enabled: a.On(),
			From: FromConfig, KeySet: a.APIKey != "", NeedsKey: config.MediaNeedsKey(a.Kind), RunsOn: a.RunsOn, SendsTo: a.SendsTo, Icon: a.Icon})
	}
	ms, err := c.Store.MediaSources(ctx)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		if c.inConfig(m.Name) {
			continue
		}
		info := AppInfo{Name: m.Name, Kind: m.Kind, URL: m.URL, Insecure: m.Insecure, Enabled: m.Enabled, From: FromUI,
			KeySet: m.SealedKey != "", NeedsKey: config.MediaNeedsKey(m.Kind), RunsOn: m.RunsOn, SendsTo: m.SendsTo,
			Icon: m.Icon, IconHash: m.IconHash}
		if m.SealedKey != "" {
			if c.Box == nil {
				info.KeyError = ErrNoBox.Error()
			} else if _, err := c.Box.Open(m.SealedKey, context4(m.Name)); err != nil {
				info.KeyError = "the stored key can't be read (the secret key changed?): enter it again"
			}
		}
		out = append(out, info)
	}
	return out, nil
}

// Sources returns the enabled apps with their keys, for the media loop.
// Clients are reused while an app's settings stay the same.
func (c *Catalog) Sources(ctx context.Context) ([]*Source, error) {
	var want []*Source
	for _, a := range c.Config {
		if a.On() {
			want = append(want, &Source{App: App{Name: a.Name, Kind: a.Kind, URL: strings.TrimSuffix(a.URL, "/"), RunsOn: a.RunsOn, SendsTo: a.SendsTo},
				Key: a.APIKey, Insecure: a.Insecure})
		}
	}
	ms, err := c.Store.MediaSources(ctx)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		if !m.Enabled || c.inConfig(m.Name) {
			continue
		}
		key := ""
		if m.SealedKey != "" {
			if c.Box == nil {
				c.log().Warn("media app skipped: no secret key to read its API key", "app", m.Name)
				continue
			}
			if key, err = c.Box.Open(m.SealedKey, context4(m.Name)); err != nil {
				c.log().Warn("media app skipped: its stored key can't be read; enter it again", "app", m.Name)
				continue
			}
		}
		want = append(want, &Source{App: App{Name: m.Name, Kind: m.Kind, URL: strings.TrimSuffix(m.URL, "/"), RunsOn: m.RunsOn, SendsTo: m.SendsTo}, Key: key,
			Insecure: m.Insecure})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clients == nil {
		c.clients = map[string]*Source{}
	}
	next := map[string]*Source{}
	out := make([]*Source, 0, len(want))
	for _, s := range want {
		fp := strings.Join([]string{s.Name, s.Kind, s.URL, KeyID(s.Key), strconv.FormatBool(s.Insecure), s.RunsOn, s.SendsTo}, "|")
		if old, ok := c.clients[fp]; ok {
			next[fp] = old
			out = append(out, old)
			continue
		}
		if err := c.prepare(s); err != nil {
			c.log().Error("media app skipped", "app", s.Name, "err", err)
			continue
		}
		next[fp] = s
		out = append(out, s)
	}
	for fp, old := range c.clients {
		if _, kept := next[fp]; !kept {
			old.close()
		}
	}
	c.clients = next
	return out, nil
}

// Refresh has every app read again now, libraries included (decision 0046).
func (c *Catalog) Refresh() {
	if c.Changed != nil {
		c.Changed()
	}
}

// Watched says that someone looks at the Media page now (decision 0121).
func (c *Catalog) Watched() {
	if c.Viewed != nil {
		c.Viewed()
	}
}

// Interval is how often the apps are read while nobody looks.
func (c *Catalog) Interval() time.Duration { return c.Every }

// prepare builds an app's client.
func (c *Catalog) prepare(s *Source) error {
	s.transport = c.Transport
	return s.build(c.Timeout, c.log())
}

func (s *Source) close() {
	for _, c := range []*http.Client{s.client, s.slow} {
		if c != nil {
			c.CloseIdleConnections()
		}
	}
}

func (c *Catalog) check(in AppInput, key string) error {
	a := config.MediaApp{Name: in.Name, Kind: in.Kind, URL: in.URL, APIKey: key, Insecure: in.Insecure, RunsOn: text(in.RunsOn), SendsTo: text(in.SendsTo), Icon: text(in.Icon)}
	probs, _ := config.CheckMediaApp(a)
	if len(probs) > 0 {
		return &ErrInvalid{Problems: probs}
	}
	return nil
}

// Add stores a new UI-added app (its key encrypted).
func (c *Catalog) Add(ctx context.Context, in AppInput) error {
	if c.Box == nil {
		return ErrNoBox
	}
	in.Name, in.URL = strings.TrimSpace(in.Name), strings.TrimSuffix(strings.TrimSpace(in.URL), "/")
	if c.inConfig(in.Name) {
		return ErrFromConfig
	}
	key := ""
	if in.APIKey != nil {
		key = strings.TrimSpace(*in.APIKey)
	}
	if err := c.check(in, key); err != nil {
		return err
	}
	m := store.MediaSource{Name: in.Name, Kind: in.Kind, URL: in.URL, Insecure: in.Insecure, Enabled: in.Enabled == nil || *in.Enabled,
		RunsOn: text(in.RunsOn), SendsTo: text(in.SendsTo), Icon: text(in.Icon)}
	if key != "" {
		sealed, err := c.Box.Seal(key, context4(in.Name))
		if err != nil {
			return err
		}
		m.SealedKey = sealed
	}
	if err := c.Store.AddMediaSource(ctx, m); err != nil {
		return err
	}
	c.log().Info("media app added", "app", in.Name, "kind", in.Kind)
	c.changed()
	return nil
}

// keyAgain: a stored key isn't sent to another server (decision 0131).
const keyAgain = "enter it again: the address changed, and a stored key isn't sent to another one"

// Update edits a UI-added app; a nil APIKey keeps the stored key.
func (c *Catalog) Update(ctx context.Context, name string, in AppInput) error {
	if c.inConfig(name) {
		return ErrFromConfig
	}
	if c.Box == nil {
		return ErrNoBox
	}
	cur, err := c.stored(ctx, name)
	if err != nil {
		return err
	}
	in.Name, in.Kind = cur.Name, cur.Kind // name and kind are fixed: remove and add to change them
	in.URL = strings.TrimSuffix(strings.TrimSpace(in.URL), "/")
	if in.URL == "" && cur.Kind != config.MediaCustom {
		in.URL = cur.URL
	}
	if in.RunsOn == nil {
		in.RunsOn = &cur.RunsOn
	}
	if in.SendsTo == nil {
		in.SendsTo = &cur.SendsTo
	}
	if in.Icon == nil {
		in.Icon = &cur.Icon
	}
	icon := text(in.Icon)
	if icon == store.MediaIconUpload && cur.Icon == icon {
		in.Icon = nil // its uploaded image stays; "upload" is no bundled icon's name
	}
	keep := in.APIKey == nil
	if keep && cur.SealedKey != "" && !config.SameServer(cur.URL, in.URL) {
		return &ErrInvalid{Problems: []config.FieldProblem{{Field: "api_key", Message: keyAgain}}}
	}
	key := ""
	if keep {
		if cur.SealedKey != "" {
			if key, err = c.Box.Open(cur.SealedKey, context4(name)); err != nil {
				key = "" // unreadable: validation asks for a new one
			}
		}
	} else {
		key = strings.TrimSpace(*in.APIKey)
	}
	if err := c.check(in, key); err != nil {
		return err
	}
	m := store.MediaSource{Name: name, URL: in.URL, Insecure: in.Insecure, Enabled: cur.Enabled, RunsOn: text(in.RunsOn), SendsTo: text(in.SendsTo),
		Icon: icon}
	if in.Enabled != nil {
		m.Enabled = *in.Enabled
	}
	if !keep && key != "" {
		if m.SealedKey, err = c.Box.Seal(key, context4(name)); err != nil {
			return err
		}
	}
	if err := c.Store.UpdateMediaSource(ctx, m, keep); err != nil {
		return err
	}
	c.log().Info("media app edited", "app", name, "key_replaced", !keep)
	c.changed()
	return nil
}

// SetIcon stores the image uploaded for a UI-added custom app (decision 0138). The caller has checked that it is one.
func (c *Catalog) SetIcon(ctx context.Context, name string, data []byte, typ, hash string) error {
	if c.inConfig(name) {
		return ErrFromConfig
	}
	return c.Store.SetMediaIcon(ctx, name, data, typ, hash)
}

// Icon returns the image uploaded for a custom app, and its type.
func (c *Catalog) Icon(ctx context.Context, name string) (data []byte, typ string, err error) {
	return c.Store.MediaIcon(ctx, name)
}

// Remove deletes a UI-added app.
func (c *Catalog) Remove(ctx context.Context, name string) error {
	if c.inConfig(name) {
		return ErrFromConfig
	}
	if err := c.Store.DeleteMediaSource(ctx, name); err != nil {
		return err
	}
	c.log().Info("media app removed", "app", name)
	c.changed()
	return nil
}

func (c *Catalog) stored(ctx context.Context, name string) (store.MediaSource, error) {
	ms, err := c.Store.MediaSources(ctx)
	if err != nil {
		return store.MediaSource{}, err
	}
	for _, m := range ms {
		if strings.EqualFold(m.Name, name) {
			return m, nil
		}
	}
	return store.MediaSource{}, store.ErrNotFound
}

func (c *Catalog) changed() {
	c.smu.Lock()
	c.sugAt = time.Time{} // suggestions depend on what's configured
	c.smu.Unlock()
	if c.Changed != nil {
		c.Changed()
	}
}

// TestResult is what a connection test found.
type TestResult struct {
	OK      bool    `json:"ok"`
	Version string  `json:"version,omitempty"`
	Error   string  `json:"error,omitempty"`
	Issues  []Issue `json:"issues,omitempty"`
	Stats   []Stat  `json:"stats,omitempty"`
}

// arrAppName: Sonarr/Radarr/Prowlarr name themselves in system/status.
var arrAppName = regexp.MustCompile(`(?i)"appName"\s*:\s*"([a-z]+)"`)

// Test reads an app once (its own state, GET only) and reports what it saw.
// A nil APIKey uses the stored key of the app named in.Name.
func (c *Catalog) Test(ctx context.Context, in AppInput) TestResult {
	in.URL = strings.TrimSuffix(strings.TrimSpace(in.URL), "/")
	key := ""
	switch {
	case in.APIKey != nil:
		key = strings.TrimSpace(*in.APIKey)
	case in.Name != "":
		at := ""
		if cur, err := c.stored(ctx, in.Name); err == nil && cur.SealedKey != "" && c.Box != nil {
			key, _ = c.Box.Open(cur.SealedKey, context4(cur.Name))
			at = cur.URL
		}
		for _, a := range c.Config {
			if strings.EqualFold(a.Name, in.Name) {
				key, at = a.APIKey, a.URL
			}
		}
		if key != "" && !config.SameServer(at, in.URL) {
			return TestResult{Error: "API key: " + keyAgain}
		}
	}
	if in.Kind == config.MediaCustom && in.URL == "" {
		return TestResult{Error: "it has no address to test"}
	}
	if err := c.check(AppInput{Name: "test", Kind: in.Kind, URL: in.URL, Insecure: in.Insecure}, key); err != nil {
		return TestResult{Error: err.Error()}
	}
	src := &Source{App: App{Name: "test", Kind: in.Kind, URL: in.URL}, Key: key, Insecure: in.Insecure, transport: c.Transport}
	f, err := NewFetcher([]*Source{src}, min(c.Timeout, 15*time.Second), 1, c.log())
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	defer src.close()
	w := &raw{r: collector.Raw{}}
	m := meta{At: time.Now().UTC(), Apps: []App{src.App}}
	mb, _ := json.Marshal(m)
	w.put("apps.json", mb)
	f.phase1(ctx, src, w)
	snap, err := Parse(w.r)
	if err != nil || len(snap.Apps) != 1 {
		return TestResult{Error: "unexpected answer"}
	}
	a := snap.Apps[0]
	res := TestResult{OK: a.Up, Version: a.Version, Error: a.Error, Issues: a.Issues, Stats: a.Stats}
	if a.Up && in.Kind == "fileflows" && key != "" { // up, but the token reads nothing
		var v ffWeb
		_ = json.Unmarshal(w.r["test/web.json"], &v)
		if len(a.Stats) == 0 || v.Fenrus != "" && v.Fenrus != ffOK {
			res.OK = false
			if len(a.Issues) > 0 {
				res.Error = a.Issues[len(a.Issues)-1].Message
			}
		}
	}
	if a.Up && (IsManager(in.Kind) || in.Kind == "prowlarr") {
		if m := arrAppName.FindSubmatch(w.r["test/system/status.json"]); m != nil && !strings.EqualFold(string(m[1]), in.Kind) {
			res.OK, res.Error = false, fmt.Sprintf("this is %s, not %s: choose that kind", m[1], in.Kind)
		}
	}
	if a.Up && isMediaBrowser(in.Kind) { // the two answer alike
		var v mbInfo
		_ = json.Unmarshal(w.r["test/info.json"], &v)
		if is := strings.Contains(v.ProductName, "Jellyfin"); is != (in.Kind == config.MediaJellyfin) {
			other := map[bool]string{true: config.MediaJellyfin, false: config.MediaEmby}[is]
			res.OK, res.Error = false, fmt.Sprintf("this is %s, not %s: choose that kind", playerName(other), playerName(in.Kind))
		}
	}
	return res
}

// --- suggestions ---

// Suggestion is a media app found on a discovered service, not configured yet.
type Suggestion struct {
	Kind    string `json:"kind"`
	URL     string `json:"url"`
	Device  string `json:"device,omitempty"`
	Version string `json:"version,omitempty"`
	Name    string `json:"name"` // a proposed app name
	// AlsoAt: the same app reached through another host's port forward.
	AlsoAt []Forward `json:"also_at,omitempty"`
	// Hidden: somebody said that it is set up already, or not wanted (issue 40).
	Hidden bool `json:"hidden,omitempty"`
}

// Forward is an app's address on a host that forwards ports to it (a router
// VM, a reverse proxy).
type Forward struct {
	URL    string `json:"url"`
	Device string `json:"device,omitempty"`
}

// sameApp: two answers can be one app (same kind, port and, when both are
// known, version).
func sameApp(a, b Suggestion) bool {
	_, pa := hostPort(a.URL, 0)
	_, pb := hostPort(b.URL, 0)
	return a.Kind == b.Kind && pa == pb && (a.Version == "" || b.Version == "" || a.Version == b.Version)
}

// mergeForwards folds port forwards into the app they reach. A host that
// answers as two or more different media apps forwards ports (one machine rarely
// runs several of them on their default ports and *also* has each one at its
// own address). Its answer for an app is folded into that app's own suggestion
// when exactly one other host answers the same way, or dropped when exactly
// one app set up already is that app. Anything less certain stays listed.
func mergeForwards(found []Suggestion, configured []AppInfo) []Suggestion {
	kinds := map[string]map[string]bool{} // host → kinds it answers as
	for _, s := range found {
		h, _ := hostPort(s.URL, 0)
		if kinds[h] == nil {
			kinds[h] = map[string]bool{}
		}
		kinds[h][s.Kind] = true
	}
	drop := map[int]bool{}
	also := map[int][]Forward{}
	for i, s := range found {
		h, _ := hostPort(s.URL, 0)
		if len(kinds[h]) < 2 {
			continue
		}
		var own []int
		for j, t := range found {
			if th, _ := hostPort(t.URL, 0); j != i && th != h && len(kinds[th]) < 2 && sameApp(s, t) {
				own = append(own, j)
			}
		}
		if len(own) == 1 {
			also[own[0]] = append(also[own[0]], Forward{URL: s.URL, Device: s.Device})
			drop[i] = true
			continue
		}
		if len(own) == 0 {
			n := 0
			for _, a := range configured {
				if sameApp(s, Suggestion{Kind: a.Kind, URL: a.URL}) {
					n++
				}
			}
			if n == 1 {
				drop[i] = true
			}
		}
	}
	out := make([]Suggestion, 0, len(found))
	for i, s := range found {
		if drop[i] {
			continue
		}
		s.AlsoAt = also[i]
		out = append(out, s)
	}
	return out
}

// suggestTTL: detection runs at most this often.
const suggestTTL = 10 * time.Minute

// LookAgain scans the guests' ports again and suggests from that: an app
// installed since the last scan is found at once.
func (c *Catalog) LookAgain(ctx context.Context) ([]Suggestion, error) {
	if c.Rediscover != nil {
		if err := c.Rediscover(ctx); err != nil {
			c.log().Warn("looking for media apps: the port scan didn't finish", "err", err)
		}
	}
	c.smu.Lock()
	c.sugAt = time.Time{}
	c.smu.Unlock()
	return c.Suggest(ctx)
}

// Suggest tells which discovered HTTP services are media apps that aren't
// configured yet. Each candidate gets a few unauthenticated GETs (no key is
// ever sent); nothing is added until the user saves it with a key.
func (c *Catalog) Suggest(ctx context.Context) ([]Suggestion, error) {
	c.smu.Lock()
	defer c.smu.Unlock()
	if !c.sugAt.IsZero() && time.Since(c.sugAt) < suggestTTL {
		return c.sug, nil
	}
	apps, err := c.List(ctx)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, a := range apps {
		h, p := hostPort(a.URL, 0)
		have[net.JoinHostPort(h, strconv.Itoa(p))] = true
	}
	// Addresses other apps reach a configured app at (a port forward) are that app.
	if st, err := c.Store.LoadMedia(ctx); err == nil {
		for _, a := range st.Apps {
			for _, al := range a.Aliases {
				have[al] = true
			}
		}
	}
	svcs, err := c.Store.Services(ctx)
	if err != nil {
		return nil, err
	}
	covered := c.covered(ctx, apps, svcs, have)
	type cand struct{ url, device string }
	var cands []cand
	seen := map[string]bool{}
	for _, v := range svcs {
		if v.Check.Kind != "http" || !v.DevicePresent || v.Check.Status == "down" {
			continue
		}
		base := strings.TrimSuffix(v.Check.Target, "/")
		h, p := hostPort(base, 0)
		hp := net.JoinHostPort(h, strconv.Itoa(p))
		if h == "" || have[hp] || seen[hp] || covered[v.ID] {
			continue
		}
		seen[hp] = true
		cands = append(cands, cand{base, v.DeviceName})
	}
	client := &http.Client{Timeout: 20 * time.Second, // per request: get() bounds each one
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // reading public status pages only, no key sent
			Proxy: nil, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if c.Transport != nil {
		client.Transport = c.Transport
	}
	var mu sync.Mutex
	var out []Suggestion
	sem := make(chan struct{}, 8)
	var wg safe.Group
	for _, cd := range cands {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			kind, version := identify(ctx, client, cd.url)
			if kind == "" {
				return
			}
			mu.Lock()
			out = append(out, Suggestion{Kind: kind, URL: cd.url, Device: cd.device, Version: version})
			mu.Unlock()
		})
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].URL < out[j].URL }) // stable input for the merge
	out = mergeForwards(sameServer(ctx, client, out, apps), apps)
	hidden := c.hidden(ctx)
	for i := range out {
		out[i].Hidden = slices.Contains(hidden, out[i].URL)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].URL < out[j].URL
	})
	taken := map[string]bool{}
	for _, a := range apps {
		taken[strings.ToLower(a.Name)] = true
	}
	for i := range out {
		name := out[i].Kind
		for n := 2; taken[name]; n++ {
			name = out[i].Kind + "-" + strconv.Itoa(n)
		}
		taken[name] = true
		out[i].Name = name
	}
	c.sug, c.sugAt = out, time.Now()
	c.log().Info("media apps detected", "candidates", len(cands), "found", len(out))
	return out, nil
}

// covered are the services behind the apps set up already: an app added by its
// name on a reverse proxy is the one the proxy sends that name to (issue 40).
// The addresses the proxy uses go into have.
func (c *Catalog) covered(ctx context.Context, apps []AppInfo, svcs []store.Service, have map[string]bool) map[int64]bool {
	out := map[int64]bool{}
	st, err := c.Store.LoadState(ctx)
	if err != nil {
		c.log().Warn("looking for media apps: what the proxies' names lead to isn't known", "err", err)
		return out
	}
	find := backend.New(st, svcs)
	add := func(s *store.Service) {
		if s != nil {
			out[s.ID] = true
		}
	}
	for _, a := range apps {
		h, p := hostPort(a.URL, 0)
		if h == "" {
			continue
		}
		_, svc := find.Find(h, strconv.Itoa(p), "")
		add(svc)
		at := ""
		if u, err := url.Parse(a.URL); err == nil {
			at = u.Path
		}
		for _, r := range st.Routes {
			if !r.Enabled || !strings.EqualFold(r.Host, h) || !strings.HasPrefix(at+"/", strings.TrimSuffix(r.Path, "/")+"/") {
				continue
			}
			_, svc := find.Route(r)
			add(svc)
			if bh, bp, _, ok := backend.Split(r.Backend); ok {
				have[net.JoinHostPort(bh, bp)] = true
			}
		}
	}
	return out
}

// sameServer drops what says the same ID as a media server set up already, at
// whatever address. Asked without a key, as identify does.
func sameServer(ctx context.Context, client *http.Client, found []Suggestion, apps []AppInfo) []Suggestion {
	known := map[string]map[string]bool{} // kind → IDs of the ones set up; read when first needed
	return slices.DeleteFunc(found, func(s Suggestion) bool {
		if s.Kind != config.MediaPlex && !isMediaBrowser(s.Kind) {
			return false
		}
		if known[s.Kind] == nil {
			known[s.Kind] = map[string]bool{}
			for _, a := range apps {
				if a.Kind == s.Kind {
					if id := serverID(ctx, client, a.Kind, strings.TrimSuffix(a.URL, "/")); id != "" {
						known[s.Kind][id] = true
					}
				}
			}
		}
		return len(known[s.Kind]) > 0 && known[s.Kind][serverID(ctx, client, s.Kind, s.URL)]
	})
}

var rePlexID = regexp.MustCompile(`machineIdentifier="([^"]+)"`)

// serverID is the ID a media server gives to anybody who asks; "" = none.
func serverID(ctx context.Context, client *http.Client, kind, base string) string {
	if kind == config.MediaPlex {
		if code, _, b := get(ctx, client, base+"/identity"); code == 200 {
			if m := rePlexID.FindSubmatch(b); m != nil {
				return string(m[1])
			}
		}
		return ""
	}
	var v mbInfo
	if code, _, b := get(ctx, client, base+"/System/Info/Public"); code == 200 {
		_ = json.Unmarshal(b, &v)
	}
	return v.ID
}

// settingHidden holds the addresses of the suggestions somebody hid.
const settingHidden = "media.hidden"

func (c *Catalog) hidden(ctx context.Context) []string {
	v, ok, err := c.Store.Setting(ctx, settingHidden)
	if err != nil || !ok {
		return nil
	}
	var out []string
	_ = json.Unmarshal([]byte(v), &out)
	return out
}

// HideSuggestion hides a suggestion, or shows it again. Only one that is
// listed now can be hidden (store.ErrNotFound).
func (c *Catalog) HideSuggestion(ctx context.Context, at string, hide bool) error {
	c.smu.Lock()
	defer c.smu.Unlock()
	i := slices.IndexFunc(c.sug, func(s Suggestion) bool { return s.URL == at })
	if hide && i < 0 {
		return store.ErrNotFound
	}
	list := slices.DeleteFunc(c.hidden(ctx), func(u string) bool { return u == at })
	if hide {
		list = append(list, at)
	}
	b, err := json.Marshal(nonNilURLs(list))
	if err != nil {
		return err
	}
	if err := c.Store.SetSetting(ctx, settingHidden, string(b)); err != nil {
		return err
	}
	if i >= 0 {
		c.sug = slices.Clone(c.sug) // the old list may be on its way out
		c.sug[i].Hidden = hide
	}
	return nil
}

func nonNilURLs(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// get fetches path without any credentials (up to 64 KiB), within 4 s.
func get(ctx context.Context, c *http.Client, url string) (int, http.Header, []byte) {
	return getWithin(ctx, c, url, 4*time.Second)
}

func getWithin(ctx context.Context, c *http.Client, url string, d time.Duration) (int, http.Header, []byte) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, nil
	}
	resp, err := c.Do(req) //nolint:gosec // G107: a discovered service's own address
	if err != nil {
		return 0, nil, nil
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode, resp.Header, b
}

var (
	reTitle   = regexp.MustCompile(`(?i)<title>([^<]*)</title>`)
	reSabAuth = regexp.MustCompile(`^\s*\{\s*"auth"\s*:\s*"(apikey|nzbkey|badkey|login|None)"\s*\}\s*$`)
	reVersion = regexp.MustCompile(`"version"\s*:\s*"([^"]+)"`)
	reMachine = regexp.MustCompile(`machineIdentifier="[^"]+"[^>]*version="([^"]+)"|version="([^"]+)"[^>]*machineIdentifier=`)
)

// identify tells which media app answers at base, from its public endpoints.
func identify(ctx context.Context, c *http.Client, base string) (kind, version string) {
	// Seerr / Overseerr / Jellyseerr: public status with a commit tag.
	if code, _, b := get(ctx, c, base+"/api/v1/status"); code == 200 && strings.Contains(string(b), `"commitTag"`) {
		if m := reVersion.FindSubmatch(b); m != nil {
			version = string(m[1])
		}
		return config.MediaSeerr, version
	}
	// Tofa: tells whether it has an owner yet, and its version beside its health.
	if code, _, b := get(ctx, c, base+"/api/v1/auth/status"); code == 200 && identifyTofa(b) {
		if _, _, hb := get(ctx, c, base+"/api/v1/health"); hb != nil {
			if m := reVersion.FindSubmatch(hb); m != nil {
				version = string(m[1])
			}
		}
		return config.MediaTofa, version
	}
	// HolyArrs: its version is only for those signed in.
	if code, _, b := get(ctx, c, base+"/api/v1/auth/state"); code == 200 {
		if _, _, page := get(ctx, c, base+"/login"); identifyHolyArrs(b, page) {
			return config.MediaHolyArrs, ""
		}
	}
	// Plex: /identity names the server.
	if code, _, b := get(ctx, c, base+"/identity"); code == 200 && strings.Contains(string(b), "machineIdentifier") {
		if m := reMachine.FindSubmatch(b); m != nil {
			version = string(m[1]) + string(m[2])
		}
		return config.MediaPlex, version
	}
	// Emby / Jellyfin: both say who they are without a key; only Jellyfin names its product.
	for _, p := range []string{"/System/Info/Public", "/emby/System/Info/Public"} {
		code, _, b := get(ctx, c, base+p)
		var v struct{ ID, ServerName, Version, ProductName string }
		if code != 200 || json.Unmarshal(b, &v) != nil || v.ID == "" || v.ServerName == "" || v.Version == "" {
			continue
		}
		if strings.Contains(v.ProductName, "Jellyfin") {
			return config.MediaJellyfin, v.Version
		}
		return config.MediaEmby, v.Version
	}
	// FileFlows: its status counts files.
	if code, _, b := get(ctx, c, base+"/api/status"); code == 200 && strings.Contains(string(b), `"processed"`) &&
		strings.Contains(string(b), `"queue"`) {
		return config.MediaFileFlows, ""
	}
	code, hdr, b := get(ctx, c, base+"/")
	// FileFlows without its API (a subscription feature): its web page.
	if code == 200 && strings.Contains(string(b), "<title>FileFlows</title>") {
		if m := reFFVersion.FindSubmatch(b); m != nil {
			version = string(m[1])
		}
		return config.MediaFileFlows, version
	}
	// FlareSolverr answers / with its status; Byparr redirects to its docs.
	if code == 200 && strings.Contains(string(b), "FlareSolverr is ready") {
		if m := reVersion.FindSubmatch(b); m != nil {
			version = string(m[1])
		}
		return config.MediaFlareSolverr, version
	}
	if code >= 300 && code < 400 && strings.HasSuffix(hdr.Get("Location"), "/docs") {
		// Byparr's health check starts a browser: give it time.
		if hc, _, hb := getWithin(ctx, c, base+"/health", 15*time.Second); hc == 200 && strings.Contains(strings.ToLower(string(hb)), "ok") {
			return config.MediaFlareSolverr, ""
		}
	}
	// qBittorrent: its web UI's title.
	if m := reTitle.FindSubmatch(b); m != nil && strings.Contains(strings.ToLower(string(m[1])), "qbittorrent") {
		if vc, _, vb := get(ctx, c, base+"/api/v2/app/version"); vc == 200 {
			version = strings.TrimPrefix(strings.TrimSpace(string(vb)), "v")
		}
		return config.MediaQBittorrent, version
	}
	// Bazarr: its web page's title. Its version needs the key.
	if m := reTitle.FindSubmatch(b); code == 200 && m != nil && strings.TrimSpace(string(m[1])) == "Bazarr" {
		return config.MediaBazarr, ""
	}
	// SABnzbd: says which key it wants, and its version, without one.
	if ac, _, ab := get(ctx, c, base+"/api?output=json&mode=auth"); ac == 200 && reSabAuth.Match(ab) {
		if _, _, vb := get(ctx, c, base+"/api?output=json&mode=version"); vb != nil {
			if m := reVersion.FindSubmatch(vb); m != nil {
				version = string(m[1])
			}
		}
		return config.MediaSABnzbd, version
	}
	// Navidrome: says who it is, also when it refuses.
	if nc, _, nb := get(ctx, c, base+"/rest/ping?f=json"); nc == 200 {
		if v, ok := identifyNavidrome(nb); ok {
			return config.MediaNavidrome, v
		}
	}
	// Audiobookshelf: its status page names it.
	if ac, _, ab := get(ctx, c, base+"/status"); ac == 200 {
		if v, ok := identifyAudiobookshelf(ab); ok {
			return config.MediaAudiobookshelf, v
		}
	}
	// Sonarr / Radarr / Lidarr / Chaptarr / Prowlarr: /ping, then the login page names the app.
	if pc, _, pb := get(ctx, c, base+"/ping"); pc == 200 && strings.Contains(string(pb), `"OK"`) {
		_, _, lb := get(ctx, c, base+"/login")
		page := strings.ToLower(string(lb))
		if m := reTitle.FindSubmatch(b); m != nil {
			page += " " + strings.ToLower(string(m[1]))
		}
		for _, k := range []string{config.MediaChaptarr, config.MediaSonarr, config.MediaRadarr, config.MediaLidarr, config.MediaProwlarr} {
			if strings.Contains(page, k) {
				return k, ""
			}
		}
	}
	return "", ""
}

// Lend returns an enabled app's kind, address, TLS choice and key, for one
// home widget read (M32, decision 0065: no copy). Never for the API.
func (c *Catalog) Lend(ctx context.Context, name string) (kind, url string, insecure bool, key string, err error) {
	for _, a := range c.Config {
		if strings.EqualFold(a.Name, name) {
			if !a.On() {
				return "", "", false, "", fmt.Errorf("media app %s is off", name)
			}
			return a.Kind, strings.TrimSuffix(a.URL, "/"), a.Insecure, a.APIKey, nil
		}
	}
	m, err := c.stored(ctx, name)
	if err != nil {
		return "", "", false, "", err
	}
	if !m.Enabled {
		return "", "", false, "", fmt.Errorf("media app %s is off", name)
	}
	if m.SealedKey != "" {
		if c.Box == nil {
			return "", "", false, "", ErrNoBox
		}
		if key, err = c.Box.Open(m.SealedKey, context4(m.Name)); err != nil {
			return "", "", false, "", fmt.Errorf("media app %s: its stored key can't be read; enter it again", name)
		}
	}
	return m.Kind, strings.TrimSuffix(m.URL, "/"), m.Insecure, key, nil
}
