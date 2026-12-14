package homeimport

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// Target is where Apply writes: the store's Home tables and the widget
// manager (which checks and seals each widget).
type Target interface {
	SetHomeTile(ctx context.Context, t store.HomeTile) error
	AddHomeLink(ctx context.Context, t store.HomeTile) (string, error)
	SetHomeOrder(ctx context.Context, keys []string) error
	SetHomeGroup(ctx context.Context, g store.HomeGroup) error
	SetHomeGroupOrder(ctx context.Context, names []string) error
	AddHomeBookmark(ctx context.Context, b store.HomeBookmark) (int64, error)
	UpdateHomeBookmark(ctx context.Context, b store.HomeBookmark) error
	AddHomeInfo(ctx context.Context, h store.HomeInfo) (int64, error)
	DeleteHomeInfo(ctx context.Context, id int64) (int64, error)
	SetUISetting(ctx context.Context, key, value string) error
	AddWidget(ctx context.Context, c widgets.Config) (int64, error)
	RemoveWidget(ctx context.Context, id int64) error
}

// Result is what Apply did.
type Result struct {
	Groups    int      `json:"groups"`
	Cards     int      `json:"cards"`
	Links     int      `json:"links"`
	Widgets   int      `json:"widgets"`
	Bookmarks int      `json:"bookmarks"`
	Info      int      `json:"info"`
	Hidden    int      `json:"hidden"`
	Look      bool     `json:"look"`
	Kept      int      `json:"kept"` // choices kept because their conflict wasn't ticked
	Problems  []string `json:"problems"`
	// KeysNeeded lists the widgets left out for a key nobody gave: add each
	// with its key in the card's (or the info strip's) widget editor.
	KeysNeeded []string `json:"keys_needed"`
}

// Apply carries a plan out against what Home holds now. A conflict's change
// is made only when its ID is in o.Overwrite; everything else that would
// replace a choice is kept. One failure doesn't stop the rest.
func Apply(ctx context.Context, p *Plan, ex Existing, o Options, t Target) Result {
	r := Result{Problems: []string{}, KeysNeeded: []string{}}
	over := map[string]bool{}
	for _, id := range o.Overwrite {
		over[id] = true
	}
	conflict := map[string]bool{}
	for _, c := range p.Conflicts {
		conflict[c.ID] = true
	}
	may := func(id string) bool {
		if conflict[id] && !over[id] {
			r.Kept++
			return false
		}
		return true
	}
	fail := func(what string, err error) { r.Problems = append(r.Problems, what+": "+err.Error()) }
	tiles := map[string]*Tile{}
	for i := range ex.Tiles {
		tiles[ex.Tiles[i].Key] = &ex.Tiles[i]
	}

	// Groups' layouts.
	for _, g := range p.Groups {
		if (g.Layout == nil && g.Parent == "") || !may("group:"+g.Name) {
			continue
		}
		cur := store.HomeGroup{Name: g.Name}
		for _, s := range ex.Groups {
			if s.Name == g.Name {
				cur = s
			}
		}
		if g.Layout != nil {
			cur.Style, cur.Columns, cur.Icon, cur.Tab = g.Layout.Style, g.Layout.Columns, g.Layout.Icon, g.Layout.Tab
			cur.Collapsed, cur.HideHeader = g.Layout.Collapsed, g.Layout.HideHeader
		}
		if g.Parent != "" { // an import never takes a group out of the section it's in
			cur.Parent = g.Parent
		}
		cur.Own = cur.Own || !slices.Contains(home.Categories, g.Name)
		if err := t.SetHomeGroup(ctx, cur); err != nil {
			fail("group "+g.Name, err)
			continue
		}
		r.Groups++
	}

	// Cards and their widgets, in Homepage's order.
	var order []string
	named := map[string]bool{}
	for _, g := range p.Groups {
		for _, c := range g.Cards {
			var key string
			switch c.Action {
			case "update":
				key = c.Match
				named[key] = true
				if err := applyTile(ctx, t, tiles[key], c, g.Name, may); err != nil {
					fail("card "+c.Name, err)
					continue
				}
				r.Cards++
			case "link":
				k, err := t.AddHomeLink(ctx, store.HomeTile{Name: c.Name, Category: g.Name, URL: c.Href,
					Description: c.Description, Icon: c.Icon})
				if err != nil {
					fail("link "+c.Name, err)
					continue
				}
				key = k
				r.Links++
			default:
				continue
			}
			order = append(order, key)
			for _, w := range c.Widgets {
				if w.Problem != "" {
					continue
				}
				// A widget can't be stored without a key it needs: the user adds it with the key.
				if len(w.Missing) > 0 {
					r.KeysNeeded = append(r.KeysNeeded, w.Name+" on "+c.Name+" ("+strings.Join(w.Missing, ", ")+")")
					continue
				}
				cfg := w.cfg
				cfg.Tile = key
				if c.Action == "update" {
					id := widgetConflict(key, w.Slug)
					if conflict[id] {
						if !over[id] {
							r.Kept++
							continue
						}
						for _, old := range ex.Widgets {
							if old.Slug == w.Slug && (old.Tile == key || slices.Contains(tiles[key].Members, old.Tile)) {
								if err := t.RemoveWidget(ctx, old.ID); err != nil {
									fail("widget "+w.Name+" on "+c.Name, err)
								}
							}
						}
					}
				}
				if _, err := t.AddWidget(ctx, cfg); err != nil {
					fail("widget "+w.Name+" on "+c.Name, err)
					continue
				}
				r.Widgets++
			}
		}
	}
	if o.HideOthers {
		for _, tl := range ex.Tiles {
			if tl.Kind == "link" || named[tl.Key] || tl.Hidden {
				continue
			}
			st := store.HomeTile{Key: tl.Key}
			if tl.Stored != nil {
				st = *tl.Stored
			}
			h := true
			st.Hidden = &h
			if err := t.SetHomeTile(ctx, st); err != nil {
				fail("hide "+tl.Name, err)
				continue
			}
			r.Hidden++
		}
	}
	if may("order") && len(p.order) > 0 {
		names := slices.Clone(p.order)
		for _, s := range ex.Groups {
			if !slices.Contains(names, s.Name) {
				names = append(names, s.Name)
			}
		}
		if err := t.SetHomeGroupOrder(ctx, names); err != nil {
			fail("group order", err)
		}
		if len(order) > 0 {
			for _, tl := range ex.Tiles {
				if !slices.Contains(order, tl.Key) {
					order = append(order, tl.Key)
				}
			}
			if err := t.SetHomeOrder(ctx, order); err != nil {
				fail("card order", err)
			}
		}
	}

	// Bookmarks.
	for _, g := range p.Bookmarks {
		for _, b := range g.Items {
			if b.Why != "" {
				continue
			}
			var cur *store.HomeBookmark
			for i := range ex.Bookmarks {
				if ex.Bookmarks[i].Group == g.Name && ex.Bookmarks[i].Name == b.Name {
					cur = &ex.Bookmarks[i]
				}
			}
			var err error
			switch {
			case cur == nil:
				_, err = t.AddHomeBookmark(ctx, b.HomeBookmark)
			case !may("bookmark:" + g.Name + "/" + b.Name):
				continue
			default:
				nb := b.HomeBookmark
				nb.ID = cur.ID
				err = t.UpdateHomeBookmark(ctx, nb)
			}
			if err != nil {
				fail("bookmark "+b.Name, err)
				continue
			}
			r.Bookmarks++
		}
	}

	// The info strip: added to an empty one, or replacing it when asked.
	if len(p.Info) > 0 && may("info") {
		for _, h := range ex.Info {
			wid, err := t.DeleteHomeInfo(ctx, h.ID)
			if err != nil {
				fail("info strip", err)
				continue
			}
			if wid > 0 {
				if err := t.RemoveWidget(ctx, wid); err != nil {
					fail("info strip", err)
				}
			}
		}
		for _, in := range p.Info {
			if in.Problem != "" {
				continue
			}
			h := store.HomeInfo{Kind: in.Kind, Settings: in.Settings}
			if in.Kind == "widget" && len(in.Widget.Missing) > 0 {
				r.KeysNeeded = append(r.KeysNeeded, in.Widget.Name+" in the info strip ("+strings.Join(in.Widget.Missing, ", ")+")")
				continue
			}
			if in.Kind == "widget" {
				id, err := t.AddWidget(ctx, in.Widget.cfg)
				if err != nil {
					fail("info "+in.Type, err)
					continue
				}
				h.WidgetID = id
			}
			if _, err := t.AddHomeInfo(ctx, h); err != nil {
				fail("info "+in.Type, err)
				if h.WidgetID > 0 {
					_ = t.RemoveWidget(ctx, h.WidgetID)
				}
				continue
			}
			r.Info++
		}
	}

	// The look.
	if p.Look != nil && may("look") {
		b, err := json.Marshal(p.look)
		if err == nil {
			err = t.SetUISetting(ctx, home.SettingLook, string(b))
		}
		if err != nil {
			fail("layout and appearance", err)
		} else {
			r.Look = true
		}
	}
	return r
}

// applyTile stores an imported service's name, group, description and icon
// on the card Rackward found, keeping each choice that conflicts unless asked.
func applyTile(ctx context.Context, t Target, tl *Tile, c Card, group string, may func(string) bool) error {
	if tl == nil {
		return fmt.Errorf("the card is gone")
	}
	st := store.HomeTile{Key: tl.Key, Manual: tl.Kind == "link"}
	if tl.Stored != nil {
		st = *tl.Stored
	}
	if tl.Kind == "link" {
		st.URL, st.Manual = tl.URL, true
		if st.Name == "" {
			st.Name = tl.Name
		}
		if st.Category == "" {
			st.Category = tl.Category
		}
	}
	id := "tile:" + tl.Key + ":"
	if c.Name != tl.Name && may(id+"name") {
		st.Name = c.Name
	}
	if may(id + "category") {
		st.Category = group
	}
	if c.Description != "" && may(id+"description") {
		st.Description = c.Description
	}
	if c.Icon != "" && may(id+"icon") {
		st.Icon = c.Icon
	}
	return t.SetHomeTile(ctx, st)
}
