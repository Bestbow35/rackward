package store

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
)

// Home's versions (decision 0105): saved only when Home changed, the last 20 kept, and a restore that puts back
// every row with its ID (a widget's sealed key opens only under it), an uploaded icon and the page settings,
// after saving Home as it was.
func TestHomeVersions(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	no := false
	if err := s.SetHomeTile(ctx, HomeTile{Key: "service:1", Name: "Media server", Span: 2, Show: CardShow{Address: &no}}); err != nil {
		t.Fatal(err)
	}
	link, err := s.AddHomeLink(ctx, HomeTile{Name: "Wiki", URL: "https://wiki.example.invalid", Category: "Docs"})
	if err != nil {
		t.Fatal(err)
	}
	seal := func(id int64, plain map[string]string) (map[string]string, error) {
		out := map[string]string{}
		for k, v := range plain {
			out[k] = "sealed-for-" + string(rune('0'+id)) + ":" + v
		}
		return out, nil
	}
	wid, err := s.AddHomeWidget(ctx, HomeWidget{TileKey: link, Slug: "sonarr", URL: "http://10.0.0.20:8989", Interval: 60,
		Secrets: map[string]string{"key": "K"}, Settings: map[string]string{}, Fields: []byte("[]"), Custom: []byte("[]")}, seal)
	if err != nil {
		t.Fatal(err)
	}
	icon := []byte("\x89PNG\r\n\x1a\nicon")
	if err := s.SetHomeIcon(ctx, HomeIcon{TileKey: link, Variant: "main", Data: icon, Type: "image/png", Hash: "h"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUISetting(ctx, homeLookKey, `{"card_size":"lg"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddHomeBookmark(ctx, HomeBookmark{Group: "Docs", Name: "Manual", URL: "https://docs.example.invalid"}); err != nil {
		t.Fatal(err)
	}

	v1, saved, err := s.SaveHomeVersion(ctx, "yaml")
	if err != nil || !saved {
		t.Fatalf("save: %v %v", saved, err)
	}
	// Nothing changed: nothing saved.
	if again, saved, err := s.SaveHomeVersion(ctx, "preset"); err != nil || saved || again != v1 {
		t.Errorf("the same Home again: %d %v %v", again, saved, err)
	}
	if _, _, err := s.SaveHomeVersion(ctx, "nope"); !errors.Is(err, ErrInvalid) {
		t.Errorf("an unknown cause: %v", err)
	}

	// Remove the link, its widget and icon, change the look; a new link takes the same key.
	if err := s.DeleteHomeTile(ctx, link); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteHomeWidget(ctx, wid); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteHomeIcon(ctx, link, "main"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUISetting(ctx, homeLookKey, ""); err != nil {
		t.Fatal(err)
	}
	again, err := s.AddHomeLink(ctx, HomeTile{Name: "Other", URL: "https://other.example.invalid"})
	if err != nil || again != link {
		t.Fatalf("the next link: %q %v", again, err)
	}

	if err := s.RestoreHomeVersion(ctx, v1); err != nil {
		t.Fatal(err)
	}
	tiles, _ := s.HomeTiles(ctx)
	byKey := map[string]HomeTile{}
	for _, x := range tiles {
		byKey[x.Key] = x
	}
	if x := byKey[link]; x.Name != "Wiki" || x.URL != "https://wiki.example.invalid" || x.Category != "Docs" || !x.Manual {
		t.Errorf("the link: %+v", x)
	}
	if x := byKey["service:1"]; x.Span != 2 || x.Show.Address == nil || *x.Show.Address {
		t.Errorf("the found card: %+v", x)
	}
	w, err := s.HomeWidget(ctx, wid)
	if err != nil || w.TileKey != link || w.Secrets["key"] != "sealed-for-"+string(rune('0'+wid))+":K" {
		t.Errorf("the widget, under its own ID with its sealed key: %+v %v", w, err)
	}
	ic, err := s.HomeIconData(ctx, link, "main")
	if err != nil || !bytes.Equal(ic.Data, icon) || ic.Type != "image/png" {
		t.Errorf("the icon: %+v %v", ic, err)
	}
	if l, _ := s.UISetting(ctx, homeLookKey); l != `{"card_size":"lg"}` {
		t.Errorf("the look: %q", l)
	}
	// Home as it was before the restore was saved first, and a new widget doesn't reuse a restored ID.
	list, _ := s.HomeVersions(ctx)
	if len(list) != 2 || list[0].Cause != "restore" || list[1].ID != v1 {
		t.Errorf("versions: %+v", list)
	}
	before, err := s.HomeVersionSnapshot(ctx, list[0].ID)
	if err != nil || len(before.Tables["home_widget"]) != 0 || before.Look != "" {
		t.Errorf("the restore's version: %+v %v", before, err)
	}
	nid, err := s.AddHomeWidget(ctx, HomeWidget{TileKey: link, Slug: "radarr", Interval: 60, Settings: map[string]string{},
		Fields: []byte("[]"), Custom: []byte("[]")}, nil)
	if err != nil || nid <= wid {
		t.Errorf("a new widget's ID %d after %d: %v", nid, wid, err)
	}
	now, _ := s.CurrentHomeSnapshot(ctx)
	if len(now.Tables["home_icon"]) != 1 || now.Tables["home_icon"][0]["data"] != nil || now.Tables["home_icon"][0][blobPrefix+"data"] == nil {
		t.Errorf("an icon's bytes are named by their hash: %+v", now.Tables["home_icon"])
	}

	// The last 20 are kept, and the bytes no version names any more go.
	for i := range 25 {
		if err := s.SetHomeTile(ctx, HomeTile{Key: "service:1", Name: "n" + string(rune('a'+i))}); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := s.DeleteHomeIcon(ctx, link, "main"); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := s.SaveHomeVersion(ctx, "preset"); err != nil {
			t.Fatal(err)
		}
	}
	if list, _ := s.HomeVersions(ctx); len(list) != HomeVersionsKept {
		t.Errorf("%d versions kept", len(list))
	}
	var blobs int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM home_version_blob`).Scan(&blobs); err != nil || blobs != 0 {
		t.Errorf("%d blobs left: %v", blobs, err)
	}
	if err := s.RestoreHomeVersion(ctx, 9999); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing version: %v", err)
	}
}

// Migration 00054 (decision 0106): an install that has scanned isn't offered "Arrange Home"; a new one is.
func TestArrangeOfferMigration(t *testing.T) {
	ctx := context.Background()
	for _, scanned := range []bool{false, true} {
		s, err := Open(ctx, filepath.Join(t.TempDir(), "o.db"), quiet())
		if err != nil {
			t.Fatal(err)
		}
		if scanned {
			cycle(t, s, dumbLab(), time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC))
		}
		fsys, err := fs.Sub(migrationFS, "migrations")
		if err != nil {
			t.Fatal(err)
		}
		p, err := goose.NewProvider(goose.DialectSQLite3, s.db, fsys)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.DownTo(ctx, 53); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Up(ctx); err != nil {
			t.Fatal(err)
		}
		v, err := s.UISetting(ctx, "home_arrange_offered")
		if err != nil || (v == "1") != scanned {
			t.Errorf("scanned %v: offered %q %v", scanned, v, err)
		}
		_ = s.Close()
	}
}
