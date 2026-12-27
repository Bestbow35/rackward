// Widget "alertmanager" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"strings"
)

func init() {
	// kube-prometheus and others send an alert that always fires, to show that alerting works. It carries severity "none".
	firing := func(m map[string]any) bool {
		d := Docs{"a": m}
		return get(d, "a", "status.state") == "active" && get(d, "a", "labels.severity") != "none"
	}
	from := []string{"alerts"}
	register(&Def{
		Slug: "alertmanager", Name: "Alertmanager", Own: true, Apps: []string{"alertmanager"}, Upstream: "Rackward",
		Auth:      Auth{Kind: AuthBasic, Optional: true},
		Inputs:    []Input{userInput, passInput},
		Endpoints: []Endpoint{{Name: "alerts", Path: "/api/v2/alerts"}, {Name: "silences", Path: "/api/v2/silences"}},
		Fields: []Field{
			{Key: "firing", Label: "Firing", Format: FNumber, Default: true, From: from, Value: countOf("alerts", "", firing)},
			{Key: "critical", Label: "Critical", Format: FNumber, Default: true, From: from, Value: countOf("alerts", "", func(m map[string]any) bool {
				return firing(m) && get(Docs{"a": m}, "a", "labels.severity") == "critical"
			})},
			{Key: "suppressed", Label: "Silenced", Format: FNumber, Default: true, From: from,
				Value: countOf("alerts", "", func(m map[string]any) bool { return get(Docs{"a": m}, "a", "status.state") == "suppressed" })},
			{Key: "silences", Label: "Silences", Format: FNumber, From: []string{"silences"},
				Value: countOf("silences", "", func(m map[string]any) bool { return get(Docs{"a": m}, "a", "status.state") == "active" })},
			{Key: "list", Label: "Alerts", Format: FList, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := listOrNone(d, "alerts", "")
				var out []Item
				for _, m := range objs(a) {
					if !firing(m) {
						continue
					}
					l, _ := m["labels"].(map[string]any)
					var sub []string
					for _, k := range []string{"severity", "instance"} {
						if s := str(l, k); s != "" {
							sub = append(sub, s)
						}
					}
					out = append(out, Item{Title: str(l, "alertname"), Sub: strings.Join(sub, " · "), Date: str(m, "startsAt")})
				}
				return out, err
			}},
		},
		Guide: Guide{
			Needs:    "Alertmanager's address (port 9093). It has no login of its own; a user name and password only when a proxy in front asks for them.",
			Steps:    []string{"Enter the address. With --web.route-prefix, put that prefix behind it."},
			ReadOnly: "Rackward sends only GET /api/v2/alerts and /api/v2/silences. It never makes or ends a silence.",
			Failures: []string{"One fewer than Alertmanager shows: an alert with severity none (Watchdog) always fires and isn't counted.",
				"HTTP 404: the route prefix is missing in the address."},
		},
	})
}
