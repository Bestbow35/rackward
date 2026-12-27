// Widget "linkding" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

func init() {
	total := func(key, label string, def bool) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: def, From: []string{key}, Path: "count"}
	}
	register(&Def{
		Slug: "linkding", Name: "Linkding", Own: true, Apps: []string{"linkding"}, Upstream: "Rackward",
		Auth:   Auth{Kind: AuthHeader, Name: "Authorization", Prefix: "Token "},
		Inputs: []Input{keyInput("API token", "Settings → Integrations → REST API.")},
		Endpoints: []Endpoint{{Name: "bookmarks", Path: "/api/bookmarks/?limit=1"}, {Name: "unread", Path: "/api/bookmarks/?limit=1&q=%21unread"},
			{Name: "archived", Path: "/api/bookmarks/archived/?limit=1"}, {Name: "tags", Path: "/api/tags/?limit=1"}},
		Fields: []Field{total("bookmarks", "Bookmarks", true), total("unread", "Unread", true), total("tags", "Tags", true), total("archived", "Archived", false)},
		Guide: simpleGuide("Linkding", "Linkding's address (port 9090) and an API token.",
			[]string{"In Linkding open Settings → Integrations and copy the token under REST API.",
				"Linkding has no read-only tokens: Rackward only ever sends GET with it."},
			"Fewer bookmarks than expected: a token counts its own user's only."),
	})
}
