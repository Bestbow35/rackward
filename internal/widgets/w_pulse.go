// Widget "pulse", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/pulse/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "context"

func init() {
	active := func(m map[string]any) bool { s := str(m, "status"); return s == "online" || s == "running" }
	kind := func(typ string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			if c.In("version") == "2" {
				key := map[string]string{"node": "nodes", "vm": "vms", "container": "containers"}[typ]
				return get(d, "summary", key), nil
			}
			rs, _ := get(d, "resources", "resources").([]any)
			total, ok := num(get(d, "resources", "stats.byType."+typ))
			if !ok {
				total = countWhere(rs, func(m map[string]any) bool { return str(m, "type") == typ })
			}
			if rs == nil {
				return total, nil
			}
			return ofTotal(countWhere(rs, func(m map[string]any) bool { return str(m, "type") == typ && active(m) }), total), nil
		}
	}
	from := []string{"resources", "summary"}
	register(&Def{
		Slug: "pulse", Name: "Pulse", Apps: []string{"pulse"}, Upstream: up("pulse"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-API-Token"},
		Inputs: []Input{keyInput("API token", "Settings → Security → API tokens."), versionInput("1", "1", "2")},
		Adapter: AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
			if conf.In("version") == "2" {
				v, err := c.GetJSON(ctx, "/api/state/summary", nil)
				return Docs{"summary": v}, err
			}
			v, err := c.GetJSON(ctx, "/api/resources", nil)
			return Docs{"resources": v}, err
		}),
		Fields: []Field{
			{Key: "nodes", Label: "Nodes", Format: FText, Default: true, From: from, Value: kind("node")},
			{Key: "vms", Label: "VMs", Format: FText, Default: true, From: from, Value: kind("vm")},
			{Key: "lxcs", Label: "LXCs", Format: FText, Default: true, From: from, Value: kind("container")},
		},
		Guide: Guide{
			Needs:    "Pulse's address (port 7655) and an API token.",
			Steps:    []string{"In Pulse open Settings → Security, create an API token, and copy it.", "Pick API version 2 for Pulse 5 and newer."},
			ReadOnly: "Rackward sends only GET requests to Pulse.",
			Failures: []string{"HTTP 401: the token is wrong.", "HTTP 404: the API version doesn't match the release."},
		},
	})
}
