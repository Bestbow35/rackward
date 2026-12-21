package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/homeyaml"
	"github.com/Bestbow35/rackward/internal/store"
)

// Decision 0109: a layout has its own page settings and each card's place,
// width and hidden; names stay shared. A card found later follows the
// layout's new_cards. A layout's YAML names it and hides a link it leaves out.
// Removing a layout saves a version that brings it back.
func TestHomeLayoutsAPI(t *testing.T) {
	l := newTokenLab(t, nil)
	ctx := context.Background()
	var dev string
	for _, d := range l.state.Devices {
		dev = d.ID
		break
	}
	found := func(port int) {
		t.Helper()
		target := "http://10.0.2.40:" + itoa(int64(port)) + "/"
		if _, err := l.st.SaveDiscovered(ctx, []store.Discovered{{DeviceID: dev, Name: "HTTP", Port: port,
			Protocol: "http", Kind: "http", Target: target}}, time.Now(), 60, 5); err != nil {
			t.Fatal(err)
		}
	}
	found(3000)
	found(8080)
	get := func(layout string) HomeDTO {
		_, body := do(t, l.c, "GET", l.url+"/api/home?layout="+layout, "")
		return decode[HomeDTO](t, body)
	}
	card := func(h HomeDTO, key string) *HomeTileDTO {
		for i := range h.Tiles {
			if h.Tiles[i].Key == key {
				return &h.Tiles[i]
			}
		}
		return nil
	}
	main := get("")
	if main.Layout != "main" || len(main.Layouts) != 1 || main.Layouts[0].Name != "Main" {
		t.Fatalf("a Home without layouts: %q %+v", main.Layout, main.Layouts)
	}
	var key string
	for _, c := range main.Tiles {
		if c.Kind == "service" && !c.Hidden {
			key = c.Key
			break
		}
	}
	if key == "" {
		t.Fatal("no card in the lab")
	}

	resp, body := do(t, l.c, "POST", l.url+"/api/home/layouts", `{"name":"Wall tablet"}`)
	made := decode[HomeLayoutDTO](t, body)
	if resp.StatusCode != http.StatusCreated || made.Slug != "wall-tablet" || made.NewCards != "show" {
		t.Fatalf("new layout: %d %+v", resp.StatusCode, made)
	}
	if resp, _ := do(t, l.c, "POST", l.url+"/api/home/layouts", `{"name":"wall TABLET"}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("a second layout with the same name: %d", resp.StatusCode)
	}
	wall := get("wall-tablet")
	if wall.Layout != "wall-tablet" || len(wall.Layouts) != 2 || len(wall.Tiles) != len(main.Tiles) {
		t.Fatalf("the new layout: %q, %d layouts, %d cards (main %d)", wall.Layout, len(wall.Layouts), len(wall.Tiles), len(main.Tiles))
	}

	// Per layout: hidden, width and page settings. Shared: the name.
	put := func(layout, path, body string) int {
		t.Helper()
		resp, b := do(t, l.c, "PUT", l.url+path+"?layout="+layout, body)
		if resp.StatusCode >= 300 {
			t.Logf("%s: %s", path, b)
		}
		return resp.StatusCode
	}
	if code := put("wall-tablet", "/api/home/tiles/"+key, `{"name":"Shared name","hidden":true,"span":2}`); code != 204 {
		t.Fatalf("edit a card in a layout: %d", code)
	}
	look := home.DefaultLook()
	look.Wallpaper, look.Title = "dusk", "On the wall"
	lb, _ := json.Marshal(look)
	if code := put("wall-tablet", "/api/home/look", string(lb)); code != 204 {
		t.Fatalf("the layout's page settings: %d", code)
	}
	main, wall = get(""), get("wall-tablet")
	if c := card(wall, key); c == nil || !c.Hidden || c.Span != 2 || c.Name != "Shared name" {
		t.Errorf("in the layout: %+v", c)
	}
	if c := card(main, key); c == nil || c.Hidden || c.Span > 1 || c.Name != "Shared name" {
		t.Errorf("on the main layout: %+v", c)
	}
	if wall.Look.Wallpaper != "dusk" || main.Look.Wallpaper != "" || main.Look.Title == "On the wall" {
		t.Errorf("page settings: layout %q, main %q %q", wall.Look.Wallpaper, main.Look.Wallpaper, main.Look.Title)
	}

	// A card found later: shown on a layout that shows new cards, hidden on one that keeps them hidden.
	if code := put("", "/api/home/layouts/wall-tablet", `{"name":"Wall tablet","new_cards":"hide"}`); code != 204 {
		t.Fatalf("new cards stay hidden: %d", code)
	}
	found(8443)
	var later string
	for _, c := range get("").Tiles {
		if card(main, c.Key) == nil && c.Kind == "service" {
			later = c.Key
		}
	}
	if later == "" {
		t.Fatal("the card found later isn't on Home")
	}
	if c := card(get(""), later); c.Hidden {
		t.Error("a card found later is hidden on the main layout")
	}
	if c := card(get("wall-tablet"), later); c == nil || !c.Hidden {
		t.Errorf("a card found later on a layout that keeps them hidden: %+v", c)
	}

	// Home as YAML: the layout's document names it; applied to another layout, it's refused.
	_, body = do(t, l.c, "GET", l.url+"/api/home/yaml?layout=wall-tablet", "")
	doc := decode[struct {
		YAML string `json:"yaml"`
	}](t, body).YAML
	if !strings.Contains(doc, "\nlayout: Wall tablet\n") {
		t.Fatalf("the layout's YAML doesn't name it:\n%s", doc[:min(len(doc), 600)])
	}
	check := func(layout, doc string) homeyaml.Plan {
		b, _ := json.Marshal(map[string]string{"yaml": doc})
		_, body := do(t, l.c, "POST", l.url+"/api/home/yaml/check?layout="+layout, string(b))
		return decode[homeyaml.Plan](t, body)
	}
	if p := check("wall-tablet", doc); len(p.Changes) != 0 || len(p.Problems) != 0 {
		t.Errorf("the layout's own document changes %v, problems %v", p.Changes, p.Problems)
	}
	if p := check("", doc); len(p.Problems) == 0 {
		t.Error("the layout's document checks clean against the main layout")
	}

	// A link left out of the layout's document is hidden there, and stays on the main layout.
	addLink := func(layout, name string) string {
		t.Helper()
		resp, body := do(t, l.c, "POST", l.url+"/api/home/links?layout="+layout,
			`{"name":"`+name+`","url":"http://10.0.2.50/`+name+`","category":"Docs"}`)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("add a link: %d %s", resp.StatusCode, body)
		}
		return decode[struct {
			Key string `json:"key"`
		}](t, body).Key
	}
	docs := addLink("", "Docs")
	if c := card(get("wall-tablet"), docs); c == nil || !c.Hidden {
		t.Errorf("a link added on the main layout, on a layout that keeps new cards hidden: %+v", c)
	}
	link := addLink("wall-tablet", "Wiki")
	if c := card(get("wall-tablet"), link); c == nil || c.Hidden {
		t.Errorf("a link added in the layout, there: %+v", c)
	}
	if c := card(get(""), link); c == nil || c.Hidden {
		t.Errorf("a link added in a layout, on the main one: %+v", c)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home/yaml?layout=wall-tablet", "")
	doc = decode[struct {
		YAML string `json:"yaml"`
	}](t, body).YAML
	var kept []string
	skip := false
	for _, line := range strings.Split(doc, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "- ") && strings.Contains(trim, "key: "+link) {
			skip = true
			continue
		}
		if skip && (strings.HasPrefix(trim, "- ") || !strings.HasPrefix(line, "        ")) {
			skip = false
		}
		if !skip {
			kept = append(kept, line)
		}
	}
	b, _ := json.Marshal(map[string]string{"yaml": strings.Join(kept, "\n")})
	resp, body = do(t, l.c, "PUT", l.url+"/api/home/yaml?layout=wall-tablet", string(b))
	if resp.StatusCode != 200 || !strings.Contains(body, "hidden in this layout") {
		t.Fatalf("apply the layout's YAML without the link: %d %s", resp.StatusCode, body)
	}
	if c := card(get("wall-tablet"), link); c == nil || !c.Hidden {
		t.Errorf("the link left out of the layout's document: %+v", c)
	}
	if c := card(get(""), link); c == nil || c.Hidden {
		t.Errorf("the link on the main layout: %+v", c)
	}

	// An unknown layout: Home reads the main one; a change is refused.
	if h := get("gone"); h.Layout != "main" {
		t.Errorf("an unknown layout reads as %q", h.Layout)
	}
	if code := put("gone", "/api/home/tiles/"+key, `{"name":"x"}`); code != http.StatusNotFound {
		t.Errorf("a change to an unknown layout: %d", code)
	}

	// Removing a layout saves a version; restoring it brings the layout back.
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/home/layouts/main", ""); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("remove the main layout: %d", resp.StatusCode)
	}
	if resp, _ := do(t, l.c, "DELETE", l.url+"/api/home/layouts/wall-tablet", ""); resp.StatusCode != 204 {
		t.Fatalf("remove the layout: %d", resp.StatusCode)
	}
	if h := get(""); len(h.Layouts) != 1 {
		t.Fatalf("after removing: %+v", h.Layouts)
	}
	_, body = do(t, l.c, "GET", l.url+"/api/home/versions", "")
	vs := decode[[]HomeVersionDTO](t, body)
	if len(vs) == 0 || vs[0].Cause != "layout" || !slices.Contains(vs[0].Changes, "Layout Wall tablet: comes back") {
		t.Fatalf("the version saved: %+v", vs)
	}
	if resp, _ := do(t, l.c, "POST", l.url+"/api/home/versions/"+itoa(vs[0].ID)+"/restore", ""); resp.StatusCode != 204 {
		t.Fatalf("restore: %d", resp.StatusCode)
	}
	if c := card(get("wall-tablet"), key); c == nil || !c.Hidden || c.Span != 2 {
		t.Errorf("the restored layout: %+v", c)
	}
}
