// Widget "prometheus", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/prometheus/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"targets"}
	health := func(h string) func(Docs, *Conf) (any, error) {
		return count("targets", "data.activeTargets", func(m map[string]any) bool { return str(m, "health") == h })
	}
	register(&Def{
		Slug: "prometheus", Name: "Prometheus", Apps: []string{"prometheus"}, Upstream: up("prometheus"),
		Auth:      Auth{Kind: AuthBasic, Optional: true},
		Inputs:    []Input{userInput, passInput},
		Endpoints: []Endpoint{{Name: "targets", Path: "/api/v1/targets?state=active"}},
		Fields: []Field{
			{Key: "targets_up", Label: "Up", Format: FNumber, Default: true, From: from, Value: health("up")},
			{Key: "targets_down", Label: "Down", Format: FNumber, Default: true, From: from, Value: health("down")},
			{Key: "targets_total", Label: "Targets", Format: FNumber, Default: true, From: from, Value: lenOf("targets", "data.activeTargets")},
		},
		Guide: Guide{
			Needs:    "Prometheus's address (port 9090), and a username and password if it has basic auth.",
			Steps:    []string{"Nothing to set up on a plain Prometheus; with web.config.file basic auth, enter a user from it."},
			ReadOnly: "Rackward sends only GET /api/v1/targets; the admin API (delete series, snapshots) is never called.",
			Failures: []string{"HTTP 401: basic auth is on and the user or password is wrong."},
		},
	})
}
