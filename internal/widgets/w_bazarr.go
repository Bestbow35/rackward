// Widget "bazarr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/bazarr/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine, the key sent as a header rather than in the URL.

package widgets

func init() {
	register(&Def{
		Slug: "bazarr", Name: "Bazarr", Apps: []string{"bazarr"}, Upstream: up("bazarr"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-API-KEY"},
		Borrow: []Borrow{{From: "media", Kind: "bazarr", Inputs: map[string]string{"key": "api_key"}}},
		Inputs: []Input{keyInput("API key", "Settings → Application → General → Security (before 1.6: Settings → General).")},
		Endpoints: []Endpoint{
			{Name: "episodes", Path: "/api/episodes/wanted?length=1"},
			{Name: "movies", Path: "/api/movies/wanted?length=1"},
		},
		Fields: []Field{
			{Key: "missingEpisodes", Label: "Missing episodes", Format: FNumber, Default: true, From: []string{"episodes"}, Path: "total"},
			{Key: "missingMovies", Label: "Missing movies", Format: FNumber, Default: true, From: []string{"movies"}, Path: "total"},
		},
		Guide: Guide{
			Needs: "Bazarr's address and its API key.",
			Steps: []string{"In Bazarr open Settings → Application → General → Security (before 1.6: Settings → General) and copy the API key.",
				"Bazarr has one key and no read-only keys: Rackward only ever sends GET with it."},
			ReadOnly: "Rackward sends only GET requests to Bazarr (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401: the key is wrong or was regenerated.",
				"Not a JSON answer: the address points at another app or a login page in front of it."},
		},
	})
}
