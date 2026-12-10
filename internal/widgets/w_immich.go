// Widget "immich", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/immich/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "context"

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		if conf.In("version") != "1" {
			v, err := c.GetJSON(ctx, "/api/server/statistics", nil)
			return Docs{"stats": v}, err
		}
		ver, err := c.GetJSON(ctx, "/api/server-info/version", nil)
		if err != nil {
			return nil, err
		}
		d := Docs{"v": ver}
		major, _ := num(get(d, "v", "major"))
		minor, _ := num(get(d, "v", "minor"))
		p := "/api/server-info/stats"
		if major > 1 || (major == 1 && minor > 84) {
			p = "/api/server-info/statistics"
		}
		v, err := c.GetJSON(ctx, p, nil)
		return Docs{"stats": v}, err
	})
	from := []string{"stats"}
	register(&Def{
		Slug: "immich", Name: "Immich", Apps: []string{"immich"}, Upstream: up("immich"),
		Auth: apiKeyHeader,
		Inputs: []Input{keyInput("API key", "An admin's key: Account settings → API keys, with the server.statistics permission."),
			{Name: "version", Label: "API version", Type: "select", Options: []string{"2", "1"}, Default: "2",
				Help: "2 for Immich 1.118 and later, 1 before."}},
		Adapter: adapter,
		Fields: []Field{
			{Key: "users", Label: "Users", Format: FNumber, Default: true, From: from, Value: lenOf("stats", "usageByUser")},
			{Key: "photos", Label: "Photos", Format: FNumber, Default: true, From: from, Path: "photos"},
			{Key: "videos", Label: "Videos", Format: FNumber, Default: true, From: from, Path: "videos"},
			{Key: "storage", Label: "Storage", Format: FBytes, Default: true, From: from, Path: "usage"},
		},
		Guide: simpleGuide("Immich", "Immich's address and an admin's API key (the statistics are admin only).",
			[]string{"Signed in as an admin, open Account settings → API keys → New API key.",
				"Give it only the server.statistics permission (Immich 1.135 and later let you pick), and copy it."},
			"HTTP 403: the key's user isn't an admin, or it lacks server.statistics."),
	})
}
