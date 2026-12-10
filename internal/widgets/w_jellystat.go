// Widget "jellystat", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/jellystat/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"views"}
	register(&Def{
		Slug: "jellystat", Name: "Jellystat", Apps: []string{"jellystat"}, Upstream: up("jellystat"),
		Auth: Auth{Kind: AuthHeader, Name: "X-API-Token"},
		Inputs: []Input{keyInput("API key", "Settings → API Keys."),
			{Name: "days", Label: "Days", Type: "number", Default: "30", Help: "Plays over this many days."}},
		Endpoints: []Endpoint{{Name: "views", Path: "/stats/getViewsByLibraryType?days={days}"}},
		Fields: []Field{
			{Key: "songs", Label: "Songs", Format: FNumber, Default: true, From: from, Path: "Audio"},
			{Key: "movies", Label: "Movies", Format: FNumber, Default: true, From: from, Path: "Movie"},
			{Key: "episodes", Label: "Episodes", Format: FNumber, Default: true, From: from, Path: "Series"},
			{Key: "other", Label: "Other", Format: FNumber, Default: true, From: from, Path: "Other"},
		},
		Guide: Guide{
			Needs:    "Jellystat's address and an API key.",
			Steps:    []string{"In Jellystat open Settings → API Keys and add a key named Rackward."},
			ReadOnly: "Rackward sends only GET requests to Jellystat (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401 or 403: the key is wrong or was deleted.",
				"Not a JSON answer: the address points at another app or a login page in front of it."},
		},
	})
}
