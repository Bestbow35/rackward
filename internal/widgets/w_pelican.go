// Widget "pelican" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

func init() {
	// A list's total, or its length when it isn't in pages.
	total := func(doc string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			if n, ok := num(get(d, doc, "meta.pagination.total")); ok {
				return n, nil
			}
			return countOf(doc, "data", nil)(d, c)
		}
	}
	register(&Def{
		Slug: "pelican", Name: "Pelican Panel", Own: true, Apps: []string{"pelican"}, Upstream: "Rackward",
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("Application API key", "Admin → API Keys, with Node and Server set to Read.")},
		Endpoints: []Endpoint{{Name: "nodes", Path: "/api/application/nodes"}, {Name: "servers", Path: "/api/application/servers?per_page=100"}},
		Fields: []Field{
			{Key: "nodes", Label: "Nodes", Format: FNumber, Default: true, From: []string{"nodes"}, Value: total("nodes")},
			{Key: "servers", Label: "Servers", Format: FNumber, Default: true, From: []string{"servers"}, Value: total("servers")},
			{Key: "suspended", Label: "Suspended", Format: FNumber, From: []string{"servers"},
				Value: countOf("servers", "data", func(m map[string]any) bool { return truthy(get(Docs{"s": m}, "s", "attributes.suspended")) })},
		},
		Guide: simpleGuide("Pelican", "The panel's address and an application API key that can only read nodes and servers.",
			[]string{"In the panel open Admin → API Keys → New.", "Set Node and Server to Read and everything else to None, and copy the key."},
			"HTTP 403: the key lacks Read on nodes or servers, or it is a client key."),
	})
}
