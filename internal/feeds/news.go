package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/updates"
)

// settingSeen remembers, per thing that runs, the newer version and the
// security holes already told (decision 0122).
const settingSeen = "updates.seen"

// newsMax: more news than this in one look is told as one event.
const newsMax = 3

// NewsStore is what News reads and writes.
type NewsStore interface {
	Store
	LoadState(ctx context.Context) (*diff.State, error)
	SaveEventsOnce(ctx context.Context, evs []model.Event, quiet time.Duration) ([]model.Event, error)
}

// News raises update_available and security_issue when a newer version, or a
// high or critical CVE, becomes known for something that runs. It looks
// nothing up: it compares what the Updates page shows with what it showed
// before. Never on first sight: adding a source, or switching online checks
// on, isn't news about everything it brings.
type News struct {
	Store    NewsStore
	Settings *Settings
	Publish  func([]model.Event)
	Log      *slog.Logger
	Now      func() time.Time

	mu sync.Mutex
}

// seenItem is what was known about one running thing at the last look.
type seenItem struct {
	Latest string `json:"latest,omitempty"` // "" = up to date
	Ver    bool   `json:"ver,omitempty"`    // something said whether it's up to date
	// CVEs already known; nil until they were looked up once.
	CVEs []string `json:"cves,omitempty"`
	CVE  bool     `json:"cve,omitempty"` // they were looked up
	At   int64    `json:"at"`            // unix day it was last there: forgotten after 30
}

const (
	day      = 24 * 60 * 60
	seenDays = 30
)

// Look compares and raises what's new. Safe to call after every cycle and
// after every online lookup.
func (n *News) Look(ctx context.Context) {
	n.mu.Lock()
	defer n.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := n.look(ctx); err != nil && ctx.Err() == nil && n.Log != nil {
		n.Log.Warn("updates: news not worked out", "err", err)
	}
}

func (n *News) look(ctx context.Context) error {
	now := time.Now()
	if n.Now != nil {
		now = n.Now()
	}
	st, err := n.Store.LoadState(ctx)
	if err != nil {
		return err
	}
	running, err := RunningNow(ctx, n.Store)
	if err != nil {
		return err
	}
	var known updates.Known
	if n.Settings.Online(ctx) {
		cache, err := n.Store.ReleaseCache(ctx)
		if err != nil {
			return err
		}
		known = KnownFrom(cache)
	}
	was := map[string]seenItem{}
	old, ok, err := n.Store.Setting(ctx, settingSeen)
	if err != nil {
		return err
	}
	if ok {
		if err := json.Unmarshal([]byte(old), &was); err != nil {
			was = map[string]seenItem{} // start over: first sight again
		}
	}
	ignored, err := n.Store.IgnoredUpdates(ctx)
	if err != nil {
		return err
	}
	items := updates.MarkIgnored(updates.Assess(running, st.Updates, known), ignored)
	names := map[string]string{}
	for i := range st.Devices {
		d := &st.Devices[i]
		names[d.ID] = first(d.Name, d.Hostname, d.MgmtIP)
	}
	is, news, holes := compare(items, known, was, names, now.Unix()/day)
	b, err := json.Marshal(is)
	if err != nil {
		return err
	}
	if string(b) == old {
		return nil
	}
	evs := append(news.events(model.EventUpdateAvailable, now), holes.events(model.EventSecurityIssue, now)...)
	// Remembered first: a crash in between loses one message rather than
	// sending it again and again.
	if err := n.Store.SetSetting(ctx, settingSeen, string(b)); err != nil {
		return err
	}
	saved, err := n.Store.SaveEventsOnce(ctx, evs, 0)
	if err != nil {
		return err
	}
	if len(saved) > 0 && n.Publish != nil {
		n.Publish(saved)
	}
	return nil
}

func first(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// headline is one piece of news: the same version for several devices is one.
type headline struct {
	name    string // "nginx"
	what    string // "1.29.0" or "CVE-2026-1234"
	text    string // "nginx 1.29.0 is available", without where
	devices []string
	ids     []string // their device IDs
	detail  map[string]any
}

type headlines []headline

func (hs *headlines) add(h headline, device, id string) {
	i := slices.IndexFunc(*hs, func(x headline) bool { return x.name == h.name && x.what == h.what })
	if i < 0 {
		i = len(*hs)
		*hs = append(*hs, h)
	}
	x := &(*hs)[i]
	if device != "" && !slices.Contains(x.devices, device) {
		x.devices = append(x.devices, device)
	}
	if id != "" && !slices.Contains(x.ids, id) {
		x.ids = append(x.ids, id)
	}
}

// compare returns what is known now, and what of it is news. What the user
// ignores is known, never news.
func compare(items []updates.Item, known updates.Known, was map[string]seenItem, names map[string]string, today int64) (map[string]seenItem, headlines, headlines) {
	is := map[string]seenItem{}
	for k, s := range was { // a source that fails for a while isn't forgotten
		if today-s.At < seenDays {
			is[k] = s
		}
	}
	var news, holes headlines
	for _, it := range items {
		p := was[it.Key]
		next := seenItem{Latest: p.Latest, Ver: p.Ver, CVEs: p.CVEs, CVE: p.CVE, At: today}
		checked := it.Status != updates.Unknown
		latest := it.Latest
		if latest == "" && it.Packages > 0 {
			latest = "packages"
		}
		if checked {
			next.Latest, next.Ver = latest, true
			if p.Ver && latest != "" && latest != p.Latest && it.Ignored == "" {
				h := headline{name: it.Name, what: latest, text: fmt.Sprintf("%s %s is available", it.Name, latest),
					detail: map[string]any{"name": it.Name, "version": it.Version, "latest": latest}}
				if latest == "packages" {
					h.text, h.what = fmt.Sprintf("%s has %d package updates", it.Name, it.Packages), it.Key
				}
				news.add(h, names[it.DeviceID], it.DeviceID)
			}
		}
		if cp := cpeOf(it.Product); cp != "" {
			if _, ok := known.Checked[updates.CVEKey(cp)]; ok {
				next.CVE = true
				next.CVEs = nil
				for _, c := range it.CVEs {
					if c.Severity != "HIGH" && c.Severity != "CRITICAL" {
						continue
					}
					next.CVEs = append(next.CVEs, c.ID)
					if !p.CVE || it.Ignored != "" || slices.Contains(p.CVEs, c.ID) {
						continue
					}
					text := fmt.Sprintf("Security hole in %s %s: %s (%s)", it.Name, it.Version, c.ID, strings.ToLower(c.Severity))
					if c.Fixed != "" {
						text += ", fixed in " + c.Fixed
					}
					holes.add(headline{name: it.Name, what: c.ID, text: text,
						detail: map[string]any{"name": it.Name, "version": it.Version, "cve": c.ID, "severity": c.Severity, "fixed": c.Fixed}},
						names[it.DeviceID], it.DeviceID)
				}
				slices.Sort(next.CVEs)
			}
		}
		// Until something says whether it is up to date, it hasn't been seen.
		if next.Ver || next.CVE {
			is[it.Key] = next
		}
	}
	return is, news, holes
}

// cpeOf is a product's CPE ("" when it has none).
func cpeOf(id string) string {
	for i := range updates.Products {
		if updates.Products[i].ID == id && id != "" {
			return updates.Products[i].CPE
		}
	}
	return ""
}

func (h *headline) sentence() string {
	switch n := len(h.devices); {
	case n == 0:
		return h.text
	case n <= 2:
		return h.text + " (" + strings.Join(h.devices, ", ") + ")"
	default:
		return fmt.Sprintf("%s (%s and %d more)", h.text, h.devices[0], n-1)
	}
}

// events makes one event per headline, or one for all when there are many.
func (hs headlines) events(kind model.EventKind, now time.Time) []model.Event {
	if len(hs) == 0 {
		return nil
	}
	prefix := "update"
	if kind == model.EventSecurityIssue {
		prefix = "cve"
	}
	if len(hs) > newsMax {
		var names []string
		for _, h := range hs {
			if !slices.Contains(names, h.name) {
				names = append(names, h.name)
			}
		}
		what := fmt.Sprintf("%d updates are available", len(hs))
		if kind == model.EventSecurityIssue {
			what = fmt.Sprintf("%d serious security holes became known", len(hs))
		}
		all := make([]string, 0, len(hs))
		for i := range hs {
			all = append(all, hs[i].sentence())
		}
		if len(names) > 6 {
			names = append(names[:6], fmt.Sprintf("%d more", len(names)-6))
		}
		return []model.Event{{TS: now, Kind: kind, Subject: prefix + "s", Summary: what + ": " + strings.Join(names, ", "),
			After: map[string]any{"list": all}}}
	}
	var out []model.Event
	for i := range hs {
		h := &hs[i]
		e := model.Event{TS: now, Kind: kind, Subject: prefix + ":" + h.name, Summary: h.sentence(), After: h.detail}
		if len(h.ids) == 1 {
			e.DeviceID = h.ids[0]
		}
		out = append(out, e)
	}
	return out
}
