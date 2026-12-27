// Widget "backrest", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/backrest/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "context"

func init() {
	from := []string{"summary"}
	plans := func(d Docs) ([]map[string]any, error) {
		a, err := list(d, "summary", "planSummaries")
		if err != nil {
			return nil, errorText("Backrest sent no plans")
		}
		return objs(a), nil
	}
	sum := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			ps, err := plans(d)
			if err != nil {
				return nil, err
			}
			var s float64
			for _, p := range ps {
				f, _ := num(p[key])
				s += f
			}
			return s, nil
		}
	}
	latest := func(status string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			ps, err := plans(d)
			if err != nil {
				return nil, err
			}
			var n float64
			for _, p := range ps {
				st, _ := get(Docs{"p": p}, "p", "recentBackups.status").([]any)
				if len(st) > 0 && st[0] == status {
					n++
				}
			}
			return n, nil
		}
	}
	register(&Def{
		Slug: "backrest", Name: "Backrest", Apps: []string{"backrest"},
		Upstream:  up("backrest", "widget.js", "proxy.js", "component.jsx"),
		Auth:      Auth{Kind: AuthBasic, Optional: true},
		Inputs:    []Input{userInput, passInput},
		Borrow:    []Borrow{{From: "source", Kind: "backrest", Inputs: map[string]string{"username": "username", "password": "password"}}},
		AllowBody: []string{"POST /v1.Backrest/GetSummaryDashboard {}"},
		Adapter: AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
			b, _, err := c.Do(ctx, "POST", "/v1.Backrest/GetSummaryDashboard", []byte("{}"), nil, false)
			if err != nil {
				return nil, err
			}
			v, err := decode(b, "/v1.Backrest/GetSummaryDashboard")
			return Docs{"summary": v}, err
		}),
		Fields: []Field{
			{Key: "num_plans", Label: "Plans", Format: FNumber, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				ps, err := plans(d)
				return float64(len(ps)), err
			}},
			{Key: "num_success_latest", Label: "Last OK", Format: FNumber, Default: true, From: from, Value: latest("STATUS_SUCCESS")},
			{Key: "num_failure_latest", Label: "Last failed", Format: FNumber, Default: true, From: from, Value: latest("STATUS_ERROR")},
			{Key: "num_success_30", Label: "OK (30 d)", Format: FNumber, From: from, Value: sum("backupsSuccessLast30days")},
			{Key: "num_failure_30", Label: "Failed (30 d)", Format: FNumber, Default: true, From: from, Value: sum("backupsFailed30days")},
			{Key: "bytes_added_30", Label: "Added (30 d)", Format: FBytes, Default: true, From: from, Value: sum("bytesAddedLast30days")},
		},
		Guide: Guide{
			Needs:    "Backrest's address (port 9898), and a user if Backrest has authentication on.",
			Steps:    []string{"Use one of Backrest's users (Settings → Users); with authentication off, leave both empty."},
			ReadOnly: "Rackward sends one request, GetSummaryDashboard with an empty body: Backrest's API is Connect RPC, which reads with POST. Any other call (backup, prune, restore) is refused before it leaves.",
			Failures: []string{"HTTP 401: authentication is on and the user is wrong.", "\"Backrest sent no plans\": Backrest has no plans yet."},
		},
	})
}
