package home

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Bestbow35/rackward/internal/safe"
	"github.com/Bestbow35/rackward/internal/store"
)

// LoopStore is what the loop needs from the database. It writes web_ident only.
type LoopStore interface {
	Services(ctx context.Context) ([]store.Service, error)
	WebIdents(ctx context.Context) (map[string]store.WebIdent, error)
	SaveWebIdent(ctx context.Context, w store.WebIdent) error
	PruneWebIdents(ctx context.Context, keep map[string]bool) (int, error)
}

// SourceRef is a source's web UI to read.
type SourceRef struct {
	Name     string
	Kind     string
	URL      string
	Insecure bool
}

// LinkRef is a link added by hand, to read.
type LinkRef struct {
	Key string // "link:<n>"
	URL string
}

// Loop reads the page and icon of every web service, source UI and link that
// is new, whose address changed, or that was read more than Stale ago.
type Loop struct {
	Store   LoopStore
	Sources func(ctx context.Context) ([]SourceRef, error) // nil = no source tiles
	Reader  Reader
	// Links lists the links added by hand, read with LinkReader (a local-only
	// reader: NewLocalReader). Either nil = links aren't read.
	Links      func(ctx context.Context) ([]LinkRef, error)
	LinkReader Reader
	Every      time.Duration // how often to look for work; default 1 min
	Stale      time.Duration // read again after; default 24 h
	Retry      time.Duration // a failed read again after; default 1 h
	PerRead    time.Duration // one service's page + icon; default 10 s
	Parallel   int           // reads in flight; default 8
	Log        *slog.Logger
	Changed    func() // a tile's app, title or icon changed

	once sync.Once
	trig chan struct{}
	all  atomic.Bool
}

func (l *Loop) init() {
	l.once.Do(func() {
		l.trig = make(chan struct{}, 1)
		if l.Every <= 0 {
			l.Every = time.Minute
		}
		if l.Stale <= 0 {
			l.Stale = 24 * time.Hour
		}
		if l.Retry <= 0 {
			l.Retry = time.Hour
		}
		if l.PerRead <= 0 {
			l.PerRead = 10 * time.Second
		}
		if l.Parallel <= 0 {
			l.Parallel = 8
		}
		if l.Log == nil {
			l.Log = slog.New(slog.DiscardHandler)
		}
	})
}

// Trigger asks for a round now (a new service was found, or the user asked).
func (l *Loop) Trigger() {
	l.init()
	select {
	case l.trig <- struct{}{}:
	default:
	}
}

// Refresh asks for every page to be read again now.
func (l *Loop) Refresh() {
	l.all.Store(true)
	l.Trigger()
}

// Run reads until ctx ends.
func (l *Loop) Run(ctx context.Context) error {
	l.init()
	t := time.NewTicker(l.Every)
	defer t.Stop()
	for {
		if _, err := l.Round(ctx, l.all.Swap(false)); err != nil && ctx.Err() == nil {
			l.Log.Warn("start page: reading services", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		case <-l.trig:
		}
	}
}

type job struct {
	key, target string
	insecure    bool
	reader      Reader
	prev        store.WebIdent
	had         bool
}

// Round reads what is due (everything with all = true) and returns how many
// reads changed what a tile shows.
func (l *Loop) Round(ctx context.Context, all bool) (int, error) {
	l.init()
	svcs, err := l.Store.Services(ctx)
	if err != nil {
		return 0, err
	}
	have, err := l.Store.WebIdents(ctx)
	if err != nil {
		return 0, err
	}
	keep := map[string]bool{}
	var jobs []job
	add := func(key, target string, insecure bool, rd Reader) {
		keep[key] = true
		prev, had := have[key]
		now := time.Now()
		due := all || !had || prev.Target != target || now.Sub(prev.ReadAt) >= l.Stale ||
			(!prev.OK && now.Sub(prev.ReadAt) >= l.Retry)
		if due {
			jobs = append(jobs, job{key: key, target: target, insecure: insecure, reader: rd, prev: prev, had: had})
		}
	}
	for _, s := range svcs {
		t := s.Check.Target
		if s.Check.Kind != "http" || (!strings.HasPrefix(t, "http://") && !strings.HasPrefix(t, "https://")) {
			continue
		}
		add(ServiceKey(s.ID), t, s.Check.Insecure, l.Reader)
	}
	if l.Sources != nil {
		refs, err := l.Sources(ctx)
		if err != nil {
			l.Log.Warn("start page: listing sources", "err", err)
		}
		for _, r := range refs {
			if _, ok := SourceApps[r.Kind]; ok {
				if u := webURL(r.URL); u != "" {
					add(SourceKey(r.Name), u, r.Insecure, l.Reader)
				}
			}
		}
	}
	if l.Links != nil && l.LinkReader != nil {
		links, err := l.Links(ctx)
		if err != nil {
			l.Log.Warn("start page: listing links", "err", err)
		}
		for _, k := range links {
			if strings.HasPrefix(k.URL, "http://") || strings.HasPrefix(k.URL, "https://") {
				add(k.Key, k.URL, false, l.LinkReader) // TLS checked: a link has no insecure switch
			}
		}
	}
	if n, err := l.Store.PruneWebIdents(ctx, keep); err != nil {
		return 0, err
	} else if n > 0 && l.Changed != nil {
		defer l.Changed()
	}

	var mu sync.Mutex
	changed := 0
	sem := make(chan struct{}, l.Parallel)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			var w store.WebIdent
			err := safe.Do(l.Log, "reading a page for Home", func() error { w = l.read(ctx, j); return nil })
			if err != nil || ctx.Err() != nil {
				return
			}
			if err := l.Store.SaveWebIdent(ctx, w); err != nil {
				l.Log.Warn("start page: saving a read", "key", j.key, "err", err)
				return
			}
			if !j.had || w.App != j.prev.App || w.Title != j.prev.Title || w.IconHash != j.prev.IconHash {
				mu.Lock()
				changed++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if changed > 0 {
		l.Log.Info("start page: read web services", "read", len(jobs), "changed", changed)
		if l.Changed != nil {
			l.Changed()
		}
	}
	return changed, ctx.Err()
}

// read reads one page. A failed read keeps what the last good read found, so
// a service that is down keeps its name and icon.
func (l *Loop) read(ctx context.Context, j job) store.WebIdent {
	rctx, cancel := context.WithTimeout(ctx, l.PerRead)
	defer cancel()
	rd := j.reader
	if rd == nil {
		rd = l.Reader
	}
	p, icon, err := rd.Read(rctx, j.target, j.insecure)
	w := store.WebIdent{Key: j.key, Target: j.target, ReadAt: time.Now()}
	if err != nil {
		w.Error = err.Error()
		if j.had && j.prev.Target == j.target {
			w.App, w.Title, w.FinalURL, w.Status = j.prev.App, j.prev.Title, j.prev.FinalURL, j.prev.Status
			w.KeepIcon, w.IconHash = true, j.prev.IconHash // compared only; the store keeps the icon
		}
		return w
	}
	w.OK, w.Status, w.Title, w.FinalURL = true, p.Status, p.Title, p.URL
	if a := Identify(p); a != nil {
		w.App = a.Slug
	}
	if icon != nil {
		sum := sha256.Sum256(icon.Data)
		w.Icon, w.IconType, w.IconHash = icon.Data, icon.Type, hex.EncodeToString(sum[:8])
	}
	return w
}

// ServiceKey and SourceKey name a read.
func ServiceKey(id int64) string { return "service:" + strconv.FormatInt(id, 10) }

// SourceKey names a source's read.
func SourceKey(name string) string { return "source:" + name }
