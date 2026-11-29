package faceplate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
)

// Cache is where online results are kept (store.devicetype_cache).
type Cache interface {
	CacheGet(ctx context.Context, key string) (data []byte, fetched time.Time, ok bool, err error)
	CachePut(ctx context.Context, key string, data []byte, fetched time.Time) error
}

// Fetcher is the opt-in online lookup (faceplates.online, default off;
// decision 0003 layer 3). It fetches one device-type file at a time from the
// NetBox library, found through the repo's file index, and Ubiquiti's public
// catalog for unknown UniFi codes. Only vendor and model names leave the
// network. Results (found or not) are cached for a day; every fetch is logged;
// failures are non-fatal.
type Fetcher struct {
	Ref    string // devicetype-library git ref
	Client *http.Client
	Cache  Cache
	Log    *slog.Logger
	TTL    time.Duration // default 24h

	// Base URLs (tests point these at a local server).
	TreeURL, RawURL, UniFiURL string

	mu       sync.Mutex // one fetch at a time; they are rare
	failedAt time.Time  // last failed index/file fetch: back off for an hour
}

const backoff = time.Hour

// NewFetcher returns a Fetcher for the public endpoints.
func NewFetcher(ref string, cache Cache, log *slog.Logger) *Fetcher {
	if ref == "" {
		ref = "master"
	}
	return &Fetcher{Ref: ref, Cache: cache, Log: log, Client: &http.Client{Timeout: 30 * time.Second},
		TreeURL:  "https://api.github.com/repos/netbox-community/devicetype-library/git/trees/",
		RawURL:   "https://raw.githubusercontent.com/netbox-community/devicetype-library/",
		UniFiURL: catalog.UniFiURL}
}

func (f *Fetcher) ttl() time.Duration {
	if f.TTL > 0 {
		return f.TTL
	}
	return 24 * time.Hour
}

// cached returns a fresh cache entry.
func (f *Fetcher) cached(ctx context.Context, key string) ([]byte, bool) {
	b, at, ok, err := f.Cache.CacheGet(ctx, key)
	if err != nil || !ok || time.Since(at) > f.ttl() {
		return nil, false
	}
	return b, true
}

func (f *Fetcher) put(ctx context.Context, key string, v any) {
	b, err := json.Marshal(v)
	if err == nil {
		err = f.Cache.CachePut(ctx, key, b, time.Now())
	}
	if err != nil {
		f.Log.Warn("faceplates: online cache write", "key", key, "err", err)
	}
}

func (f *Fetcher) get(ctx context.Context, u string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "rackward")
	resp, err := f.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("GET %s: response larger than %d bytes", u, limit)
	}
	return b, nil
}

// index returns the library's device-type file paths (fetched at most daily).
func (f *Fetcher) index(ctx context.Context) ([]string, error) {
	key := "netbox-index:" + f.Ref
	if b, ok := f.cached(ctx, key); ok {
		var ps []string
		if json.Unmarshal(b, &ps) == nil && len(ps) > 0 {
			return ps, nil
		}
	}
	if time.Since(f.failedAt) < backoff {
		return nil, errors.New("library index: last fetch failed; retrying within the hour")
	}
	f.Log.Info("faceplates: fetching the device-type library index", "ref", f.Ref)
	b, err := f.get(ctx, f.TreeURL+url.PathEscape(f.Ref)+"?recursive=1", 64<<20)
	if err != nil {
		f.failedAt = time.Now()
		return nil, err
	}
	var tree struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"tree"`
		Truncated bool `json:"truncated"`
	}
	if err := json.Unmarshal(b, &tree); err != nil {
		return nil, fmt.Errorf("library index: %w", err)
	}
	var ps []string
	for _, t := range tree.Tree {
		if t.Type == "blob" && strings.HasPrefix(t.Path, "device-types/") && strings.HasSuffix(t.Path, ".yaml") {
			ps = append(ps, t.Path)
		}
	}
	if len(ps) == 0 {
		return nil, errors.New("library index: no device types listed")
	}
	if tree.Truncated {
		f.Log.Warn("faceplates: library index was truncated by GitHub; some models can't be found online")
	}
	f.put(ctx, key, ps)
	return ps, nil
}

// LookupType finds and fetches the first model's device-type file.
func (f *Fetcher) LookupType(ctx context.Context, vendor string, models []string) (*catalog.DeviceType, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v := catalog.Norm(vendor)
	for _, m := range models {
		key := "netbox:" + v + ":" + catalog.Norm(m)
		if b, ok := f.cached(ctx, key); ok {
			var t *catalog.DeviceType
			if json.Unmarshal(b, &t) == nil && t != nil {
				return t, nil
			}
			continue // looked up recently: not found
		}
		ps, err := f.index(ctx)
		if err != nil {
			return nil, err
		}
		p := findPath(ps, v, m)
		if p == "" {
			f.put(ctx, key, nil)
			continue
		}
		f.Log.Info("faceplates: fetching device type", "vendor", vendor, "model", m, "file", p)
		b, err := f.get(ctx, f.RawURL+url.PathEscape(f.Ref)+"/"+escapePath(p), 1<<20)
		if err != nil {
			f.failedAt = time.Now()
			return nil, err
		}
		t, err := catalog.ParseType(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		f.put(ctx, key, t) // nil (no physical ports) caches as "not found"
		if t != nil {
			return t, nil
		}
	}
	return nil, nil
}

// findPath picks device-types/<Vendor>/<Model>.yaml for a model (and a
// normalized vendor, "" = any vendor).
func findPath(ps []string, vendor, model string) string {
	n := catalog.Norm(model)
	if n == "" {
		return ""
	}
	for _, p := range ps {
		dir, file := path.Split(strings.TrimPrefix(p, "device-types/"))
		dv := catalog.Norm(strings.TrimSuffix(dir, "/"))
		if vendor != "" && !strings.HasPrefix(dv, vendor) && !strings.HasPrefix(vendor, dv) {
			continue
		}
		if catalog.Norm(strings.TrimSuffix(file, ".yaml")) == n {
			return p
		}
	}
	return ""
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

// LookupUniFi resolves an unknown UniFi model code with a fresh copy of
// Ubiquiti's public catalog (fetched at most daily; only the derived table is kept).
func (f *Fetcher) LookupUniFi(ctx context.Context, code string) (catalog.UniFiModel, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	const key = "unifi-models"
	var tbl catalog.UniFiTable
	if b, ok := f.cached(ctx, key); ok && json.Unmarshal(b, &tbl) == nil {
		m, ok := tbl.Models[strings.ToUpper(code)]
		return m, ok
	}
	f.Log.Info("faceplates: fetching the UniFi device catalog", "code", code)
	b, err := f.get(ctx, f.UniFiURL, 8<<20)
	if err == nil {
		tbl, err = catalog.UniFiTableFrom(b)
	}
	if err != nil {
		f.Log.Warn("faceplates: UniFi catalog fetch failed", "err", err)
		f.put(ctx, key, catalog.UniFiTable{Models: map[string]catalog.UniFiModel{}}) // don't retry for a day
		return catalog.UniFiModel{}, false
	}
	f.put(ctx, key, tbl)
	m, ok := tbl.Models[strings.ToUpper(code)]
	return m, ok
}
