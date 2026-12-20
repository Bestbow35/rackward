// Widget "lidarr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/lidarr/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine, the key sent as a header rather than in the URL.

package widgets

func init() {
	register(&Def{
		Slug: "lidarr", Name: "Lidarr", Apps: []string{"lidarr"}, Upstream: up("lidarr"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-Api-Key"},
		Borrow: []Borrow{{From: "media", Kind: "lidarr", Inputs: map[string]string{"key": "api_key"}}},
		Inputs: []Input{keyInput("API key", "Settings → General → Security.")},
		Endpoints: []Endpoint{
			{Name: "wanted/missing", Path: "/api/v1/wanted/missing?pageSize=1"},
			{Name: "queue/status", Path: "/api/v1/queue/status"},
			{Name: "artist", Path: "/api/v1/artist"},
		},
		Fields: []Field{
			{Key: "wanted", Label: "Wanted", Format: FNumber, Default: true, From: []string{"wanted/missing"}, Path: "totalRecords"},
			{Key: "queued", Label: "Queued", Format: FNumber, Default: true, From: []string{"queue/status"}, Path: "totalCount"},
			{Key: "artists", Label: "Artists", Format: FNumber, Default: true, From: []string{"artist"}, Value: lenOf("artist", "")},
		},
		Guide: mediaGuide("Lidarr", arrKeySteps),
	})
}
