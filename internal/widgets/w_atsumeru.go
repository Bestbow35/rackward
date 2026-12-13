// Widget "atsumeru", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/atsumeru/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"info"}
	register(&Def{
		Slug: "atsumeru", Name: "Atsumeru", Apps: []string{"atsumeru"}, Upstream: up("atsumeru"),
		Auth:      Auth{Kind: AuthBasic},
		Inputs:    []Input{userInput, passInput},
		Endpoints: []Endpoint{{Name: "info", Path: "/api/server/info"}},
		Fields: []Field{
			{Key: "series", Label: "Series", Format: FNumber, Default: true, From: from, Path: "stats.total_series"},
			{Key: "archives", Label: "Archives", Format: FNumber, Default: true, From: from, Path: "stats.total_archives"},
			{Key: "chapters", Label: "Chapters", Format: FNumber, Default: true, From: from, Path: "stats.total_chapters"},
			{Key: "categories", Label: "Categories", Format: FNumber, Default: true, From: from, Path: "stats.total_categories"},
		},
		Guide: Guide{
			Needs:    "Atsumeru's address, and a username and password if the server asks for one.",
			Steps:    []string{"Use an Atsumeru user that can read the library; an admin isn't needed."},
			ReadOnly: "Rackward sends only GET requests to Atsumeru (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401: the username or password is wrong.",
				"Not a JSON answer: the address points at another app or a login page in front of it."},
		},
	})
}
