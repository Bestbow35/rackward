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
