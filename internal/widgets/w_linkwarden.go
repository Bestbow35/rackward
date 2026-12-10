// Widget "linkwarden", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/linkwarden/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	coll := func(d Docs) ([]any, error) {
		v := d["collections"]
		if m, ok := v.(map[string]any); ok {
			v = m["response"]
		}
		a, ok := v.([]any)
		if !ok {
			return nil, errorText("collections: not a list")
		}
		return a, nil
	}
	register(&Def{
		Slug: "linkwarden", Name: "Linkwarden", Apps: []string{"linkwarden"}, Upstream: up("linkwarden"),
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("Access token", "Settings → Access tokens.")},
		Endpoints: []Endpoint{{Name: "collections", Path: "/api/v1/collections"}, {Name: "tags", Path: "/api/v1/tags"}},
		Fields: []Field{
			{Key: "links", Label: "Links", Format: FNumber, Default: true, From: []string{"collections"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := coll(d)
				if err != nil {
					return nil, err
				}
				var n float64
				for _, m := range objs(a) {
					f, _ := num(get(Docs{"c": m}, "c", "_count.links"))
					n += f
				}
				return n, nil
			}},
			{Key: "collections", Label: "Collections", Format: FNumber, Default: true, From: []string{"collections"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := coll(d)
				if err != nil {
					return nil, err
				}
				return float64(len(a)), nil
			}},
			{Key: "tags", Label: "Tags", Format: FNumber, Default: true, From: []string{"tags"}, Value: func(d Docs, _ *Conf) (any, error) {
				v := d["tags"]
				if m, ok := v.(map[string]any); ok {
					if r, ok := m["response"]; ok {
						v = r
					} else {
						v = get(Docs{"t": m}, "t", "data.tags")
					}
				}
				a, ok := v.([]any)
				if !ok {
					return nil, errorText("tags: not a list")
				}
				return float64(len(a)), nil
			}},
		},
		Guide: simpleGuide("Linkwarden", "Linkwarden's address and an access token.",
			[]string{"In Linkwarden open Settings → Access tokens → New token, and copy it."}),
	})
}
