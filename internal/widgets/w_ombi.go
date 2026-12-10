// Widget "ombi", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/ombi/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"count"}
	register(&Def{
		Slug: "ombi", Name: "Ombi", Apps: []string{"ombi"}, Upstream: up("ombi"),
		Auth:      Auth{Kind: AuthHeader, Name: "X-API-Key"},
		Inputs:    []Input{keyInput("API key", "Settings → Ombi → Ombi Configuration.")},
		Endpoints: []Endpoint{{Name: "count", Path: "/api/v1/Request/count"}},
		Fields: []Field{
			{Key: "pending", Label: "Pending", Format: FNumber, Default: true, From: from, Path: "pending"},
			{Key: "approved", Label: "Approved", Format: FNumber, Default: true, From: from, Path: "approved"},
			{Key: "available", Label: "Available", Format: FNumber, Default: true, From: from, Path: "available"},
		},
		Guide: Guide{
			Needs: "Ombi's address and its API key.",
			Steps: []string{"In Ombi open Settings → Ombi → Ombi Configuration and copy the API key.",
				"Ombi has one key and no read-only keys: Rackward only ever sends GET with it."},
			ReadOnly: "Rackward sends only GET requests to Ombi (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401: the key is wrong or was regenerated.",
				"Not a JSON answer: the address points at another app or a login page in front of it."},
		},
	})
}
