// Widget "sportarr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/sportarr/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	register(&Def{
		Slug: "sportarr", Name: "Sportarr", Apps: []string{"sportarr"}, Upstream: up("sportarr"),
		Auth:   Auth{Kind: AuthQuery, Name: "apikey"},
		Inputs: []Input{keyInput("API key", "Settings → General → Security.")},
		Endpoints: []Endpoint{
			{Name: "wanted/missing", Path: "/api/wanted/missing?page=1&pageSize=1"},
			{Name: "queue", Path: "/api/queue"},
			{Name: "leagues", Path: "/api/leagues"},
		},
		Fields: []Field{
			{Key: "wanted", Label: "Wanted", Format: FNumber, Default: true, From: []string{"wanted/missing"}, Path: "totalRecords"},
			{Key: "queued", Label: "Queued", Format: FNumber, Default: true, From: []string{"queue"}, Value: lenOf("queue", "")},
			{Key: "leagues", Label: "Leagues", Format: FNumber, Default: true, From: []string{"leagues"}, Value: lenOf("leagues", "")},
		},
		Guide: mediaGuide("Sportarr", arrKeySteps),
	})
}
