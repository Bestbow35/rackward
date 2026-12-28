// Widget "telltaledns" (decision 0170): Rackward's own. Homepage v2.9.1 has none.

package widgets

func init() {
	f := func(key, label string, format Format, def bool) Field {
		return Field{Key: key, Label: label, Format: format, Default: def, From: []string{"stats"}, Path: key}
	}
	register(&Def{
		Slug: "telltaledns", Name: "TelltaleDNS", Own: true, Apps: []string{"telltaledns"}, Upstream: "Rackward",
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("API token", "Settings → API tokens, with the scope read.")},
		Endpoints: []Endpoint{{Name: "stats", Path: "/api/v1/stats/summary?from=-24h"}},
		Fields: []Field{
			f("queries", "Queries", FNumber, true), f("blocked", "Blocked", FNumber, true),
			f("blockedPercent", "% blocked", FPercent, true), f("activeClients", "Clients", FNumber, true),
			f("cacheHitPercent", "From cache", FPercent, false), f("cached", "Cached", FNumber, false),
			f("forwarded", "Forwarded", FNumber, false), f("nxdomain", "NX domain", FNumber, false),
			f("servfail", "Failures", FNumber, false),
		},
		Borrow: []Borrow{{From: "source", Kind: "telltaledns", Inputs: map[string]string{"key": "token"}}},
		Guide: simpleGuide("TelltaleDNS",
			"TelltaleDNS's address (port 8053) and an API token. If it is a source already, pick *Use the TelltaleDNS source*.",
			[]string{"In TelltaleDNS open Settings → API tokens and create a token named rackward with the scope read; copy it, it's shown once."},
			"The numbers are of the last 24 hours. In a cluster they are of all its nodes."),
	})
}
