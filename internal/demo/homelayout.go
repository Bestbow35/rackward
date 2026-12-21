package demo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// LayoutStore is what seeding Home's layout needs from the store (M36).
type LayoutStore interface {
	HomeInfos(ctx context.Context) ([]store.HomeInfo, error)
	AddHomeInfo(ctx context.Context, h store.HomeInfo) (int64, error)
	HomeBookmarks(ctx context.Context) ([]store.HomeBookmark, error)
	AddHomeBookmark(ctx context.Context, b store.HomeBookmark) (int64, error)
	HomeGroups(ctx context.Context) ([]store.HomeGroup, error)
	SetHomeGroup(ctx context.Context, g store.HomeGroup) error
	SetHomeGroupOrder(ctx context.Context, names []string) error
	UISetting(ctx context.Context, key string) (string, error)
	SetUISetting(ctx context.Context, key, value string) error
	AddHomeLink(ctx context.Context, t store.HomeTile) (string, error)
}

// demoBookmarks are public documentation links: nobody's own.
var demoBookmarks = []store.HomeBookmark{
	{Group: "Docs", Name: "Rackward", Abbr: "RW", URL: "https://github.com/Bestbow35/rackward", Description: "Source and releases"},
	{Group: "Docs", Name: "Proxmox VE", Icon: "proxmox", URL: "https://pve.proxmox.com/wiki/Main_Page", Description: "Wiki"},
	{Group: "Docs", Name: "OpenWrt", Icon: "openwrt", URL: "https://openwrt.org/docs/start", Description: "User guide"},
}

// demoTabs puts the demo's groups on two tabs; the rest show on both.
var demoTabs = map[string]string{"Media": "Media", "Downloads": "Media", "Network": "Lab", "Infrastructure": "Lab", "Monitoring": "Lab"}

// SeedHomeLayout gives a fresh demo Home an info strip (a greeting, the
// clock, a web search and this host's resources), a bookmark group, two
// tabs and a section (decision 0082). It does nothing once Home has an info strip, bookmarks or page
// settings, so what the visitor changes stays.
func SeedHomeLayout(ctx context.Context, st LayoutStore, m *widgets.Manager) error {
	infos, err := st.HomeInfos(ctx)
	if err != nil {
		return err
	}
	bms, err := st.HomeBookmarks(ctx)
	if err != nil {
		return err
	}
	look, err := st.UISetting(ctx, home.SettingLook)
	if err != nil {
		return err
	}
	if len(infos) > 0 || len(bms) > 0 || look != "" {
		return nil
	}
	var errs []error
	for _, h := range []store.HomeInfo{
		{Kind: "greeting", Settings: map[string]string{"text": "Demo lab", "size": "xl"}},
		{Kind: "datetime", Settings: map[string]string{"format": `{"dateStyle":"full","timeStyle":"short"}`}},
	} {
		if _, err := st.AddHomeInfo(ctx, h); err != nil {
			errs = append(errs, err)
		}
	}
	if m != nil {
		id, err := m.Add(ctx, widgets.Config{Tile: store.InfoWidgetTile, Slug: "resources",
			Settings: map[string]string{"disk": "/"}, Secrets: map[string]*string{}})
		if err == nil {
			_, err = st.AddHomeInfo(ctx, store.HomeInfo{Kind: "widget", WidgetID: id})
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("resources: %w", err))
		}
	}
	if _, err := st.AddHomeInfo(ctx, store.HomeInfo{Kind: "search", Settings: map[string]string{"provider": "duckduckgo,google"}}); err != nil {
		errs = append(errs, err)
	}
	if m != nil {
		errs = append(errs, seedOwnCards(ctx, st, m))
	}
	for _, b := range demoBookmarks {
		if _, err := st.AddHomeBookmark(ctx, b); err != nil {
			errs = append(errs, err)
		}
	}
	groups, err := st.HomeGroups(ctx)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	have := map[string]store.HomeGroup{}
	for _, g := range groups {
		have[g.Name] = g
	}
	for _, name := range slices.Sorted(maps.Keys(demoTabs)) {
		g, ok := have[name]
		if !ok {
			g = store.HomeGroup{Name: name}
		}
		g.Tab = demoTabs[name]
		have[name] = g
		if err := st.SetHomeGroup(ctx, g); err != nil {
			errs = append(errs, err)
		}
	}
	// A section (decision 0082): Media and Downloads side by side inside it, half the row each, their cards stacked.
	for _, s := range []store.HomeGroup{{Name: "Arr stack", Tab: "Media", Own: true}, {Name: "Media", Parent: "Arr stack"},
		{Name: "Downloads", Parent: "Arr stack"}} {
		g := have[s.Name]
		g.Name, g.Own, g.Parent = s.Name, s.Own, s.Parent
		if s.Tab != "" {
			g.Tab = s.Tab
		}
		if s.Parent != "" {
			g.Width, g.Style = 6, "column"
		}
		if err := st.SetHomeGroup(ctx, g); err != nil {
			errs = append(errs, err)
		}
	}
	if err := st.SetHomeGroupOrder(ctx, []string{glance, "Arr stack", "Media", "Downloads", "Network", "Infrastructure", "Monitoring",
		"Docs"}); err != nil {
		errs = append(errs, err)
	}
	docs := have["Docs"]
	docs.Name, docs.Style = "Docs", "column"
	if err := st.SetHomeGroup(ctx, docs); err != nil {
		errs = append(errs, err)
	}
	l := home.DefaultLook()
	l.Tabs = []string{"Lab", "Media"}
	b, _ := json.Marshal(l)
	if err := st.SetUISetting(ctx, home.SettingLook, string(b)); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// glance is the group of the demo's cards that need no app.
const glance = "At a glance"

// demoCards are cards without an app behind them (decision 0101).
var demoCards = []struct {
	name, slug string
	settings   map[string]string
	fields     []string
}{
	{"Needs attention", "attention", nil, nil},
	{"Weather", "openmeteo", map[string]string{"latitude": "10", "longitude": "20", "label": "Testville"}, []string{"forecast"}},
	{"Calendar", "calendar", nil, nil},
	{"Clock", "clock", map[string]string{"zone2": "America/New_York"}, nil},
	{"Network overview", "overview", nil, nil},
	{"Note", "note", map[string]string{"text": "Change the NAS's spare disk on Saturday.\nHow: https://example.com/spare-disk"}, nil},
}

// seedOwnCards adds demoCards. The demo answers its widgets' requests itself,
// so those that use the internet are switched on.
func seedOwnCards(ctx context.Context, st LayoutStore, m *widgets.Manager) error {
	errs := []error{st.SetUISetting(ctx, widgets.SettingInternet, "1")}
	for _, c := range demoCards {
		d, ok := widgets.Get(c.slug)
		if !ok || (d.Internet && (m.Internet == nil || !m.Internet(ctx))) {
			continue
		}
		key, err := st.AddHomeLink(ctx, store.HomeTile{Name: c.name, Category: glance})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		set := map[string]string{}
		for _, in := range d.Inputs {
			if in.Default != "" {
				set[in.Name] = in.Default
			}
		}
		maps.Copy(set, c.settings)
		w := widgets.Config{Tile: key, Slug: c.slug, Settings: set, Secrets: map[string]*string{}}
		for _, f := range c.fields {
			w.Fields = append(w.Fields, widgets.FieldChoice{Key: f})
		}
		if _, err := m.Add(ctx, w); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.slug, err))
		}
	}
	return errors.Join(errs...)
}
