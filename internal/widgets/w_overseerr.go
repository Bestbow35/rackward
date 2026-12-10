// Widget "overseerr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/overseerr/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine.

package widgets

func init() {
	from := []string{"request/count"}
	register(&Def{
		Slug: "overseerr", Name: "Overseerr", Apps: []string{"overseerr"}, Upstream: up("overseerr"),
		Auth:      Auth{Kind: AuthHeader, Name: "X-Api-Key"},
		Inputs:    []Input{keyInput("API key", "Settings → General → API Key.")},
		Endpoints: []Endpoint{{Name: "request/count", Path: "/api/v1/request/count"}},
		Fields: []Field{
			{Key: "pending", Label: "Pending", Format: FNumber, Default: true, From: from, Path: "pending"},
			{Key: "processing", Label: "Processing", Format: FNumber, Default: true, From: from, Path: "processing"},
			{Key: "approved", Label: "Approved", Format: FNumber, Default: true, From: from, Path: "approved"},
			{Key: "available", Label: "Available", Format: FNumber, Default: true, From: from, Path: "available"},
		},
		Borrow: []Borrow{{From: "media", Kind: "seerr", Inputs: map[string]string{"key": "api_key"}}},
		Guide: mediaGuide("Overseerr", []string{"In Overseerr open Settings → General and copy the API Key.",
			"Overseerr has one key with full access: Rackward only ever sends GET with it."}),
	})
}
