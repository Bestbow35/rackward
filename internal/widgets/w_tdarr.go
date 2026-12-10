// Widget "tdarr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/tdarr/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine.

package widgets

// tdarrStats is the one request: read the statistics document. cruddb also
// writes, so httpx allows this exact body only.
const tdarrStats = `{"data":{"collection":"StatisticsJSONDB","mode":"getById","docID":"statistics"}}`

func init() {
	from := []string{"stats"}
	table := func(d Docs, n string) float64 {
		if f, ok := num(get(d, "stats", "table"+n+"ViewableCount")); ok && f != 0 {
			return f
		}
		f, _ := num(get(d, "stats", "table"+n+"Count"))
		return f
	}
	sum := func(a, b string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) { return table(d, a) + table(d, b), nil }
	}
	register(&Def{
		Slug: "tdarr", Name: "Tdarr", Apps: []string{"tdarr"}, Upstream: up("tdarr", "widget.js", "proxy.js", "component.jsx"),
		Auth:      Auth{Kind: AuthHeader, Name: "x-api-key", Optional: true},
		Inputs:    []Input{{Name: "key", Label: "API key", Type: "password", Secret: true, Help: "Only when Tdarr's authentication is on."}},
		Endpoints: []Endpoint{{Name: "stats", Path: "/api/v2/cruddb", Method: "POST", Body: tdarrStats}},
		AllowBody: []string{"POST /api/v2/cruddb " + tdarrStats},
		Fields: []Field{
			{Key: "queue", Label: "Queue", Format: FNumber, Default: true, From: from, Value: sum("1", "4")},
			{Key: "processed", Label: "Processed", Format: FNumber, Default: true, From: from, Value: sum("2", "5")},
			{Key: "errored", Label: "Errored", Format: FNumber, Default: true, From: from, Value: sum("3", "6")},
			{Key: "saved", Label: "Saved", Format: FBytes, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					f, err := getNum(d, "stats", "sizeDiff")
					return f * 1e9, err
				}},
		},
		Guide: Guide{
			Needs:    "Tdarr's server address (port 8265), and an API key if its authentication is on.",
			Steps:    []string{"With authentication on, make an API key in Tdarr's settings and type it here."},
			ReadOnly: "Rackward sends one request only: the statistics read, with a fixed body. Any other database call is refused before it leaves.",
			Failures: []string{"HTTP 401 or 403: authentication is on and the key is missing or wrong.",
				"Not a JSON answer: the address is a Tdarr node's, not the server's."},
		},
	})
}
