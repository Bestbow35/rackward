// Widget "readarr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/readarr/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine, the key sent as a header rather than in the URL.

package widgets

func init() {
	register(&Def{
		Slug: "readarr", Name: "Readarr", Apps: []string{"readarr"}, Upstream: up("readarr"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-Api-Key"},
		Inputs: []Input{keyInput("API key", "Settings → General → Security.")},
		Endpoints: []Endpoint{
			{Name: "wanted/missing", Path: "/api/v1/wanted/missing?pageSize=1"},
			{Name: "queue/status", Path: "/api/v1/queue/status"},
			{Name: "book", Path: "/api/v1/book"},
		},
		Fields: []Field{
			{Key: "wanted", Label: "Wanted", Format: FNumber, Default: true, From: []string{"wanted/missing"}, Path: "totalRecords"},
			{Key: "queued", Label: "Queued", Format: FNumber, Default: true, From: []string{"queue/status"}, Path: "totalCount"},
			{Key: "books", Label: "Books", Format: FNumber, Default: true, From: []string{"book"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "book", "")
					if err != nil {
						return nil, err
					}
					return countWhere(a, func(m map[string]any) bool {
						n, _ := num(get(Docs{"b": m}, "b", "statistics.bookFileCount"))
						return n > 0
					}), nil
				}},
		},
		Guide: mediaGuide("Readarr", arrKeySteps),
	})
}
