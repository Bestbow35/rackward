package homeversion

import (
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/store"
)

type rows = []store.HomeRow

func snap(look string, tables map[string]rows) store.HomeSnapshot {
	return store.HomeSnapshot{Look: look, Tables: tables}
}

func TestChanges(t *testing.T) {
	names := map[string]string{"service:1": "Sonarr", "service:2": "Plex"}
	wiki := store.HomeRow{"key": "link:1", "name": "Wiki", "url": "https://wiki.example.invalid", "manual": int64(1), "position": int64(1)}
	notes := store.HomeRow{"key": "link:2", "name": "Notes", "url": "", "manual": int64(1), "position": int64(2)}
	sonarr := store.HomeRow{"key": "service:1", "name": "", "span": int64(2), "manual": int64(0), "position": int64(0)}
	widget := store.HomeRow{"id": int64(7), "tile_key": "link:1", "slug": "sonarr", "secrets": `{"key":"sealed"}`, "settings": "{}", "position": int64(1)}
	for _, c := range []struct {
		name     string
		from, to store.HomeSnapshot
		want     []string
	}{
		{"the same", snap(`{"card_size":"lg"}`, map[string]rows{"home_tile": {wiki}}), snap(`{"card_size":"lg"}`, map[string]rows{"home_tile": {wiki}}), nil},
		{"page settings", snap(`{"card_size":"lg"}`, nil), snap("", nil), []string{"Page settings: card_size"}},
		{"a removed link and its widget come back, with its keys",
			snap("", map[string]rows{}),
			snap("", map[string]rows{"home_tile": {wiki}, "home_widget": {widget}}),
			[]string{"Link Wiki: comes back", "The Sonarr widget on Wiki: comes back, with its keys"}},
		{"a card made for widgets added since goes",
			snap("", map[string]rows{"home_tile": {wiki, notes}}),
			snap("", map[string]rows{"home_tile": {wiki}}),
			[]string{"Card Notes: removed (added after this version)"}},
		{"a found card's choices, by the name Home shows",
			snap("", map[string]rows{"home_tile": {{"key": "service:1", "name": "TV", "span": int64(0), "manual": int64(0)}}}),
			snap("", map[string]rows{"home_tile": {sonarr}}),
			[]string{"Sonarr: name, width"}},
		{"a found card back to what Rackward found",
			snap("", map[string]rows{"home_tile": {sonarr}}),
			snap("", map[string]rows{}),
			[]string{"Sonarr: width"}},
		{"a widget's keys and settings",
			snap("", map[string]rows{"home_tile": {wiki}, "home_widget": {{"id": int64(7), "tile_key": "link:1", "slug": "sonarr", "secrets": "{}", "settings": `{"a":"b"}`, "position": int64(1)}}}),
			snap("", map[string]rows{"home_tile": {wiki}, "home_widget": {widget}}),
			[]string{"The Sonarr widget on Wiki: keys, settings"}},
		{"orders",
			snap("", map[string]rows{"home_tile": {{"key": "link:1", "name": "Wiki", "manual": int64(1), "url": "u", "position": int64(2)}, {"key": "link:2", "name": "N", "manual": int64(1), "url": "u", "position": int64(1)}},
				"home_group": {{"name": "A", "position": int64(1)}, {"name": "B", "position": int64(2)}}}),
			snap("", map[string]rows{"home_tile": {{"key": "link:1", "name": "Wiki", "manual": int64(1), "url": "u", "position": int64(1)}, {"key": "link:2", "name": "N", "manual": int64(1), "url": "u", "position": int64(2)}},
				"home_group": {{"name": "B", "position": int64(1)}, {"name": "A", "position": int64(2)}}}),
			[]string{"The cards' order", "The groups' order"}},
		{"groups, bookmarks, info, icons",
			snap("", map[string]rows{
				"home_group":    {{"name": "Media", "width": int64(6)}},
				"home_bookmark": {{"id": int64(3), "name": "New", "position": int64(1)}},
				"home_info":     {{"id": int64(1), "kind": "greeting", "settings": `{"text":"Hi"}`}},
				"home_icon":     {{"tile_key": "service:2", "variant": "main", "$blob:data": "aa", "type": "image/png"}},
			}),
			snap("", map[string]rows{
				"home_group":    {{"name": "Media", "width": int64(3)}, {"name": "Docs", "width": int64(0)}},
				"home_bookmark": {{"id": int64(1), "name": "Manual", "position": int64(1)}},
				"home_info":     {{"id": int64(1), "kind": "greeting", "settings": `{"text":"Hello"}`}},
				"home_icon":     {{"tile_key": "service:2", "variant": "main", "$blob:data": "bb", "type": "image/png"}},
			}),
			[]string{"Plex: uploaded icon", "Group Media: width", "Group Docs: its look comes back", "Bookmark Manual: comes back",
				"Bookmark New: removed (added after this version)", "Info strip: the greeting: settings"}},
	} {
		got := Changes(c.from, c.to, names)
		if c.want == nil {
			c.want = []string{}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// The words never carry an address, a setting or a key.
func TestChangesSayNoSecrets(t *testing.T) {
	from := snap("", map[string]rows{})
	to := snap("", map[string]rows{
		"home_tile":     {{"key": "link:1", "name": "Wiki", "url": "https://10.0.0.99/secret-path", "manual": int64(1)}},
		"home_widget":   {{"id": int64(1), "tile_key": "link:1", "slug": "sonarr", "url": "http://10.0.0.98", "secrets": `{"key":"SEALEDVALUE"}`, "settings": `{"user":"admin"}`}},
		"home_bookmark": {{"id": int64(1), "name": "B", "url": "https://10.0.0.97"}},
	})
	for _, line := range Changes(from, to, nil) {
		for _, bad := range []string{"10.0.0.", "SEALEDVALUE", "admin", "secret-path"} {
			if strings.Contains(line, bad) {
				t.Errorf("%q says %q", line, bad)
			}
		}
	}
}
