// Widget "gatus", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/gatus/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "math"

func init() {
	from := []string{"status"}
	last := func(m map[string]any) map[string]any {
		rs, _ := m["results"].([]any)
		if len(rs) == 0 {
			return nil
		}
		r, _ := rs[len(rs)-1].(map[string]any)
		return r
	}
	register(&Def{
		Slug: "gatus", Name: "Gatus", Apps: []string{"gatus"}, Upstream: up("gatus"),
		Endpoints: []Endpoint{{Name: "status", Path: "/api/v1/endpoints/statuses"}},
		Fields: []Field{
			{Key: "up", Label: "Up", Format: FNumber, Default: true, From: from, Value: count("status", "", func(m map[string]any) bool {
				r := last(m)
				return r != nil && r["success"] == true
			})},
			{Key: "down", Label: "Down", Format: FNumber, Default: true, From: from, Value: count("status", "", func(m map[string]any) bool {
				r := last(m)
				return r == nil || r["success"] != true
			})},
			{Key: "uptime", Label: "Uptime", Format: FPercent, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := list(d, "status", "")
				if err != nil {
					return nil, err
				}
				var ok, all float64
				for _, m := range objs(a) {
					rs, _ := m["results"].([]any)
					for _, r := range objs(rs) {
						all++
						if r["success"] == true {
							ok++
						}
					}
				}
				return math.Round(pct(ok, all)*10) / 10, nil
			}},
		},
		Guide: Guide{
			Needs:    "Gatus's address. Its status API is public, like its status page.",
			Steps:    []string{"Nothing to set up: Rackward reads /api/v1/endpoints/statuses."},
			ReadOnly: "Rackward sends only GET requests to Gatus.",
			Failures: []string{"Not a JSON answer: the address isn't Gatus, or a login sits in front of it.",
				"Uptime is over the results Gatus keeps (its last 20 checks per endpoint by default)."},
		},
	})
}
