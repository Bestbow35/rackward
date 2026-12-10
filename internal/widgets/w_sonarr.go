// Widget "sonarr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/sonarr/widget.js and component.jsx. Homepage is licensed under the
// GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine, the key sent as a header rather than in the URL.

package widgets

func init() {
	register(&Def{
		Slug: "sonarr", Name: "Sonarr", Apps: []string{"sonarr"}, Upstream: up("sonarr"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-Api-Key"},
		Inputs: []Input{keyInput("API key", "Settings → General → Security.")},
		Endpoints: []Endpoint{
			{Name: "wanted/missing", Path: "/api/v3/wanted/missing?pageSize=1"},
			{Name: "queue", Path: "/api/v3/queue?pageSize=1"},
			{Name: "series", Path: "/api/v3/series"},
			{Name: "queue/details", Path: "/api/v3/queue/details?includeEpisode=true"},
		},
		Fields: []Field{
			{Key: "wanted", Label: "Wanted", Format: FNumber, Default: true, From: []string{"wanted/missing"}, Path: "totalRecords"},
			{Key: "queued", Label: "Queued", Format: FNumber, Default: true, From: []string{"queue"}, Path: "totalRecords"},
			{Key: "series", Label: "Series", Format: FNumber, Default: true, From: []string{"series"}, Value: lenOf("series", "")},
			{Key: "queue", Label: "Queue", Format: FList, From: []string{"queue/details", "series"}, Value: arrQueue("series", "seriesId")},
		},
		Borrow: []Borrow{{From: "media", Kind: "sonarr", Inputs: map[string]string{"key": "api_key"}}},
		Guide:  mediaGuide("Sonarr", arrKeySteps),
	})
}
