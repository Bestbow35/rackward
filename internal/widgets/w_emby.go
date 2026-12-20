// Widget "emby", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/emby/widget.js and component.jsx. Homepage is licensed under the
// GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine, the key sent as a header rather than in the URL, and
// without the pause / unpause buttons (they write).

package widgets

func init() {
	register(&Def{
		Slug: "emby", Name: "Emby", Apps: []string{"emby"}, Upstream: up("emby"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-Emby-Token"},
		Inputs: []Input{keyInput("API key", "Settings → Advanced → API Keys.")},
		Endpoints: []Endpoint{
			{Name: "sessions", Path: "/emby/Sessions"},
			{Name: "counts", Path: "/emby/Items/Counts"},
		},
		Fields: embyFields(false),
		Borrow: []Borrow{{From: "media", Kind: "emby", Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs: "Emby's address and an API key.",
			Steps: []string{"In Emby open Settings → Advanced → API Keys and add a key named Rackward.",
				"Emby's API keys can't be limited: Rackward only ever sends GET with it."},
			ReadOnly: "Rackward sends only GET requests to Emby (httpx refuses anything else before it leaves). Homepage's pause and play buttons aren't taken: they write.",
			Failures: []string{"HTTP 401: the key is wrong or was revoked.",
				"Now playing stays empty: nothing is playing, or the stream is on another Emby server."},
		},
	})
}
