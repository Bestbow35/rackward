// Widget "prowlarr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/prowlarr/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine, the key sent as a header rather than in the URL.

package widgets

func init() {
	sum := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "indexerstats", "indexers")
			if err != nil {
				return nil, err
			}
			return sumOf(a, key), nil
		}
	}
	from := []string{"indexerstats"}
	register(&Def{
		Slug: "prowlarr", Name: "Prowlarr", Apps: []string{"prowlarr"}, Upstream: up("prowlarr"),
		Auth:      Auth{Kind: AuthHeader, Name: "X-Api-Key"},
		Inputs:    []Input{keyInput("API key", "Settings → General → Security.")},
		Endpoints: []Endpoint{{Name: "indexerstats", Path: "/api/v1/indexerstats"}},
		Fields: []Field{
			{Key: "numberOfGrabs", Label: "Grabs", Format: FNumber, Default: true, From: from, Value: sum("numberOfGrabs")},
			{Key: "numberOfQueries", Label: "Queries", Format: FNumber, Default: true, From: from, Value: sum("numberOfQueries")},
			{Key: "numberOfFailGrabs", Label: "Fail grabs", Format: FNumber, Default: true, From: from, Value: sum("numberOfFailedGrabs")},
			{Key: "numberOfFailQueries", Label: "Fail queries", Format: FNumber, Default: true, From: from, Value: sum("numberOfFailedQueries")},
		},
		Borrow: []Borrow{{From: "media", Kind: "prowlarr", Inputs: map[string]string{"key": "api_key"}}},
		Guide:  mediaGuide("Prowlarr", arrKeySteps),
	})
}
