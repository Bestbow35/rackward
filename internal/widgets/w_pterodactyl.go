// Widget "pterodactyl", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/pterodactyl/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"nodes"}
	register(&Def{
		Slug: "pterodactyl", Name: "Pterodactyl", Apps: []string{"pterodactyl"}, Upstream: up("pterodactyl"),
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("Application API key", "Admin → Application API, with Nodes and Servers set to Read.")},
		Endpoints: []Endpoint{{Name: "nodes", Path: "/api/application/nodes?include=servers"}},
		Fields: []Field{
			{Key: "nodes", Label: "Nodes", Format: FNumber, Default: true, From: from, Value: lenOf("nodes", "data")},
			{Key: "servers", Label: "Servers", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := list(d, "nodes", "data")
				if err != nil {
					return nil, err
				}
				var n float64
				for _, m := range objs(a) {
					s, _ := get(Docs{"n": m}, "n", "attributes.relationships.servers.data").([]any)
					n += float64(len(s))
				}
				return n, nil
			}},
		},
		Guide: Guide{
			Needs: "The panel's address and an application API key that can only read nodes and servers.",
			Steps: []string{"In the panel open Admin → Application API → Create new.",
				"Set Nodes and Servers to Read and everything else to None, and copy the key."},
			ReadOnly: "The key's permissions say Read; Rackward also sends only GET requests with it.",
			Failures: []string{"HTTP 403: the key lacks Read on Nodes or Servers.",
				"HTTP 401: a client API key was used; it needs an application key."},
		},
	})
}
