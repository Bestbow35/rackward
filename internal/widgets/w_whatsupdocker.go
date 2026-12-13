// Widget "whatsupdocker", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/whatsupdocker/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"containers"}
	register(&Def{
		Slug: "whatsupdocker", Name: "What's up Docker", Apps: []string{"whats-up-docker"}, Upstream: up("whatsupdocker"),
		Auth:      Auth{Kind: AuthBasic, Optional: true},
		Inputs:    []Input{userInput, passInput},
		Endpoints: []Endpoint{{Name: "containers", Path: "/api/containers"}},
		Fields: []Field{
			{Key: "monitoring", Label: "Watched", Format: FNumber, Default: true, From: from, Value: count("containers", "", nil)},
			{Key: "updates", Label: "Updates", Format: FNumber, Default: true, From: from,
				Value: count("containers", "", func(m map[string]any) bool { return m["updateAvailable"] == true })},
		},
		Guide: Guide{
			Needs:    "What's up Docker's address (port 3000), and a user if basic auth is on.",
			Steps:    []string{"With WUD_AUTH_BASIC_* set, enter one of those users; otherwise nothing."},
			ReadOnly: "Rackward sends only GET /api/containers; it never triggers an update.",
			Failures: []string{"HTTP 401: basic auth is on and the user is wrong."},
		},
	})
}
