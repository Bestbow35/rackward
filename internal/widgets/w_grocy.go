// Widget "grocy" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"time"
)

func init() {
	stock := []string{"stock"}
	products := func(key, label string, def bool) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: def, From: stock, Value: countOf("stock", key+"_products", nil)}
	}
	register(&Def{
		Slug: "grocy", Name: "Grocy", Own: true, Apps: []string{"grocy"}, Upstream: "Rackward",
		Auth:      Auth{Kind: AuthHeader, Name: "GROCY-API-KEY"},
		Inputs:    []Input{keyInput("API key", "The wrench → Manage API keys.")},
		Endpoints: []Endpoint{{Name: "stock", Path: "/api/stock/volatile"}, {Name: "chores", Path: "/api/chores"}},
		Fields: []Field{
			products("due", "Due soon", true), products("expired", "Expired", true), products("missing", "Missing", true), products("overdue", "Overdue", false),
			{Key: "chores", Label: "Chores due", Format: FNumber, From: []string{"chores"}, Value: countOf("chores", "", func(m map[string]any) bool {
				next := str(m, "next_estimated_execution_time") // "2026-12-30 23:59:59", in Grocy's own time zone
				return len(next) >= 10 && next[:10] <= nowFunc().Format(time.DateOnly)
			})},
		},
		Guide: simpleGuide("Grocy", "Grocy's address and an API key.",
			[]string{"In Grocy open the wrench (top right) → Manage API keys → Add.",
				"A Grocy key can do what its user can: make a user with few permissions and create the key as that user."},
			"HTTP 400 for Chores due: chores are switched off in Grocy. Leave that figure out."),
	})
}
