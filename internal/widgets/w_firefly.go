// Widget "firefly", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/firefly/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, _ *Conf, need []string) (Docs, error) {
		start := monthStart(0)
		end := monthStart(1).AddDate(0, 0, -1)
		q := fmt.Sprintf("?start=%s&end=%s", start.Format("2006-01-02"), end.Format("2006-01-02"))
		docs := Docs{}
		for _, n := range need {
			p := map[string]string{"summary": "/api/v1/summary/basic", "budgets": "/api/v1/available-budgets"}[n]
			v, err := c.GetJSON(ctx, p+q, nil)
			if err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
	register(&Def{
		Slug: "firefly", Name: "Firefly III", Apps: []string{"firefly"}, Upstream: up("firefly"),
		Auth:    Auth{Kind: AuthBearer},
		Inputs:  []Input{keyInput("Personal access token", "Options → Profile → OAuth → Personal access tokens.")},
		Adapter: adapter,
		Fields: []Field{
			{Key: "networth", Label: "Net worth", Format: FText, Default: true, From: []string{"summary"}, Value: func(d Docs, _ *Conf) (any, error) {
				m, ok := d["summary"].(map[string]any)
				if !ok {
					return nil, errorText("summary: not an object")
				}
				var keys []string
				for k := range m {
					if strings.Contains(k, "net-worth-in") {
						keys = append(keys, k)
					}
				}
				if len(keys) == 0 {
					return nil, errorText("summary: no net worth")
				}
				sort.Strings(keys)
				return text("s", "value_parsed")(Docs{"s": m[keys[0]]}, nil)
			}},
			{Key: "budget", Label: "Budget", Format: FText, Default: true, From: []string{"budgets"}, Value: func(d Docs, _ *Conf) (any, error) {
				if toString(get(d, "budgets", "data.0.type")) != "available_budgets" {
					return nil, nil
				}
				amount, _ := num(get(d, "budgets", "data.0.attributes.amount"))
				spent, _ := num(get(d, "budgets", "data.0.attributes.spent_in_budgets.0.sum"))
				cur := toString(get(d, "budgets", "data.0.attributes.currency_symbol"))
				return fmt.Sprintf("%s %.2f / %s %.2f", cur, -spent, cur, amount), nil
			}},
		},
		Guide: simpleGuide("Firefly III", "Firefly III's address and a personal access token.",
			[]string{"In Firefly III open Options → Profile → OAuth → Create new token, and copy it.",
				"Firefly III tokens can't be limited to reads; Rackward only sends GET requests with it."},
			"Budget shows spent / available for this month, when an available budget is set."),
	})
}
