package demo

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// The demo's widget answers (M32): the same synthetic answers as
// testdata/widgets (TestDemoWidgetAnswers keeps them equal), served in
// process. No network.
//
//go:embed widgets/*.json
var widgetAnswers embed.FS

var (
	answersOnce sync.Once
	answers     map[string]map[string]json.RawMessage
)

func loadAnswers() map[string]map[string]json.RawMessage {
	answersOnce.Do(func() {
		answers = map[string]map[string]json.RawMessage{}
		ents, _ := widgetAnswers.ReadDir("widgets")
		for _, e := range ents {
			b, err := widgetAnswers.ReadFile("widgets/" + e.Name())
			if err != nil {
				continue
			}
			var m map[string]json.RawMessage
			if json.Unmarshal(b, &m) == nil {
				answers[strings.TrimSuffix(e.Name(), ".json")] = m
			}
		}
	})
	return answers
}

// widgetRT answers a demo widget's requests: a guest that's stopped refuses
// (the card goes stale), a running one answers from widgetAnswers.
type widgetRT struct {
	l    *Lab
	slug string
}

func (rt widgetRT) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer func() { _ = r.Body.Close() }()
	}
	port := r.URL.Port()
	if port == "" {
		port = map[string]string{"https": "443"}[r.URL.Scheme]
		if port == "" {
			port = "80"
		}
	}
	a, ok := rt.l.weather(r.URL)
	if !ok && rt.slug == "calendar" {
		a, ok = rt.l.calendar(r.URL)
	}
	if ok {
		return &http.Response{StatusCode: http.StatusOK, Status: "OK", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
			Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(a)),
			ContentLength: int64(len(a)), Request: r}, nil
	}
	n, _ := strconv.Atoi(port)
	g, _, found := findPort(r.URL.Hostname(), n)
	if !found || !g.running(rt.l.state()) {
		return nil, fmt.Errorf("dial tcp %s: connection refused", net.JoinHostPort(r.URL.Hostname(), port))
	}
	ans := loadAnswers()[rt.slug]
	key := r.Method + " " + r.URL.Path
	if r.Method == http.MethodPost && r.Body != nil {
		body, _ := io.ReadAll(r.Body)
		if names, err := httpx.RPCNames(body); err == nil && len(names) == 1 {
			if _, ok := ans[key+" "+names[0]]; ok {
				key += " " + names[0]
			}
		}
	}
	a, ok = ans[key]
	status := http.StatusOK
	if !ok {
		status, a = http.StatusNotFound, json.RawMessage(`{"error":"not found"}`)
	}
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(a)),
		ContentLength: int64(len(a)), Request: r}, nil
}

// WidgetTransport is the demo's network for widgets: each widget's requests
// are answered in process.
func (l *Lab) WidgetTransport(slug string) widgets.Transport {
	return func(o httpx.Options) (*http.Client, error) {
		o.Transport = widgetRT{l: l, slug: slug}
		return httpx.New(o)
	}
}

// WidgetSlugs are the widgets the demo has answers for.
func WidgetSlugs() []string {
	var out []string
	for s := range loadAnswers() {
		out = append(out, s)
	}
	return out
}

// widgetSettings are the demo widgets' own settings (beyond the key).
var widgetSettings = map[string]map[string]string{
	"bookstack":   {"token_id": "demo"},
	"openwrt":     {"interface": "eth1", "username": "demo"},
	"pihole":      {"version": "6"},
	"npm":         {"username": "demo@example.invalid"},
	"qbittorrent": {"username": "demo"},
}

// WidgetStore is what seeding needs from the store.
type WidgetStore interface {
	WebIdents(ctx context.Context) (map[string]store.WebIdent, error)
	HomeWidgets(ctx context.Context) ([]store.HomeWidget, error)
}

// SeedWidgets adds a widget to every demo card whose app has demo answers and
// no widget yet. It returns how many it added; call it again once more apps
// are recognised.
func SeedWidgets(ctx context.Context, st WidgetStore, m *widgets.Manager) (int, error) {
	idents, err := st.WebIdents(ctx)
	if err != nil {
		return 0, err
	}
	ws, err := st.HomeWidgets(ctx)
	if err != nil {
		return 0, err
	}
	// One widget per card: a card folds every service of an app on a host.
	have := map[string]bool{}
	for _, w := range ws {
		have[w.TileKey] = true
		if u, err := url.Parse(w.URL); err == nil {
			have[w.Slug+"@"+u.Hostname()] = true
		}
	}
	ans := loadAnswers()
	added := 0
	var errs []error
	for key, id := range idents {
		if !id.OK || id.App == "" || have[key] {
			continue
		}
		for _, d := range widgets.ForApp(id.App) {
			if _, ok := ans[d.Slug]; !ok {
				continue
			}
			u, err := url.Parse(id.Target)
			if err != nil || have[d.Slug+"@"+u.Hostname()] {
				continue
			}
			have[d.Slug+"@"+u.Hostname()] = true
			c := widgets.Config{Tile: key, Slug: d.Slug, URL: u.Scheme + "://" + u.Host, Settings: map[string]string{},
				Secrets: map[string]*string{}}
			for k, v := range widgetSettings[d.Slug] {
				if d.HasInput(k) {
					c.Settings[k] = v
				}
			}
			for _, s := range d.Secrets() {
				v := "demo-" + s
				c.Secrets[s] = &v
			}
			if _, err := m.Add(ctx, c); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", d.Slug, err))
				continue
			}
			added++
			break
		}
	}
	return added, errors.Join(errs...)
}
