// Widget "tandoor", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/tandoor/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	space := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			v := d["space"]
			if m, ok := v.(map[string]any); ok {
				v = m["results"]
			}
			a, ok := v.([]any)
			if !ok || len(a) == 0 {
				return nil, errorText("space: no space in the answer")
			}
			return getNum(Docs{"s": a[0]}, "s", key)
		}
	}
	register(&Def{
		Slug: "tandoor", Name: "Tandoor", Apps: []string{"tandoor"}, Upstream: up("tandoor"),
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("API token", "Settings → API → New token, with the read scope.")},
		Endpoints: []Endpoint{{Name: "space", Path: "/api/space/"}, {Name: "keyword", Path: "/api/keyword/"}},
		Fields: []Field{
			{Key: "users", Label: "Users", Format: FNumber, Default: true, From: []string{"space"}, Value: space("user_count")},
			{Key: "recipes", Label: "Recipes", Format: FNumber, Default: true, From: []string{"space"}, Value: space("recipe_count")},
			{Key: "keywords", Label: "Keywords", Format: FNumber, Default: true, From: []string{"keyword"}, Path: "count"},
		},
		Guide: Guide{
			Needs:    "Tandoor's address and an API token with the read scope.",
			Steps:    []string{"In Tandoor open Settings → API, make a token with scope read only, and copy it."},
			ReadOnly: "A token with only the read scope can't change anything; Rackward also sends only GET requests.",
			Failures: []string{"HTTP 403: the token lacks the read scope or expired.",
				"Not a JSON answer: the address isn't Tandoor."},
		},
	})
}
