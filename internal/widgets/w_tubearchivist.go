// Widget "tubearchivist", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/tubearchivist/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	register(&Def{
		Slug: "tubearchivist", Name: "Tube Archivist", Apps: []string{"tubearchivist"}, Upstream: up("tubearchivist"),
		Auth:   Auth{Kind: AuthHeader, Name: "Authorization", Prefix: "Token "},
		Inputs: []Input{keyInput("API token", "Settings → Application → API token.")},
		Endpoints: []Endpoint{
			{Name: "downloads", Path: "/api/stats/download"},
			{Name: "videos", Path: "/api/stats/video"},
			{Name: "channels", Path: "/api/stats/channel"},
			{Name: "playlists", Path: "/api/stats/playlist"},
		},
		Fields: []Field{
			{Key: "downloads", Label: "Queue", Format: FNumber, Default: true, From: []string{"downloads"}, Value: numOr0("downloads", "pending")},
			{Key: "videos", Label: "Videos", Format: FNumber, Default: true, From: []string{"videos"}, Value: numOr0("videos", "doc_count")},
			{Key: "channels", Label: "Channels", Format: FNumber, Default: true, From: []string{"channels"}, Value: numOr0("channels", "doc_count")},
			{Key: "playlists", Label: "Playlists", Format: FNumber, Default: true, From: []string{"playlists"}, Value: numOr0("playlists", "doc_count")},
		},
		Guide: Guide{
			Needs: "Tube Archivist's address and its API token.",
			Steps: []string{"In Tube Archivist open Settings → Application and copy the API token.",
				"The token is the admin's and can't be limited: Rackward only ever sends GET with it."},
			ReadOnly: "Rackward sends only GET requests to Tube Archivist (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401 or 403: the token is wrong or was renewed.",
				"Not a JSON answer: the address points at another app or a login page in front of it."},
		},
	})
}
