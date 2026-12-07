package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type fakeStore struct{ err error }

func (f fakeStore) Ping(context.Context) error { return f.err }

func newTestServer(t *testing.T, store Pinger, web fstest.MapFS) *httptest.Server {
	t.Helper()
	h := New(Deps{
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store: store,
		Web:   web,
		Build: BuildInfo{Version: "test", Commit: "abc", Date: "now"},
		Auth:  AuthConfig{Mode: AuthNone},
	})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

var site = fstest.MapFS{
	"index.html":    {Data: []byte("<h1>placeholder</h1>")},
	"assets/app.js": {Data: []byte("console.log(1)")},
	".gitkeep":      {Data: nil},
}

func TestHealthz(t *testing.T) {
	srv := newTestServer(t, fakeStore{}, site)
	resp, body := get(t, srv.URL+"/healthz")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("status %d, type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	var got struct {
		Status, Database string
		Build            BuildInfo
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status != "ok" || got.Database != "ok" || got.Build.Version != "test" {
		t.Errorf("body: %s", body)
	}
}

func TestHealthzDegradedWhenDatabaseDown(t *testing.T) {
	srv := newTestServer(t, fakeStore{err: errors.New("boom")}, site)
	resp, body := get(t, srv.URL+"/healthz")
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body, `"degraded"`) {
		t.Errorf("status %d body %s", resp.StatusCode, body)
	}
}

func TestUIRouting(t *testing.T) {
	srv := newTestServer(t, fakeStore{}, site)
	cases := []struct {
		path, wantBody string
		wantCode       int
	}{
		{"/", "placeholder", 200},
		{"/index.html", "placeholder", 200},
		{"/assets/app.js", "console.log", 200},
		{"/topology", "placeholder", 200},   // SPA client route
		{"/devices/42", "placeholder", 200}, // SPA client route
		{"/assets/missing.js", "404", 404},  // real missing asset
		{"/.gitkeep", "404", 404},           // dotfiles never served
		{"/api/nope", `{"error":"not found"}`, 404},
	}
	for _, c := range cases {
		resp, body := get(t, srv.URL+c.path)
		if resp.StatusCode != c.wantCode || !strings.Contains(body, c.wantBody) {
			t.Errorf("%s: status %d body %q", c.path, resp.StatusCode, body)
		}
	}
	resp, _ := get(t, srv.URL+"/")
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("security headers missing")
	}
}

// The page carries its build's ID and /api/session the server's: they match,
// and a different build gives a different ID (so an old tab loads the new one).
func TestPageAndSessionCarryTheUIBuild(t *testing.T) {
	built := func(js string) fstest.MapFS {
		return fstest.MapFS{"index.html": {Data: []byte(`<!doctype html><html><head><title>R</title><script src="/assets/` + js + `"></script></head><body></body></html>`)}}
	}
	uiOf := func(srv *httptest.Server) (page, session string) {
		_, body := get(t, srv.URL+"/devices/1")
		_, page, _ = strings.Cut(body, `<meta name="rackward-ui" content="`)
		page, _, _ = strings.Cut(page, `"`)
		_, js := get(t, srv.URL+"/api/session")
		var s struct{ UI string }
		if err := json.Unmarshal([]byte(js), &s); err != nil {
			t.Fatal(err)
		}
		return page, s.UI
	}
	oldPage, oldSession := uiOf(newTestServer(t, fakeStore{}, built("index-aaa.js")))
	newPage, newSession := uiOf(newTestServer(t, fakeStore{}, built("index-bbb.js")))
	if oldPage == "" || oldPage != oldSession || newPage != newSession {
		t.Fatalf("page and session disagree: %q/%q, %q/%q", oldPage, oldSession, newPage, newSession)
	}
	if oldPage == newPage {
		t.Errorf("two builds share the ID %q", oldPage)
	}
	// No <head> (or no built UI): nothing stamped, nothing claimed.
	if page, session := uiOf(newTestServer(t, fakeStore{}, site)); page != "" || session != "" {
		t.Errorf("headless page: %q/%q, want none", page, session)
	}
}

func TestFallbackPageWithoutBuiltUI(t *testing.T) {
	srv := newTestServer(t, fakeStore{}, fstest.MapFS{})
	resp, body := get(t, srv.URL+"/")
	if resp.StatusCode != 200 || !strings.Contains(body, "make build") {
		t.Errorf("status %d body %q", resp.StatusCode, body)
	}
}

func TestPostToUIIsRejected(t *testing.T) {
	srv := newTestServer(t, fakeStore{}, site)
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+"/", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST / status %d, want 405", resp.StatusCode)
	}
}
