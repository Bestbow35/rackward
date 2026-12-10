// Widget "mealie", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/mealie/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"stats"}
	register(&Def{
		Slug: "mealie", Name: "Mealie", Apps: []string{"mealie"}, Upstream: up("mealie"),
		Auth: Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("API token", "Your profile → API tokens."),
			{Name: "version", Label: "API version", Type: "select", Options: []string{"2", "1"}, Default: "2",
				Help: "2 for Mealie 2.0 and later (households), 1 before."}},
		Adapter: gets(map[string]func(*Conf) string{"stats": func(c *Conf) string {
			if c.In("version") == "1" {
				return "/api/groups/statistics"
			}
			return "/api/households/statistics"
		}}, nil),
		Fields: []Field{
			{Key: "recipes", Label: "Recipes", Format: FNumber, Default: true, From: from, Path: "totalRecipes"},
			{Key: "users", Label: "Users", Format: FNumber, Default: true, From: from, Path: "totalUsers"},
			{Key: "categories", Label: "Categories", Format: FNumber, Default: true, From: from, Path: "totalCategories"},
			{Key: "tags", Label: "Tags", Format: FNumber, Default: true, From: from, Path: "totalTags"},
		},
		Guide: simpleGuide("Mealie", "Mealie's address and an API token.",
			[]string{"In Mealie open your profile → Manage your API tokens → Generate, and copy it."},
			"HTTP 404: pick API version 1 for Mealie before 2.0."),
	})
}
