package api

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	_ "github.com/Bestbow35/rackward/internal/collector/all"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/store"
)

// Adding a NAS fills the storage by itself: each kind's fixture goes through
// the parser, correlate, diff and the store, and the Media page finds where the
// apps keep things with nothing chosen.
func TestStorageFillsForEveryNAS(t *testing.T) {
	read := func(t *testing.T, dirs ...string) collector.Raw {
		raw := collector.Raw{}
		for _, d := range dirs {
			r, err := collector.ReadRaw(filepath.Join("../../testdata", d))
			if err != nil {
				t.Fatal(err)
			}
			for k, v := range r {
				raw[k] = v
			}
		}
		return raw
	}
	for _, tc := range []struct {
		kind    string
		raw     []string
		folders store.MediaFolders // radarr's
		saves   []string
		movies  []string // "name", "~name" for a folder inside, "name?" unsized
		loading []string
		used    int64 // downloads total
	}{
		{kind: "truenas", raw: []string{"truenas/25.10", "truenas/synthetic-storage"},
			folders: store.MediaFolders{Roots: []string{"/mnt/media"}}, saves: []string{"/mnt/downloads/done"},
			movies: []string{"tank/media"}, loading: []string{"tank/downloads"}, used: 900},
		{kind: "unraid", raw: []string{"unraid/7.2"},
			folders: store.MediaFolders{Roots: []string{"/media"}}, saves: []string{"/mnt/user/media/torrents"},
			movies: []string{"media?"}, loading: []string{"~media?"}},
		{kind: "synology", raw: []string{"synology/7.2"},
			folders: store.MediaFolders{Roots: []string{"/volume1/media"}}, saves: []string{"/volume1/downloads"},
			movies: []string{"media"}, loading: []string{"downloads"}, used: 819200 << 20},
		{kind: "unifi_drive", raw: []string{"unifi_drive/synthetic-unas"},
			folders: store.MediaFolders{Roots: []string{"/mnt/movies"}}, saves: []string{"/var/nfs/shared/Downloads"},
			movies: []string{"Movies"}, loading: []string{"Downloads"}, used: 8e11},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			ctx, now := context.Background(), time.Now().UTC()
			st, err := store.Open(ctx, filepath.Join(t.TempDir(), "p.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = st.Close() }()
			parse, ok := collector.ParserFor(tc.kind)
			if !ok {
				t.Fatal("no parser")
			}
			snap, err := parse("nas", read(t, tc.raw...))
			if err != nil {
				t.Fatal(err)
			}
			res := correlate.Correlate([]*collector.Snapshot{snap})
			next, evs := diff.Diff(&diff.State{}, res, diff.Options{Now: now})
			if _, err := st.SaveCycle(ctx, next, evs, nil); err != nil {
				t.Fatal(err)
			}
			if _, err := st.SaveMedia(ctx, &store.MediaState{At: now, Apps: []store.MediaApp{
				{Name: "radarr", Kind: "radarr", Status: "up", Health: "ok", CheckedAt: now, Folders: &tc.folders},
				{Name: "qbit", Kind: "qbittorrent", Status: "up", Health: "ok", CheckedAt: now,
					Folders: &store.MediaFolders{SavePaths: tc.saves}},
			}}, nil); err != nil {
				t.Fatal(err)
			}
			srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
			_, body := do(t, nil, "GET", srv.URL+"/api/media/library", "")
			d := decode[MediaLibraryDTO](t, body)
			areas := map[string]MediaAreaDTO{}
			for _, a := range d.Areas {
				areas[a.ID] = a
				if a.DeviceName == "" {
					t.Errorf("%s: no NAS name", a.ID)
				}
			}
			for cat, want := range map[string][]string{"movies": tc.movies, "downloads": tc.loading} {
				x := d.Storage[cat]
				var got []string
				for _, p := range x.Picks {
					n := areas[p.Key].Name
					if p.Inside {
						n = "~" + n
					}
					if areas[p.Key].Unsized {
						n += "?"
					}
					got = append(got, n)
				}
				if !x.Auto || !slices.Equal(got, want) {
					t.Errorf("%s: %v (auto %v, unmatched %v, doubts %v), want %v", cat, got, x.Auto, x.Unmatched, x.Ambiguous, want)
				}
				if sized := !strings.HasSuffix(want[0], "?"); sized != (x.Counted > 0) {
					t.Errorf("%s: counted %d", cat, x.Counted)
				}
			}
			if x := d.Storage["downloads"]; x.Used != tc.used {
				t.Errorf("downloads used %d, want %d", x.Used, tc.used)
			}
		})
	}
}
