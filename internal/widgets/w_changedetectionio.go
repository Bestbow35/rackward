// Widget "changedetectionio", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/changedetectionio/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"watches"}
	register(&Def{
		Slug: "changedetectionio", Name: "changedetection.io", Apps: []string{"changedetection"}, Upstream: up("changedetectionio"),
		Auth:      apiKeyHeader,
		Inputs:    []Input{keyInput("API key", "Settings → API.")},
		Endpoints: []Endpoint{{Name: "watches", Path: "/api/v1/watch"}},
		Fields: []Field{
			{Key: "diffsDetected", Label: "Changes", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				m, ok := d["watches"].(map[string]any)
				if !ok {
					return nil, errorText("watch: not a list of watches")
				}
				n := 0.0
				for _, w := range m {
					o, _ := w.(map[string]any)
					if f, _ := num(o["last_changed"]); f > 0 && !truthy(o["viewed"]) {
						n++
					}
				}
				return n, nil
			}},
			{Key: "totalObserved", Label: "Watched", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				m, ok := d["watches"].(map[string]any)
				if !ok {
					return nil, errorText("watch: not a list of watches")
				}
				return float64(len(m)), nil
			}},
		},
		Guide: simpleGuide("changedetection.io", "changedetection.io's address and its API key.",
			[]string{"In changedetection.io open Settings → API and copy the key.",
				"The key can change watches too; Rackward only reads the watch list with GET."}),
	})
}
