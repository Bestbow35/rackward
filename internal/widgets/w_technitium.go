// Widget "technitium", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/technitium/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine (counts only; Homepage adds each one's share in brackets).

package widgets

func init() {
	from := []string{"stats"}
	f := func(key, label string, def bool) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: def, From: from, Path: "response.stats." + key}
	}
	register(&Def{
		Slug: "technitium", Name: "Technitium DNS", Apps: []string{"technitium"}, Upstream: up("technitium"),
		Auth: Auth{Kind: AuthQuery, Name: "token"},
		Inputs: []Input{keyInput("API token", "Administration → Sessions → Create Token."),
			{Name: "range", Label: "Period", Type: "select", Options: []string{"LastHour", "LastDay", "LastWeek", "LastMonth", "LastYear"},
				Default: "LastHour"},
			{Name: "node", Label: "Cluster node", Type: "text", Help: "Only in a cluster: the node to read; empty = this one."}},
		Endpoints: []Endpoint{{Name: "stats", Path: "/api/dashboard/stats/get?utc=true&type={range}&node={node}"}},
		Fields: []Field{
			f("totalQueries", "Queries", true), f("totalNoError", "No error", false),
			f("totalServerFailure", "Failures", true), f("totalNxDomain", "NX domain", false),
			f("totalRefused", "Refused", false), f("totalAuthoritative", "Authoritative", true),
			f("totalRecursive", "Recursive", false), f("totalCached", "Cached", true),
			f("totalBlocked", "Blocked", false), f("totalDropped", "Dropped", false),
			f("totalClients", "Clients", false),
		},
		Borrow: []Borrow{{From: "source", Kind: "technitium", Inputs: map[string]string{"key": "token"}}},
		Guide: Guide{
			Needs: "Technitium's address (port 5380) and an API token. If it is a source already, pick *Use the Technitium DNS source*.",
			Steps: []string{"Administration → Users: make a user (rackward) in the Everyone group only, with View on Dashboard.",
				"Sign in as that user, then Administration → Sessions → Create Token; copy it."},
			ReadOnly: "The token's user has View permission only; Rackward sends only GET.",
			Failures: []string{`"status":"invalid-token": the token was deleted or belongs to another server.`,
				"Zeros everywhere: the period has no queries yet; pick a longer one."},
		},
	})
}
