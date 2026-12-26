package store

import (
	"context"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestMediaLibraries(t *testing.T) {
	s, ctx := open(t), context.Background()
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	apps := []MediaApp{{Name: "radarr", Kind: "radarr", Status: "up", Health: "ok", CheckedAt: now},
		{Name: "qbit", Kind: "qbittorrent", Status: "up", Health: "ok", CheckedAt: now, Torrents: &MediaTorrents{Total: 3, Stalled: 1}, Unchecked: true}}
	save := func(st *MediaState) []MediaLibrary {
		t.Helper()
		if _, err := s.SaveMedia(ctx, st, nil); err != nil {
			t.Fatal(err)
		}
		libs, err := s.LoadMediaLibraries(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return libs
	}
	good := MediaLibrary{App: "radarr", Kind: "radarr", ReadAt: now, TriedAt: now, Items: []MediaItem{{Type: "movie", Title: "A", Files: 1}}}
	if libs := save(&MediaState{Apps: apps, Libraries: []MediaLibrary{good}}); len(libs) != 1 || len(libs[0].Items) != 1 {
		t.Fatalf("saved %+v", libs)
	}
	st, err := s.LoadMedia(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Libraries != nil || st.Apps[0].Torrents == nil || st.Apps[0].Torrents.Stalled != 1 || st.Apps[1].Torrents != nil || !st.Apps[0].Unchecked || st.Apps[1].Unchecked {
		t.Fatalf("loaded %+v", st.Apps)
	}
	// A round that didn't read it leaves it.
	if libs := save(&MediaState{Apps: apps}); len(libs) != 1 || len(libs[0].Items) != 1 {
		t.Fatalf("not kept: %+v", libs)
	}
	// A failed read keeps the last good one and says why.
	later := now.Add(time.Hour)
	libs := save(&MediaState{Apps: apps, Libraries: []MediaLibrary{{App: "radarr", Error: "timeout", TriedAt: later}}})
	if len(libs[0].Items) != 1 || libs[0].Error != "timeout" || !libs[0].ReadAt.Equal(now) || !libs[0].TriedAt.Equal(later) {
		t.Fatalf("after a failure %+v", libs[0])
	}
	if libs = save(&MediaState{Apps: apps, Libraries: []MediaLibrary{good}}); libs[0].Error != "" {
		t.Fatalf("error not cleared %+v", libs[0])
	}
	// A removed app loses its library.
	if libs = save(&MediaState{Apps: apps[1:]}); len(libs) != 0 {
		t.Fatalf("kept for a removed app %+v", libs)
	}
}

func TestMediaSettingsAndStorage(t *testing.T) {
	s, ctx := open(t), context.Background()
	got, err := s.MediaSettings(ctx)
	if err != nil || got.LibraryOff || got.LibraryMinutes != DefaultLibraryMinutes || got.Storage == nil || got.SkipSections == nil {
		t.Fatalf("defaults %+v %v", got, err)
	}
	got.LibraryMinutes, got.Storage["tv"] = 60, []string{"nas|tank/tv"}
	if err := s.SetMediaSettings(ctx, got); err != nil {
		t.Fatal(err)
	}
	if got, err = s.MediaSettings(ctx); err != nil || got.LibraryMinutes != 60 || len(got.Storage["tv"]) != 1 {
		t.Fatalf("saved %+v %v", got, err)
	}
	area := model.StorageArea{Source: "nas", Kind: model.AreaDataset, Name: "tank/tv", Used: 5, ReadAt: time.Now().UTC()}
	if _, err := s.SaveCycle(ctx, &diff.State{Storage: []model.StorageArea{area}}, nil, nil); err != nil {
		t.Fatal(err)
	}
	st, err := s.LoadState(ctx)
	if err != nil || len(st.Storage) != 1 || st.Storage[0].Used != 5 {
		t.Fatalf("storage %+v %v", st, err)
	}
}
