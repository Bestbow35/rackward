// Widget "karakeep", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/karakeep/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"stats"}
	f := func(key, label, path string, def bool) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: def, From: from, Path: path}
	}
	register(&Def{
		Slug: "karakeep", Name: "Karakeep", Apps: []string{"karakeep"}, Upstream: up("karakeep"),
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("API key", "User settings → API keys.")},
		Endpoints: []Endpoint{{Name: "stats", Path: "/api/v1/users/me/stats"}},
		Fields: []Field{f("bookmarks", "Bookmarks", "numBookmarks", true), f("favorites", "Favourites", "numFavorites", true),
			f("archived", "Archived", "numArchived", true), f("highlights", "Highlights", "numHighlights", true),
			f("lists", "Lists", "numLists", false), f("tags", "Tags", "numTags", false)},
		Guide: simpleGuide("Karakeep", "Karakeep's address and an API key.",
			[]string{"In Karakeep open User settings → API keys → New key, and copy it."}),
	})
}
