package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestWebIdents(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Now().UTC().Truncate(time.Millisecond)
	png := []byte("\x89PNG\r\n\x1a\nxx")
	if err := s.SaveWebIdent(ctx, WebIdent{Key: "service:1", Target: "http://10.0.0.5/", OK: true, Status: 200,
		App: "grafana", Title: "Grafana", Icon: png, IconType: "image/png", IconHash: "h1", ReadAt: now}); err != nil {
		t.Fatal(err)
	}
	// A failed read keeps the icon.
	if err := s.SaveWebIdent(ctx, WebIdent{Key: "service:1", Target: "http://10.0.0.5/", App: "grafana",
		Error: "refused", ReadAt: now.Add(time.Minute), KeepIcon: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveWebIdent(ctx, WebIdent{Key: "source:pve", Target: "https://10.0.0.10:8006/", OK: true, ReadAt: now}); err != nil {
		t.Fatal(err)
	}
	all, err := s.WebIdents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	w := all["service:1"]
	if w.OK || w.Error != "refused" || w.App != "grafana" || w.IconHash != "h1" || !w.ReadAt.Equal(now.Add(time.Minute)) {
		t.Errorf("after a failed read: %+v", w)
	}
	if data, typ, err := s.WebIcon(ctx, "service:1"); err != nil || typ != "image/png" || string(data) != string(png) {
		t.Errorf("icon %q %q %v", data, typ, err)
	}
	if _, _, err := s.WebIcon(ctx, "source:pve"); !errors.Is(err, ErrNotFound) {
		t.Errorf("no icon: %v", err)
	}
	// A good read without an icon clears it.
	if err := s.SaveWebIdent(ctx, WebIdent{Key: "service:1", Target: "http://10.0.0.5/", OK: true, ReadAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.WebIcon(ctx, "service:1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("icon should be gone: %v", err)
	}
	if n, err := s.PruneWebIdents(ctx, map[string]bool{"source:pve": true}); err != nil || n != 1 {
		t.Errorf("pruned %d, %v", n, err)
	}
	if all, _ := s.WebIdents(ctx); len(all) != 1 {
		t.Errorf("left %v", all)
	}
}

func TestHomeTiles(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	yes := true
	if err := s.SetHomeTile(ctx, HomeTile{Key: "service:1", Name: " Dashboards ", Category: "Mine", Hidden: &yes,
		URL: "https://dash.example"}); err != nil {
		t.Fatal(err)
	}
	// A second edit that carries no url keeps the click target the wall stored.
	if err := s.SetHomeTile(ctx, HomeTile{Key: "service:1", Name: "Dashboards", Hidden: &yes}); err != nil {
		t.Fatal(err)
	}
	key, err := s.AddHomeLink(ctx, HomeTile{Name: "Wiki", URL: "https://wiki.example.com", Category: "Docs"})
	if err != nil || key != "link:1" {
		t.Fatalf("link %q %v", key, err)
	}
	if k2, _ := s.AddHomeLink(ctx, HomeTile{Name: "Two", URL: "http://10.0.0.9"}); k2 != "link:2" {
		t.Errorf("second link %q", k2)
	}
	for _, bad := range []HomeTile{
		{Name: "", URL: "https://x"},
		{Name: "x", URL: "javascript:alert(1)"},
		{Name: "x", URL: "ftp://x"},
		{Name: string(make([]rune, 81)), URL: "https://x"},
	} {
		if _, err := s.AddHomeLink(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if err := s.SetHomeTile(ctx, HomeTile{Key: "link:1", Name: "Wiki", URL: "javascript:x", Manual: true}); !errors.Is(err, ErrInvalid) {
		t.Errorf("link edit to javascript: %v", err)
	}
	if err := s.SetHomeTile(ctx, HomeTile{Key: "link:9", Name: "x", URL: "https://x", Manual: true}); !errors.Is(err, ErrNotFound) {
		t.Errorf("edit of a missing link: %v", err)
	}
	if err := s.SetHomeTile(ctx, HomeTile{Key: "link:1", Name: "x"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a link edited as a discovered tile: %v", err)
	}
	if err := s.SetHomeOrder(ctx, []string{"link:2", "service:1", "service:7"}); err != nil {
		t.Fatal(err)
	}
	tiles, err := s.HomeTiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]HomeTile{}
	for _, x := range tiles {
		got[x.Key] = x
	}
	if x := got["service:1"]; x.Name != "Dashboards" || x.URL != "https://dash.example" || x.Hidden == nil || !*x.Hidden || x.Position != 2 {
		t.Errorf("service:1 %+v", x)
	}
	// A Follow write clears the stored click target, so the card takes the
	// address discovery reports from now on — including one it moves to later.
	if err := s.SetHomeTile(ctx, HomeTile{Key: "service:1", Name: "Dashboards", Follow: true}); err != nil {
		t.Fatal(err)
	}
	after, err := s.HomeTiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range after {
		if x.Key == "service:1" && x.URL != "" {
			t.Errorf("Follow kept the stored click target: %+v", x)
		}
	}
	if x := got["link:1"]; !x.Manual || x.URL != "https://wiki.example.com" || x.Category != "Docs" {
		t.Errorf("link:1 %+v", x)
	}
	if x := got["link:2"]; x.Position != 1 || x.Name != "Two" {
		t.Errorf("link:2 kept its name when ordered: %+v", x)
	}
	if x := got["service:7"]; x.Position != 3 || x.Hidden != nil {
		t.Errorf("service:7 %+v", x)
	}
	// A card's width (decision 0073): 0–4 columns, 1 stored as 0, kept by an order.
	if err := s.SetHomeTile(ctx, HomeTile{Key: "service:1", Name: "Dashboards", Span: 3}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeTile(ctx, HomeTile{Key: "link:2", Name: "Two", URL: "http://10.0.0.9", Manual: true, Span: 1}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []int{-1, 5} {
		if err := s.SetHomeTile(ctx, HomeTile{Key: "service:1", Span: bad}); !errors.Is(err, ErrInvalid) {
			t.Errorf("span %d: %v", bad, err)
		}
	}
	// A card's colour (decision 0074): #rrggbb, lower case; no colour, no style.
	if err := s.SetHomeTile(ctx, HomeTile{Key: "service:1", Name: "Dashboards", Span: 3, Color: "#AABBCC", ColorStyle: "solid"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeTile(ctx, HomeTile{Key: "link:2", Name: "Two", URL: "http://10.0.0.9", Manual: true, ColorStyle: "solid"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []HomeTile{{Key: "service:1", Color: "blue"}, {Key: "service:1", Color: "#abc"}, {Key: "service:1", Color: "#aabbcc", ColorStyle: "neon"}} {
		if err := s.SetHomeTile(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("colour %+v: %v", bad, err)
		}
	}
	// A card's own lines (decision 0104): NULL = the page's, else shown or hidden; on a found card and a link.
	no, yes := false, true
	if err := s.SetHomeTile(ctx, HomeTile{Key: "service:1", Name: "Dashboards", Span: 3, Color: "#AABBCC", ColorStyle: "solid",
		Show: CardShow{Address: &no, Description: &yes}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeTile(ctx, HomeTile{Key: "link:2", Name: "Two", URL: "http://10.0.0.9", Manual: true, Show: CardShow{Guest: &no}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHomeOrder(ctx, []string{"service:1", "link:2"}); err != nil {
		t.Fatal(err)
	}
	tiles, _ = s.HomeTiles(ctx)
	for _, x := range tiles {
		got := fmt.Sprint(x.Show.Address != nil && !*x.Show.Address, x.Show.Device == nil, x.Show.Guest != nil && !*x.Show.Guest,
			x.Show.Description != nil && *x.Show.Description)
		if want := map[string]string{"service:1": "true true false true", "link:2": "false true true false"}[x.Key]; want != "" && got != want {
			t.Errorf("%s lines %s, want %s", x.Key, got, want)
		}
	}
	for _, x := range tiles {
		if want := map[string]int{"service:1": 3}[x.Key]; x.Span != want {
			t.Errorf("%s span %d, want %d", x.Key, x.Span, want)
		}
		if want := map[string]string{"service:1": "#aabbcc solid"}[x.Key]; strings.TrimSpace(x.Color+" "+x.ColorStyle) != want {
			t.Errorf("%s colour %q %q, want %q", x.Key, x.Color, x.ColorStyle, want)
		}
	}
	if err := s.DeleteHomeTile(ctx, "link:1"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteHomeTile(ctx, "link:1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

func TestUISettings(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	if v, err := s.UISetting(ctx, "default_page"); err != nil || v != "" {
		t.Fatalf("%q %v", v, err)
	}
	_ = s.SetUISetting(ctx, "default_page", "home")
	_ = s.SetUISetting(ctx, "default_page", "map")
	if v, _ := s.UISetting(ctx, "default_page"); v != "map" {
		t.Errorf("got %q", v)
	}
	_ = s.SetUISetting(ctx, "default_page", "")
	if v, _ := s.UISetting(ctx, "default_page"); v != "" {
		t.Errorf("not removed: %q", v)
	}
}
