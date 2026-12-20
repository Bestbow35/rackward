// Widget "jellyfin", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/jellyfin/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine, reading the current API paths (Homepage's
// version 2) with the MediaBrowser header for every version, and without the
// pause / unpause buttons (they write).

package widgets

func init() {
	register(&Def{
		Slug: "jellyfin", Name: "Jellyfin", Apps: []string{"jellyfin"}, Upstream: up("jellyfin", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthHeader, Name: "Authorization",
			Prefix: `MediaBrowser Client="Rackward", Device="Rackward", DeviceId="rackward-home", Version="1.0", Token="`, Suffix: `"`},
		Inputs: []Input{keyInput("API key", "Dashboard → API Keys.")},
		Endpoints: []Endpoint{
			{Name: "sessions", Path: "/Sessions"},
			{Name: "counts", Path: "/Items/Counts"},
		},
		Fields: embyFields(true),
		Borrow: []Borrow{{From: "media", Kind: "jellyfin", Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs: "Jellyfin's address and an API key.",
			Steps: []string{"In Jellyfin open Dashboard → API Keys (Advanced) and add a key named Rackward.",
				"Jellyfin's API keys can't be limited: Rackward only ever sends GET with it."},
			ReadOnly: "Rackward sends only GET requests to Jellyfin (httpx refuses anything else before it leaves). Homepage's pause and play buttons aren't taken: they write.",
			Failures: []string{"HTTP 401: the key is wrong or was revoked.",
				"Now playing stays empty: nothing is playing, or the stream is on another Jellyfin server."},
		},
	})
}
