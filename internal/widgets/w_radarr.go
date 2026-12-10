// Widget "radarr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/radarr/widget.js and component.jsx. Homepage is licensed under the
// GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine, the key sent as a header rather than in the URL.

package widgets

func init() {
	movies := func(ok func(map[string]any) bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "movie", "")
			if err != nil {
				return nil, err
			}
			return countWhere(a, ok), nil
		}
	}
	register(&Def{
		Slug: "radarr", Name: "Radarr", Apps: []string{"radarr"}, Upstream: up("radarr"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-Api-Key"},
		Inputs: []Input{keyInput("API key", "Settings → General → Security.")},
		Endpoints: []Endpoint{
			{Name: "movie", Path: "/api/v3/movie"},
			{Name: "queue/status", Path: "/api/v3/queue/status"},
			{Name: "queue/details", Path: "/api/v3/queue/details"},
		},
		Fields: []Field{
			{Key: "wanted", Label: "Wanted", Format: FNumber, Default: true, From: []string{"movie"},
				Value: movies(func(m map[string]any) bool {
					return truthy(m["monitored"]) && !truthy(m["hasFile"]) && truthy(m["isAvailable"])
				})},
			{Key: "missing", Label: "Missing", Format: FNumber, Default: true, From: []string{"movie"},
				Value: movies(func(m map[string]any) bool { return truthy(m["monitored"]) && !truthy(m["hasFile"]) })},
			{Key: "queued", Label: "Queued", Format: FNumber, Default: true, From: []string{"queue/status"}, Path: "totalCount"},
			{Key: "movies", Label: "Movies", Format: FNumber, Default: true, From: []string{"movie"},
				Value: movies(func(m map[string]any) bool { return truthy(m["hasFile"]) })},
			{Key: "queue", Label: "Queue", Format: FList, From: []string{"queue/details", "movie"}, Value: arrQueue("movie", "movieId")},
		},
		Borrow: []Borrow{{From: "media", Kind: "radarr", Inputs: map[string]string{"key": "api_key"}}},
		Guide:  mediaGuide("Radarr", arrKeySteps),
	})
}
