// Widget "miniflux", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/miniflux/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"counters"}
	sum := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			m, ok := get(d, "counters", key).(map[string]any)
			if !ok {
				return 0.0, nil
			}
			var n float64
			for _, v := range m {
				f, _ := num(v)
				n += f
			}
			return n, nil
		}
	}
	register(&Def{
		Slug: "miniflux", Name: "Miniflux", Apps: []string{"miniflux"}, Upstream: up("miniflux"),
		Auth:      Auth{Kind: AuthHeader, Name: "X-Auth-Token"},
		Inputs:    []Input{keyInput("API key", "Settings → API keys.")},
		Endpoints: []Endpoint{{Name: "counters", Path: "/v1/feeds/counters"}},
		Fields: []Field{
			{Key: "unread", Label: "Unread", Format: FNumber, Default: true, From: from, Value: sum("unreads")},
			{Key: "read", Label: "Read", Format: FNumber, Default: true, From: from, Value: sum("reads")},
		},
		Guide: simpleGuide("Miniflux", "Miniflux's address and an API key.",
			[]string{"In Miniflux open Settings → API keys → Create a new API key, and copy it."}),
	})
}
