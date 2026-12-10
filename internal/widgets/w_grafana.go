// Widget "grafana", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/grafana/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "context"

func init() {
	stats := []string{"stats"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		docs := Docs{}
		for _, n := range need {
			switch n {
			case "stats":
				v, err := c.GetJSON(ctx, "/api/admin/stats", nil)
				if err != nil {
					return nil, err
				}
				docs["stats"] = v
			case "alerts":
				if conf.In("version") == "2" {
					src := defaultStr(conf.In("alerts"), "grafana")
					v, err := c.GetJSON(ctx, "/api/alertmanager/"+src+"/api/v2/alerts", nil)
					if err != nil {
						return nil, err
					}
					a, _ := v.([]any)
					docs["alerts"] = float64(len(a))
					continue
				}
				// Version 1: the legacy alerts, else Grafana's own alertmanager.
				v, err := c.GetJSON(ctx, "/api/alerts", nil)
				if a, ok := v.([]any); err == nil && ok && len(a) > 0 {
					docs["alerts"] = countWhere(a, func(m map[string]any) bool { return str(m, "state") == "alerting" })
					continue
				}
				v2, err2 := c.GetJSON(ctx, "/api/alertmanager/grafana/api/v2/alerts", nil)
				if err2 != nil {
					if err != nil {
						return nil, err
					}
					return nil, err2
				}
				a, _ := v2.([]any)
				docs["alerts"] = float64(len(a))
			}
		}
		return docs, nil
	})
	register(&Def{
		Slug: "grafana", Name: "Grafana", Apps: []string{"grafana"}, Upstream: up("grafana"),
		Auth: Auth{Kind: AuthBasic},
		Inputs: []Input{required(userInput), required(passInput), versionInput("2", "1", "2"),
			{Name: "alerts", Label: "Alerts from (version 2)", Type: "select", Options: []string{"grafana", "alertmanager"}, Default: "grafana"}},
		Adapter: adapter,
		Fields: []Field{
			{Key: "dashboards", Label: "Dashboards", Format: FNumber, Default: true, From: stats, Path: "dashboards"},
			{Key: "datasources", Label: "Data sources", Format: FNumber, Default: true, From: stats, Path: "datasources"},
			{Key: "totalalerts", Label: "Alert rules", Format: FNumber, Default: true, From: stats, Path: "alerts"},
			{Key: "alertstriggered", Label: "Firing", Format: FNumber, Default: true, From: []string{"alerts"}, Value: func(d Docs, _ *Conf) (any, error) { return d["alerts"], nil }},
		},
		Guide: Guide{
			Needs: "Grafana's address and a user's name and password. /api/admin/stats needs a Grafana server admin.",
			Steps: []string{"Grafana's stats are only for server admins; use an admin account, or leave Dashboards, Data sources and Alert rules unticked and use a Viewer for Firing.",
				"Pick API version 1 only for Grafana before 9 (legacy alerting)."},
			ReadOnly: "Rackward sends only GET requests to Grafana (httpx refuses the rest before it leaves).",
			Failures: []string{"HTTP 403 on stats: the user isn't a server admin.", "HTTP 401: wrong username or password."},
		},
	})
}
