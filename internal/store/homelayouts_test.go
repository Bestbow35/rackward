package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
)

// Decision 0109: a layout copies the one it's made from; its groups, order and page settings are its own; a link
// removed anywhere leaves every layout; names are unique and the main layout can be renamed.
func TestHomeLayouts(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	if err := s.SetHomeTile(ctx, HomeTile{Key: "service:1", Name: "Media server", Category: "Media", Span: 2}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeGroup(ctx, HomeGroup{Name: "Media", Columns: 3}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUISetting(ctx, homeLookKey, `{"title":"Lab"}`); err != nil {
		t.Fatal(err)
	}
	l, err := s.AddHomeLayout(ctx, "Wall tablet!", []string{"service:1", "service:2"})
	if err != nil || l.Slug != "wall-tablet" {
		t.Fatalf("add: %+v %v", l, err)
	}
	if _, err := s.AddHomeLayout(ctx, "MAIN", nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("a layout named like the main one: %v", err)
	}
	in := WithHomeLayout(ctx, l.ID)

	// The copy: the main layout's page settings, groups and cards.
	if look, _ := s.UISetting(in, homeLookKey); look != `{"title":"Lab"}` {
		t.Errorf("copied page settings: %q", look)
	}
	tiles, _ := s.HomeTiles(in)
	if len(tiles) != 2 || tiles[0].Key != "service:1" || tiles[0].Span != 2 || tiles[0].Category != "Media" {
		t.Errorf("copied cards: %+v", tiles)
	}
	gs, _ := s.HomeGroups(in)
	if len(gs) != 1 || gs[0].Columns != 3 {
		t.Errorf("copied groups: %+v", gs)
	}

	// Its own from here on: groups, order, page settings; the name is shared.
	if err := s.SetHomeGroup(in, HomeGroup{Name: "Media", Columns: 1}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeOrder(in, []string{"service:2", "service:1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUISetting(in, homeLookKey, `{"title":"Wall"}`); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeTile(in, HomeTile{Key: "service:1", Name: "Plex", Category: "Now"}); err != nil {
		t.Fatal(err)
	}
	main, _ := s.HomeTiles(ctx)
	if gs, _ := s.HomeGroups(ctx); gs[0].Columns != 3 {
		t.Errorf("the main layout's group changed: %+v", gs)
	}
	if look, _ := s.UISetting(ctx, homeLookKey); look != `{"title":"Lab"}` {
		t.Errorf("the main layout's page settings changed: %q", look)
	}
	if len(main) != 1 || main[0].Name != "Plex" || main[0].Category != "Media" || main[0].Span != 2 || main[0].Position != 0 {
		t.Errorf("the main layout's card: %+v", main)
	}
	tiles, _ = s.HomeTiles(in)
	pos := map[string]HomeTile{}
	for _, t := range tiles {
		pos[t.Key] = t
	}
	if pos["service:1"].Category != "Now" || pos["service:1"].Span != 0 || pos["service:1"].Position != 2 ||
		pos["service:2"].Position != 1 || pos["service:1"].Name != "Plex" {
		t.Errorf("the layout's cards: %+v", tiles)
	}

	// A discovered card's stored click target: a write with no url keeps it, a Follow
	// write hands the click back to discovery, so a move by the app is followed too.
	if err := s.SetHomeTile(in, HomeTile{Key: "service:1", Name: "Plex", URL: "https://door.example.invalid"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeTile(in, HomeTile{Key: "service:1", Name: "Plex"}); err != nil {
		t.Fatal(err)
	}
	tiles, _ = s.HomeTiles(in)
	for _, x := range tiles {
		if x.Key == "service:1" && x.URL != "https://door.example.invalid" {
			t.Errorf("the layout lost the click target: %+v", x)
		}
	}
	if err := s.SetHomeTile(in, HomeTile{Key: "service:1", Name: "Plex", Follow: true}); err != nil {
		t.Fatal(err)
	}
	tiles, _ = s.HomeTiles(in)
	for _, x := range tiles {
		if x.Key == "service:1" && x.URL != "" {
			t.Errorf("Follow kept the click target: %+v", x)
		}
	}

	// An address is kept also when it's all that was set for the card.
	if err := s.SetHomeTile(in, HomeTile{Key: "service:9", URL: "https://only.example.invalid"}); err != nil {
		t.Fatal(err)
	}
	tiles, _ = s.HomeTiles(in)
	if !slices.ContainsFunc(tiles, func(x HomeTile) bool { return x.Key == "service:9" && x.URL == "https://only.example.invalid" }) {
		t.Errorf("the layout dropped a card's only setting, its address: %+v", tiles)
	}
	if err := s.SetHomeTile(in, HomeTile{Key: "service:9", Follow: true}); err != nil {
		t.Fatal(err)
	}

	// A link: added in the layout, it's last there and new on the main layout; removed, it's gone everywhere.
	link, err := s.AddHomeLink(in, HomeTile{Name: "Wiki", URL: "https://wiki.example.invalid", Category: "Docs"})
	if err != nil {
		t.Fatal(err)
	}
	tiles, _ = s.HomeTiles(in)
	var lt HomeTile
	for _, t := range tiles {
		if t.Key == link {
			lt = t
		}
	}
	if lt.Position != 3 || lt.Category != "Docs" || lt.Name != "Wiki" {
		t.Errorf("the link in the layout: %+v", lt)
	}
	if err := s.DeleteHomeTile(ctx, link); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM home_layout_tile WHERE tile_key = ?`, link).Scan(&left); err != nil || left != 0 {
		t.Errorf("a removed link's layout rows: %d %v", left, err)
	}

	// Names and limits; the main layout renames; removing one takes its rows.
	if err := s.UpdateHomeLayout(ctx, HomeLayout{ID: 0, Name: "Desk"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.MainLayoutName(ctx); n != "Desk" {
		t.Errorf("main renamed: %q", n)
	}
	if err := s.UpdateHomeLayout(ctx, HomeLayout{ID: l.ID, Name: "desk", NewCards: "show"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("renamed like another: %v", err)
	}
	for i := 2; i < MaxHomeLayouts; i++ {
		if _, err := s.AddHomeLayout(ctx, fmt.Sprintf("Wall tablet %d", i), nil); err != nil {
			t.Fatalf("layout %d: %v", i, err)
		}
	}
	if _, err := s.AddHomeLayout(ctx, "One more", nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("past the limit: %v", err)
	}
	if err := s.DeleteHomeLayout(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM home_layout_group WHERE layout_id = ?`, l.ID).Scan(&left); err != nil || left != 0 {
		t.Errorf("a removed layout's groups: %d %v", left, err)
	}
}

func TestLayoutSlug(t *testing.T) {
	for _, c := range []struct {
		name  string
		taken []string
		want  string
	}{
		{"Wall tablet", nil, "wall-tablet"},
		{"  Phone (night) ", nil, "phone-night"},
		{"Main", nil, "main-2"},
		{"Küche", nil, "k-che"},
		{"!!!", nil, "layout"},
		{"Phone", []string{"phone", "phone-2"}, "phone-3"},
	} {
		if got := layoutSlug(c.name, c.taken); got != c.want {
			t.Errorf("layoutSlug(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}
