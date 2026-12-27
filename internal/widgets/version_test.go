package widgets

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Bestbow35/rackward/internal/secret"
)

// Apps that say their version only after a login are read with the widget's
// (decision 0147): with its key, and GETs only.
func TestAppVersion(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("%s %s", r.Method, r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/config" && r.Header.Get("Authorization") == "Bearer tok-1":
			_, _ = w.Write([]byte(`{"location_name":"Home","version":"2026.12.3"}`))
		case r.URL.Path == "/api/statistics/" && r.Header.Get("Authorization") == "Token tok-1":
			w.Header().Set("X-Version", "3.6.3")
			_, _ = w.Write([]byte(`{}`))
		case r.URL.Path == "/rest/system/version" && r.Header.Get("X-API-Key") == "tok-1":
			_, _ = w.Write([]byte(`{"version":"v2.2.0","os":"linux"}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{Store: &memStore{}, Box: box}
	ctx := context.Background()
	for _, c := range []struct{ card, slug, app, want string }{
		{"service:1", "homeassistant", "home-assistant", "2026.12.3"},
		{"service:2", "paperlessngx", "paperless", "3.6.3"},
		{"service:3", "syncthing", "syncthing", "v2.2.0"},
	} {
		if !m.VersionApps()[c.app] {
			t.Errorf("%s isn't among the apps", c.app)
		}
		if _, found, err := m.AppVersion(ctx, c.card, c.app); found || err != nil {
			t.Errorf("%s without a widget: %v, %v", c.app, found, err)
		}
		key := "tok-1"
		if _, err := m.Add(ctx, Config{Tile: c.card, Slug: c.slug, URL: srv.URL, Secrets: map[string]*string{"key": &key}}); err != nil {
			t.Fatal(err)
		}
		if v, found, err := m.AppVersion(ctx, c.card, c.app); v != c.want || !found || err != nil {
			t.Errorf("%s = %q, %v, %v", c.app, v, found, err)
		}
	}
}
