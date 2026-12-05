package demo_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/demo"
	"github.com/Bestbow35/rackward/internal/scheduler"
	"github.com/Bestbow35/rackward/internal/store"
)

// M27 on the demo: the summary a widget reads comes from the built-in lab, and
// a token (made directly in the store, as the Settings page would) reads it
// where an anonymous request is refused.
func TestSummaryOnTheDemo(t *testing.T) {
	ctx := context.Background()
	log := slog.New(slog.DiscardHandler)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "demo.db"), log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg, err := demo.Config(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Now().Add(-time.Hour)}
	l := demo.New(c.Now)
	sched := &scheduler.Scheduler{Collectors: l.Collectors(), Store: st, Interval: cfg.Schedule.Collectors,
		Timeout: cfg.Schedule.CollectorTimeout, GoneAfter: cfg.Schedule.GoneAfterCycles, HealthEvery: cfg.Schedule.Health,
		HealthRules: cfg.Health, Log: log, Now: c.Now}
	loop := &scheduler.CheckLoop{Store: st, Interval: cfg.Schedule.Checks, Retry: cfg.Services.Retry,
		Timeout: cfg.Services.Timeout, Discoverer: l, RunCheck: l.RunCheck, Rescan: time.Hour, Log: log, Now: c.Now}
	for range 2 {
		if _, err := sched.RunCycle(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := loop.Discover(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := loop.RunRound(ctx); err != nil {
			t.Fatal(err)
		}
		c.Add(30 * time.Second)
	}

	get := func(url string, hdr ...string) (int, string) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	collectors := make([]api.CollectorInfo, 0, len(l.Collectors()))
	for _, col := range l.Collectors() {
		collectors = append(collectors, api.CollectorInfo{Name: col.Name(), Kind: col.Kind()})
	}

	// The demo has no login: the summary is open, and says tokens aren't needed.
	open := httptest.NewServer(api.New(api.Deps{Log: log, Store: st, Data: st, Collectors: collectors,
		Auth: api.AuthConfig{Mode: api.AuthNone, Demo: true, Tokens: st}}))
	t.Cleanup(open.Close)
	code, body := get(open.URL + "/api/summary")
	if code != http.StatusOK {
		t.Fatalf("summary: %d %s", code, body)
	}
	var sum api.Summary
	if err := json.Unmarshal([]byte(body), &sum); err != nil {
		t.Fatal(err)
	}
	if sum.V != 1 || sum.Devices.Total < 5 || sum.Devices.Up == 0 || sum.Guests.Total == 0 || sum.Services.Total == 0 ||
		sum.Scan.Sources == 0 || sum.Scan.Last == nil || sum.Scan.Failed != 0 {
		t.Errorf("the demo's summary looks empty: %s", body)
	}
	if sum.Devices.Up+sum.Devices.Down+sum.Devices.Unknown != sum.Devices.Total ||
		sum.Services.Up+sum.Services.Down+sum.Services.Unknown != sum.Services.Total {
		t.Errorf("the parts don't add up: %s", body)
	}
	if code, body := get(open.URL + "/api/tokens"); code != http.StatusOK || !strings.Contains(body, `"enabled":false`) {
		t.Errorf("tokens with no login: %d %s", code, body)
	}

	// With a login, a token reads the same numbers and nothing else.
	locked := httptest.NewServer(api.New(api.Deps{Log: log, Store: st, Data: st, Collectors: collectors,
		Auth: api.AuthConfig{Mode: api.AuthPassword, PasswordHash: []byte("$2a$04$unused"), Tokens: st}}))
	t.Cleanup(locked.Close)
	if code, _ := get(locked.URL + "/api/summary"); code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", code)
	}
	secret := "rwt_demo-token-for-the-test-0123456789abcdef"
	if _, err := st.CreateToken(ctx, store.APIToken{Name: "widget", Hint: "cdef", Scopes: []string{"read"}, Created: time.Now()}, sha256Hex(secret)); err != nil {
		t.Fatal(err)
	}
	if code, again := get(locked.URL+"/api/summary", "Authorization", "Bearer "+secret); code != http.StatusOK || !strings.Contains(again, `"v":1`) {
		t.Errorf("token: %d %s", code, again)
	}
	if code, _ := get(locked.URL+"/api/notes", "Authorization", "Bearer "+secret); code != http.StatusForbidden {
		t.Errorf("a token on notes: %d", code)
	}
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
