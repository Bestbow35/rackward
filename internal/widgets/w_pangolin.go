// Widget "pangolin", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/pangolin/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "context"

func init() {
	sitesFrom, resFrom := []string{"sites"}, []string{"resources"}
	sites := func(d Docs) []map[string]any { a, _ := get(d, "sites", "data.sites").([]any); return objs(a) }
	res := func(d Docs) []map[string]any { a, _ := get(d, "resources", "data.resources").([]any); return objs(a) }
	healthy := func(t map[string]any) bool { return str(t, "healthStatus") != "unhealthy" }
	traffic := func(in, out bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			var s float64
			for _, m := range sites(d) {
				if in {
					f, _ := num(m["megabytesIn"])
					s += f
				}
				if out {
					f, _ := num(m["megabytesOut"])
					s += f
				}
			}
			return s * 1e6, nil
		}
	}
	register(&Def{
		Slug: "pangolin", Name: "Pangolin", Apps: []string{"pangolin"}, Upstream: up("pangolin"),
		Auth: Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("API key", "Organization → API Keys: a key with only the List Sites and List Resources permissions."),
			required(Input{Name: "org", Label: "Organization ID", Type: "text"})},
		Adapter: allowed(func(ctx context.Context, c *Client, _ *Conf, doc string) (any, error) {
			return c.GetJSON(ctx, map[string]string{"sites": "/v1/org/{org}/sites", "resources": "/v1/org/{org}/resources?pageSize=200"}[doc], nil)
		}, map[string]string{"sites": "List Sites", "resources": "List Resources"}),
		Fields: []Field{
			{Key: "sites", Label: "Sites online", Format: FText, Default: true, From: sitesFrom, Value: func(d Docs, _ *Conf) (any, error) {
				ss := sites(d)
				var on float64
				for _, m := range ss {
					if truthy(m["online"]) || str(m, "type") == "local" { // a local site is the server itself
						on++
					}
				}
				return ofTotal(on, float64(len(ss))), nil
			}},
			{Key: "resources", Label: "Resources healthy", Format: FText, Default: true, From: resFrom, Value: func(d Docs, _ *Conf) (any, error) {
				rs := res(d)
				var ok float64
				for _, r := range rs {
					ts, _ := r["targets"].([]any)
					if len(ts) == 0 || countWhere(ts, healthy) > 0 {
						ok++
					}
				}
				return ofTotal(ok, float64(len(rs))), nil
			}},
			{Key: "targets", Label: "Targets healthy", Format: FText, Default: true, From: resFrom, Value: func(d Docs, _ *Conf) (any, error) {
				var ok, all float64
				for _, r := range res(d) {
					ts, _ := r["targets"].([]any)
					all += float64(len(ts))
					ok += countWhere(ts, healthy)
				}
				return ofTotal(ok, all), nil
			}},
			{Key: "traffic", Label: "Traffic", Format: FBytes, Default: true, From: sitesFrom, Value: traffic(true, true)},
			{Key: "in", Label: "In", Format: FBytes, From: sitesFrom, Value: traffic(true, false)},
			{Key: "out", Label: "Out", Format: FBytes, From: sitesFrom, Value: traffic(false, true)},
		},
		Borrow: []Borrow{{From: "source", Kind: "pangolin", Inputs: map[string]string{"key": "api_key", "org": "org"}}},
		Guide: Guide{
			Needs: "Pangolin's integration API address (port 3003 by default, or api.<your domain>), an API key and the organization ID.",
			Steps: []string{"Turn on the integration API (flags.enable_integration_api) if it's off.",
				"Organization → API Keys → Generate: tick only List Sites and List Resources, and copy the key."},
			ReadOnly: "The key can only list; Rackward sends only GET requests.",
			Failures: []string{"HTTP 401 or 403: the key is wrong or lacks a List permission.", "HTTP 404: wrong organization ID, or the integration API is off."},
		},
	})
}
