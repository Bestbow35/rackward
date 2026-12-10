// Widget "headscale", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/headscale/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"node"}
	register(&Def{
		Slug: "headscale", Name: "Headscale", Apps: []string{"headscale"}, Upstream: up("headscale"),
		Auth: Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("API key", "headscale apikeys create --expiration 999d"),
			required(Input{Name: "nodeId", Label: "Node ID", Type: "text", Help: "The node's ID, as headscale nodes list shows it."})},
		Endpoints: []Endpoint{{Name: "node", Path: "/api/v1/node/{nodeId}"}},
		Fields: []Field{
			{Key: "name", Label: "Name", Format: FText, Default: true, From: from, Path: "node.givenName"},
			{Key: "address", Label: "Address", Format: FText, Default: true, From: from, Path: "node.ipAddresses.0"},
			{Key: "last_seen", Label: "Last seen", Format: FDate, Default: true, From: from, Path: "node.lastSeen"},
			{Key: "status", Label: "Status", Format: FText, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				if truthy(get(d, "node", "node.online")) {
					return "Online", nil
				}
				return "Offline", nil
			}},
		},
		Guide: Guide{
			Needs: "Headscale's address, an API key and the ID of the node to show.",
			Steps: []string{"On the Headscale host: headscale apikeys create --expiration 999d, and copy the key.",
				"headscale nodes list shows each node's ID."},
			ReadOnly: "Headscale's API keys can't be limited, so Rackward only ever sends GET /api/v1/node/<id> with it.",
			Failures: []string{"HTTP 401: the key expired or was expired with headscale apikeys expire.",
				"HTTP 404 or an empty node: the node ID is wrong."},
		},
	})
}
