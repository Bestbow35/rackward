package store

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"testing"
)

func TestHomeBookmarks(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	a, err := s.AddHomeBookmark(ctx, HomeBookmark{Group: " Docs ", Name: "Wiki", URL: "https://wiki.example.invalid/", Abbr: "WK"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.AddHomeBookmark(ctx, HomeBookmark{Group: "Docs", Name: "Forum", URL: "http://10.0.0.5/forum"})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []HomeBookmark{
		{Group: "Docs", Name: "x", URL: "javascript:alert(1)"},
		{Group: "", Name: "x", URL: "https://a.invalid"},
		{Group: "Docs", Name: "", URL: "https://a.invalid"},
		{Group: "Docs", Name: "x", URL: "https://a.invalid", Abbr: "TOOLONG"},
	} {
		if _, err := s.AddHomeBookmark(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if err := s.SetHomeBookmarkOrder(ctx, []int64{b, a}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateHomeBookmark(ctx, HomeBookmark{ID: a, Group: "Docs", Name: "Wiki 2", URL: "https://wiki.example.invalid/"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.HomeBookmarks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != b || got[1].Name != "Wiki 2" || got[1].Group != "Docs" {
		t.Errorf("bookmarks: %+v", got)
	}
	if err := s.DeleteHomeBookmark(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteHomeBookmark(ctx, a); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete twice: %v", err)
	}
	if err := s.UpdateHomeBookmark(ctx, HomeBookmark{ID: a, Group: "Docs", Name: "x", URL: "https://a.invalid"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update a removed one: %v", err)
	}
}

func TestHomeInfo(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	g, err := s.AddHomeInfo(ctx, HomeInfo{Kind: "greeting", Settings: map[string]string{"text": "Hi"}})
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.AddHomeInfo(ctx, HomeInfo{Kind: "widget", WidgetID: 42, Settings: map[string]string{"label": "This host"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddHomeInfo(ctx, HomeInfo{Kind: "widget"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a widget item without its widget: %v", err)
	}
	if _, err := s.AddHomeInfo(ctx, HomeInfo{Kind: "widget", WidgetID: 7, Settings: map[string]string{"url": "x"}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a widget item with settings: %v", err)
	}
	if _, err := s.AddHomeInfo(ctx, HomeInfo{Kind: "kubernetes"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("an unknown kind: %v", err)
	}
	if err := s.SetHomeInfoOrder(ctx, []int64{w, g}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateHomeInfo(ctx, g, map[string]string{"text": "Hello"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateHomeInfo(ctx, w, map[string]string{"label": "Server"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.HomeInfos(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != w || got[0].WidgetID != 42 || got[0].Settings["label"] != "Server" || got[1].Settings["text"] != "Hello" {
		t.Errorf("info: %+v", got)
	}
	if err := s.DeleteHomeInfoWidget(ctx, 42); err != nil {
		t.Fatal(err)
	}
	wid, err := s.DeleteHomeInfo(ctx, g)
	if err != nil || wid != 0 {
		t.Errorf("delete: %d %v", wid, err)
	}
	if got, _ := s.HomeInfos(ctx); len(got) != 0 {
		t.Errorf("left: %+v", got)
	}
	for i := 0; i < MaxInfoItems; i++ {
		if _, err := s.AddHomeInfo(ctx, HomeInfo{Kind: "datetime"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.AddHomeInfo(ctx, HomeInfo{Kind: "datetime"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("past the limit: %v", err)
	}
}

func TestHomeBackground(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	if h, err := s.HomeBackgroundHash(ctx); err != nil || h != "" {
		t.Fatalf("none: %q %v", h, err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeBackground(ctx, []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script/></svg>`)); !errors.Is(err, ErrInvalid) {
		t.Errorf("an SVG: %v", err)
	}
	if err := s.SetHomeBackground(ctx, buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	bg, err := s.HomeBackgroundImage(ctx)
	if err != nil || bg.Type != "image/png" || !bytes.Equal(bg.Data, buf.Bytes()) {
		t.Errorf("image: %q %v", bg.Type, err)
	}
	if h, _ := s.HomeBackgroundHash(ctx); h == "" || h != bg.Hash {
		t.Errorf("hash: %q", h)
	}
	if err := s.SetHomeBackground(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.HomeBackgroundImage(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("removed: %v", err)
	}
}

func TestHomeGroupLayout(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	if err := s.SetHomeGroup(ctx, HomeGroup{Name: "Media", Style: "column", Icon: "sonarr", Tab: "Lab", HideHeader: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeGroup(ctx, HomeGroup{Name: "Media", Style: "grid"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a bad style: %v", err)
	}
	gs, err := s.HomeGroups(ctx)
	if err != nil || len(gs) != 1 || gs[0].Style != "column" || gs[0].Icon != "sonarr" || gs[0].Tab != "Lab" || !gs[0].HideHeader {
		t.Errorf("groups: %+v %v", gs, err)
	}
}

// Decision 0082: a group sits inside another, one level deep, and takes a width of its row.
func TestHomeGroupSections(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	// The section it goes in is kept, even with no cards of its own.
	if err := s.SetHomeGroup(ctx, HomeGroup{Name: "Media", Parent: "Services", Width: 3, Style: "column"}); err != nil {
		t.Fatal(err)
	}
	gs, err := s.HomeGroups(ctx)
	if err != nil || len(gs) != 2 || gs[0].Name != "Services" || !gs[0].Own || gs[1].Parent != "Services" || gs[1].Width != 3 {
		t.Fatalf("groups: %+v %v", gs, err)
	}
	for _, g := range []HomeGroup{
		{Name: "Media", Width: 5},               // not a width
		{Name: "Media", Parent: "Media"},        // inside itself
		{Name: "Services", Parent: "Downloads"}, // it holds a group
		{Name: "Shows", Parent: "Media"},        // two deep
	} {
		if err := s.SetHomeGroup(ctx, g); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", g, err)
		}
	}
	// Removing the section puts the groups inside it back on the page.
	if err := s.DeleteHomeGroup(ctx, "Services"); err != nil {
		t.Fatal(err)
	}
	gs, err = s.HomeGroups(ctx)
	if err != nil || len(gs) != 1 || gs[0].Name != "Media" || gs[0].Parent != "" || gs[0].Width != 3 {
		t.Errorf("after removing the section: %+v %v", gs, err)
	}
}
