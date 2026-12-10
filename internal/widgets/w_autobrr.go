// Widget "autobrr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/autobrr/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	register(&Def{
		Slug: "autobrr", Name: "autobrr", Apps: []string{"autobrr"}, Upstream: up("autobrr"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-API-Token"},
		Inputs: []Input{keyInput("API key", "Settings → API keys.")},
		Endpoints: []Endpoint{
			{Name: "stats", Path: "/api/release/stats"},
			{Name: "filters", Path: "/api/filters"},
			{Name: "indexers", Path: "/api/release/indexers"},
		},
		Fields: []Field{
			{Key: "approvedPushes", Label: "Approved", Format: FNumber, Default: true, From: []string{"stats"}, Path: "push_approved_count"},
			{Key: "rejectedPushes", Label: "Rejected", Format: FNumber, Default: true, From: []string{"stats"}, Path: "push_rejected_count"},
			{Key: "filters", Label: "Filters", Format: FNumber, Default: true, From: []string{"filters"}, Value: lenOf("filters", "")},
			{Key: "indexers", Label: "Indexers", Format: FNumber, Default: true, From: []string{"indexers"}, Value: lenOf("indexers", "")},
		},
		Guide: Guide{
			Needs: "autobrr's address and an API key.",
			Steps: []string{"In autobrr open Settings → API keys and create a key named Rackward.",
				"autobrr keys can't be limited to reading: Rackward only ever sends GET with it."},
			ReadOnly: "Rackward sends only GET requests to autobrr (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401: the key is wrong or was deleted.",
				"Not a JSON answer: the address points at another app or a login page in front of it."},
		},
	})
}
