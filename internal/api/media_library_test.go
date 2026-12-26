package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/media"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

type refreshCount struct {
	MediaSetup
	n int
}

func (r *refreshCount) Refresh()                { r.n++ }
func (r *refreshCount) Interval() time.Duration { return time.Minute }
func (r *refreshCount) List(context.Context) ([]media.AppInfo, error) {
	return []media.AppInfo{{Name: "radarr", Kind: "radarr"}}, nil
}

func TestMediaLibraryAPI(t *testing.T) {
	st, state := labStore(t)
	ctx, now := context.Background(), time.Now().UTC()
	area := func(name string, used int64) model.StorageArea {
		return model.StorageArea{Source: "nas", Kind: model.AreaDataset, Name: name, Used: used, Snapshots: 1,
			DeviceID: state.Devices[0].ID, ReadAt: now}
	}
	next := &diff.State{Devices: state.Devices, Storage: []model.StorageArea{area("tank/media", 100), area("tank/media/movies", 60)}}
	if _, err := st.SaveCycle(ctx, next, nil, nil); err != nil {
		t.Fatal(err)
	}
	movie := store.MediaItem{Type: "movie", Title: "A", IDs: []string{"tmdb:1"}, Files: 1, Size: 1 << 30}
	gone := store.MediaItem{Type: "movie", Title: "B", IDs: []string{"tmdb:2"}, Files: 1, Size: 1 << 30}
	home := store.MediaItem{Section: "2", Type: "movie", Title: "Home", Files: 1, Size: 5}
	inPlex := movie
	inPlex.Section = "1"
	if _, err := st.SaveMedia(ctx, &store.MediaState{At: now,
		Apps: []store.MediaApp{{Name: "radarr", Kind: "radarr", Status: "up", Health: "ok", CheckedAt: now},
			{Name: "plex", Kind: "plex", Status: "up", Health: "ok", CheckedAt: now},
			{Name: "qbit", Kind: "qbittorrent", Status: "up", Health: "ok", CheckedAt: now,
				Torrents: &store.MediaTorrents{Total: 4, Downloading: 1, Completed: 3}}},
		Libraries: []store.MediaLibrary{
			{App: "radarr", Kind: "radarr", ReadAt: now, TriedAt: now, Items: []store.MediaItem{movie, gone}},
			{App: "plex", Kind: "plex", ReadAt: now, TriedAt: now, Items: []store.MediaItem{inPlex, home},
				Sections: []store.MediaSection{{Key: "1", Title: "Movies", Type: "movie"}, {Key: "2", Title: "Home", Type: "movie"}}},
		}}, nil); err != nil {
		t.Fatal(err)
	}
	setup := &refreshCount{}
	srv := apiServer(t, Deps{Data: st, Media: setup, Auth: AuthConfig{Mode: AuthNone}})
	get := func() MediaLibraryDTO {
		t.Helper()
		resp, body := do(t, nil, "GET", srv.URL+"/api/media/library", "")
		if resp.StatusCode != 200 {
			t.Fatalf("%d %s", resp.StatusCode, body)
		}
		return decode[MediaLibraryDTO](t, body)
	}
	put := func(body string, code int) {
		t.Helper()
		resp, b := do(t, nil, "PUT", srv.URL+"/api/media/library/settings", body, "Content-Type", "application/json")
		if resp.StatusCode != code {
			t.Fatalf("%s: %d %s", body, resp.StatusCode, b)
		}
	}
	d := get()
	if len(d.Apps) != 2 || len(d.Downloads) != 1 || len(d.Areas) != 2 || d.Areas[0].DeviceName == "" || len(d.Comparisons) != 1 {
		t.Fatalf("library %+v", d)
	}
	if c := d.Comparisons[0]; c.Matched != 1 || len(c.MissingInPlex) != 1 || len(c.OnlyInPlex) != 1 {
		t.Fatalf("comparison %+v", c)
	}

	// The stage cards show what each app holds.
	_, body := do(t, nil, "GET", srv.URL+"/api/media", "")
	for _, a := range decode[MediaDTO](t, body).Apps {
		if a.Name == "radarr" && (len(a.Stats) != 2 || a.Stats[0].Label != "movies" || a.Stats[0].Value != "2" ||
			a.Stats[1].Value != media.Size(2<<30)) {
			t.Errorf("radarr stats %+v", a.Stats)
		}
	}

	// A Plex library left out, and storage chosen: a child counts in its parent.
	put(`{"library_off":false,"library_minutes":15,"skip_sections":["plex/2"],
		"storage":{"movies":["nas|tank/media","nas|tank/media/movies","nas|gone"]}}`, 204)
	if setup.n != 0 {
		t.Error("choosing storage read the libraries again")
	}
	d = get()
	if len(d.Comparisons[0].OnlyInPlex) != 0 || d.Sections[1].Compared {
		t.Errorf("skipped library still compared: %+v", d.Comparisons[0])
	}
	if m := d.Storage["movies"]; m.Auto || m.Used != 100 || m.Snapshots != 1 || m.Counted != 1 || len(m.Picks) != 2 ||
		!m.Picks[1].Nested || len(m.Gone) != 1 {
		t.Errorf("storage %+v", m)
	}
	if x := d.Storage["tv"]; !x.Auto {
		t.Errorf("tv not left automatic: %+v", x)
	}
	// The download client's card shows the chosen downloads storage.
	nas := func() *MediaAppNAS {
		_, body := do(t, nil, "GET", srv.URL+"/api/media", "")
		for _, a := range decode[MediaDTO](t, body).Apps {
			if a.Kind == "qbittorrent" {
				return a.NAS
			} else if a.NAS != nil {
				t.Errorf("%s has downloads storage", a.Name)
			}
		}
		return nil
	}
	// Left out of the settings: found automatically (nothing fits here yet);
	// an empty choice means none.
	if n := nas(); n == nil || len(n.Areas) != 0 || !get().Storage["downloads"].Auto {
		t.Errorf("nothing found: %+v", n)
	}
	put(`{"library_off":false,"library_minutes":15,"skip_sections":[],"storage":{"downloads":[]}}`, 204)
	if x := get().Storage["downloads"]; x.Auto || len(x.Picks) != 0 {
		t.Errorf("none chosen: %+v", x)
	}
	put(`{"library_off":false,"library_minutes":15,"skip_sections":[],"storage":{"downloads":null}}`, 204)
	if x := get().Storage["downloads"]; !x.Auto {
		t.Errorf("back to automatic: %+v", x)
	}
	put(`{"library_off":false,"library_minutes":15,"skip_sections":[],"storage":{"downloads":["nas|tank/media"]}}`, 204)
	if n := nas(); n == nil || len(n.Areas) != 1 || n.Areas[0] != "tank/media" || n.Used != 100 || n.Snapshots != 1 {
		t.Errorf("chosen: %+v", n)
	}
	put(`{"library_off":false,"library_minutes":60,"skip_sections":[],"storage":{}}`, 204)
	if setup.n != 1 {
		t.Errorf("refreshes %d after a new interval", setup.n)
	}
	if resp, _ := do(t, nil, "POST", srv.URL+"/api/media/library/read", ""); resp.StatusCode != 202 || setup.n != 2 {
		t.Errorf("read now: %d, refreshes %d", resp.StatusCode, setup.n)
	}
	// Switched off: no libraries, torrents and storage still there.
	put(`{"library_off":true,"library_minutes":60,"skip_sections":[],"storage":{}}`, 204)
	if d = get(); len(d.Apps) != 0 || len(d.Comparisons) != 0 || len(d.Downloads) != 1 || len(d.Areas) != 2 {
		t.Errorf("off %+v", d)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/media", "")
	if strings.Contains(body, "on disk") {
		t.Error("library figures shown while switched off")
	}
	for _, bad := range []string{
		`{"library_minutes":1,"skip_sections":[],"storage":{}}`,
		`{"library_minutes":15,"skip_sections":["plex"],"storage":{}}`,
		`{"library_minutes":15,"skip_sections":[],"storage":{"podcasts":[]}}`,
		`{"library_minutes":15,"skip_sections":[],"storage":{"tv":["nokey"]}}`,
		`{"library_minutes":15,"unknown":1}`,
	} {
		put(bad, 400)
	}
}
