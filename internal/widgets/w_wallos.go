// Widget "wallos", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/wallos/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"fmt"
)

func init() {
	cost := func(offset int) string {
		m := monthStart(offset)
		return fmt.Sprintf("/api/subscriptions/get_monthly_cost.php?month=%d&year=%d", int(m.Month()), m.Year())
	}
	paths := map[string]func() string{
		"subs":     func() string { return "/api/subscriptions/get_subscriptions.php?state=0&sort=next_payment" },
		"costPrev": func() string { return cost(-1) },
		"costThis": func() string { return cost(0) },
		"costNext": func() string { return cost(1) },
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		docs := Docs{}
		for _, n := range need {
			v, err := c.GetJSON(ctx, paths[n](), nil)
			if err != nil {
				return nil, redact(err, conf.In("key"))
			}
			if m, ok := v.(map[string]any); ok && m["success"] == false {
				return nil, errorText(n + ": " + toString(m["title"]))
			}
			docs[n] = v
		}
		return docs, nil
	})
	register(&Def{
		Slug: "wallos", Name: "Wallos", Apps: []string{"wallos"}, Upstream: up("wallos"),
		Auth:    Auth{Kind: AuthQuery, Name: "api_key"},
		Inputs:  []Input{keyInput("API key", "Profile → API key.")},
		Adapter: adapter,
		Fields: []Field{
			{Key: "activeSubscriptions", Label: "Active", Format: FNumber, Default: true, From: []string{"subs"}, Value: lenOf("subs", "subscriptions")},
			{Key: "nextRenewingSubscription", Label: "Renews next", Format: FText, Default: true, From: []string{"subs"}, Value: text("subs", "subscriptions.0.name")},
			{Key: "previousMonthlyCost", Label: "Last month", Format: FText, From: []string{"costPrev"}, Value: text("costPrev", "localized_monthly_cost")},
			{Key: "thisMonthlyCost", Label: "This month", Format: FText, Default: true, From: []string{"costThis"}, Value: text("costThis", "localized_monthly_cost")},
			{Key: "nextMonthlyCost", Label: "Next month", Format: FText, Default: true, From: []string{"costNext"}, Value: text("costNext", "localized_monthly_cost")},
		},
		Guide: simpleGuide("Wallos", "Wallos's address and your API key.",
			[]string{"In Wallos open Profile, and copy the API key.",
				"Wallos's API only has reads; Rackward sends the key as Wallos expects, in the address, and hides it from errors."}),
	})
}
