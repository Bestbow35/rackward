// Widget "mylar", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/mylar/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	register(&Def{
		Slug: "mylar", Name: "Mylar3", Apps: []string{"mylar"}, Upstream: up("mylar"),
		Auth:   Auth{Kind: AuthQuery, Name: "apikey"},
		Inputs: []Input{keyInput("API key", "Settings → Web Interface → API.")},
		Endpoints: []Endpoint{
			{Name: "series", Path: "/api?cmd=seriesjsonListing"},
			{Name: "issues", Path: "/api?cmd=getIndex"},
			{Name: "wanted", Path: "/api?cmd=getWanted"},
		},
		Fields: []Field{
			{Key: "series", Label: "Series", Format: FNumber, Default: true, From: []string{"series"}, Value: lenOf("series", "data")},
			{Key: "issues", Label: "Issues", Format: FNumber, Default: true, From: []string{"issues"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "issues", "data")
					if err != nil {
						return nil, err
					}
					return sumOf(a, "totalIssues"), nil
				}},
			{Key: "wanted", Label: "Wanted", Format: FNumber, Default: true, From: []string{"wanted"}, Value: lenOf("wanted", "issues")},
		},
		Guide: Guide{
			Needs: "Mylar3's address and its API key.",
			Steps: []string{"In Mylar3 open Settings → Web Interface, tick *Enable API* and generate the API key.",
				"Use the full API key, not the download key: Rackward only reads with it."},
			ReadOnly: "Rackward sends only GET requests to Mylar3, and only its list commands (httpx refuses anything else before it leaves).",
			Failures: []string{"Not a JSON answer or \"API not enabled\": tick *Enable API* and save.",
				"An error about the key: it was regenerated; copy it again."},
		},
	})
}
