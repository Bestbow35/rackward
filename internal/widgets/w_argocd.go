// Widget "argocd", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/argocd/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "strings"

func init() {
	from := []string{"apps"}
	status := func(name string) func(Docs, *Conf) (any, error) {
		return count("apps", "items", func(m map[string]any) bool {
			d := Docs{"a": m}
			return strings.EqualFold(toString(get(d, "a", "status.sync.status")), name) ||
				strings.EqualFold(toString(get(d, "a", "status.health.status")), name)
		})
	}
	f := func(key, label, status_ string, def bool) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: def, From: from, Value: status(status_)}
	}
	register(&Def{
		Slug: "argocd", Name: "Argo CD", Apps: []string{"argo-cd"}, Upstream: up("argocd"),
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("API token", "A token of a read-only account (User Info → Generate New, or argocd account generate-token).")},
		Endpoints: []Endpoint{{Name: "apps", Path: "/api/v1/applications"}},
		Fields: []Field{
			{Key: "apps", Label: "Apps", Format: FNumber, Default: true, From: from, Value: count("apps", "items", nil)},
			f("synced", "Synced", "Synced", true),
			f("outOfSync", "Out of sync", "OutOfSync", true),
			f("healthy", "Healthy", "Healthy", true),
			f("progressing", "Progressing", "Progressing", false),
			f("degraded", "Degraded", "Degraded", false),
			f("suspended", "Suspended", "Suspended", false),
			f("missing", "Missing", "Missing", false),
			f("unknown", "Unknown", "Unknown", false),
		},
		Guide: simpleGuide("Argo CD", "Argo CD's address and an API token of an account that can only read applications.",
			[]string{"In argocd-cm add an account: accounts.rackward: apiKey.",
				"In argocd-rbac-cm give it read only: p, rackward, applications, get, */*, allow.",
				"argocd account generate-token --account rackward, and paste the token."},
			"No apps: the account can't see them (its RBAC policy lacks applications, get)."),
	})
}
