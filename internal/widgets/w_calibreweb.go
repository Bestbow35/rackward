// Widget "calibreweb", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/calibreweb/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"stats"}
	register(&Def{
		Slug: "calibreweb", Name: "Calibre-Web", Apps: []string{"calibre-web"}, Upstream: up("calibreweb"),
		Auth:      Auth{Kind: AuthBasic},
		Inputs:    []Input{userInput, passInput},
		Endpoints: []Endpoint{{Name: "stats", Path: "/opds/stats"}},
		Fields: []Field{
			{Key: "books", Label: "Books", Format: FNumber, Default: true, From: from, Path: "books"},
			{Key: "authors", Label: "Authors", Format: FNumber, Default: true, From: from, Path: "authors"},
			{Key: "categories", Label: "Categories", Format: FNumber, Default: true, From: from, Path: "categories"},
			{Key: "series", Label: "Series", Format: FNumber, Default: true, From: from, Path: "series"},
		},
		Guide: Guide{
			Needs: "Calibre-Web's address and a user's name and password (the OPDS feed uses them).",
			Steps: []string{"Admin → Edit Basic Configuration → Feature Configuration: tick *Enable OPDS feed* if it's off.",
				"Make a user without the Admin, Upload, Edit or Delete rights, and type its name and password here."},
			ReadOnly: "Rackward sends only GET requests to Calibre-Web's OPDS feed (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401: the username or password is wrong.",
				"HTTP 404 or not a JSON answer: the OPDS feed is off, or the address isn't Calibre-Web."},
		},
	})
}
