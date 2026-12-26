package demo

import (
	"context"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/media"
	"github.com/Bestbow35/rackward/internal/store"
)

// TestDemoMedia: the demo's media apps are read in process through the real fetcher, with something at every stage the
// Media page explains (decision 0087).
func TestDemoMedia(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	l := New(func() time.Time { return now })
	cfg, err := Config(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Media.Apps) != 9 {
		t.Fatalf("%d media apps, want 9", len(cfg.Media.Apps))
	}
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "p.db"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	cat := &media.Catalog{Config: cfg.Media.Apps, Store: db, Transport: l.MediaTransport(), Log: slog.New(slog.DiscardHandler)}
	ready, err := cat.Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f, err := media.NewFetcher(ready, 5*time.Second, 50, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := f.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s, err := media.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := media.Build(s, nil, media.Inventory{}, media.Options{Stuck: media.Thresholds{media.StageSearching: 24 * time.Hour}})
	for _, a := range st.Apps {
		if a.Status != "up" {
			t.Errorf("%s is %s: %s", a.Name, a.Status, a.Error)
		}
	}
	stages := map[string]int{}
	held := 0
	for _, r := range st.Requests {
		stages[r.Stage]++
		if r.Held {
			held++
		}
		if r.Title == "" {
			t.Errorf("%s has no title", r.Key())
		}
	}
	for _, want := range []string{media.StagePending, media.StageUnreleased, media.StageSearching, media.StageDownloading, media.StageImporting, media.StageAvailable} {
		if stages[want] == 0 {
			t.Errorf("nothing at %s: %v", want, stages)
		}
	}
	if held == 0 {
		t.Error("nothing held up with a reason")
	}
	// Only its own guests answer.
	req, _ := http.NewRequest(http.MethodGet, "http://10.10.1.13:8181/identity", nil)
	if resp, err := l.MediaTransport().RoundTrip(req); err == nil && resp.StatusCode == http.StatusOK {
		t.Error("Tautulli's port answers as Plex")
	}
}
