// Widget "healthchecks", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/healthchecks/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	checks := []string{"checks"}
	one := []string{"check"}
	status := func(want string) func(Docs, *Conf) (any, error) {
		return count("checks", "checks", func(m map[string]any) bool { return str(m, "status") == want })
	}
	register(&Def{
		Slug: "healthchecks", Name: "Healthchecks", Apps: []string{"healthchecks"}, Upstream: up("healthchecks"),
		Auth: Auth{Kind: AuthHeader, Name: "X-API-Key"},
		Inputs: []Input{keyInput("Read-only API key", "Project Settings → API Access → Create read-only API key."),
			{Name: "uuid", Label: "Check UUID", Type: "text", Help: "Only for the Status and Last ping blocks: one check's UUID."}},
		Endpoints: []Endpoint{{Name: "checks", Path: "/api/v3/checks/"}, {Name: "check", Path: "/api/v3/checks/{uuid}", Needs: "uuid"}},
		Fields: []Field{
			{Key: "up", Label: "Up", Format: FNumber, Default: true, From: checks, Value: status("up")},
			{Key: "down", Label: "Down", Format: FNumber, Default: true, From: checks, Value: status("down")},
			{Key: "grace", Label: "Late", Format: FNumber, From: checks, Value: status("grace")},
			{Key: "status", Label: "Status", Format: FText, From: one, Value: func(d Docs, c *Conf) (any, error) {
				if c.In("uuid") == "" {
					return nil, errorText("set the check's UUID")
				}
				return capitalise(toString(get(d, "check", "status"))), nil
			}},
			{Key: "last_ping", Label: "Last ping", Format: FDate, From: one, Value: func(d Docs, c *Conf) (any, error) {
				if c.In("uuid") == "" {
					return nil, errorText("set the check's UUID")
				}
				return get(d, "check", "last_ping"), nil
			}},
		},
		Borrow: []Borrow{{From: "source", Kind: "healthchecks", Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs: "Healthchecks' address (https://healthchecks.io or your own) and a read-only API key.",
			Steps: []string{"Open the project → Settings → API Access → Create read-only API key, and copy it.",
				"For one check's status, also copy that check's UUID from its page."},
			ReadOnly: "A read-only key can only list checks; Rackward sends only GET requests.",
			Failures: []string{"HTTP 401: wrong key, or a key from another project.",
				"Status and Last ping need a UUID: leave them unticked to show the counts."},
		},
	})
}
