// Widget "netbird", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/netbird/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	peers, users := []string{"peers"}, []string{"users"}
	register(&Def{
		Slug: "netbird", Name: "NetBird", Apps: []string{"netbird"}, Upstream: up("netbird"),
		Auth:      Auth{Kind: AuthHeader, Name: "Authorization", Prefix: "Token "},
		Inputs:    []Input{keyInput("Personal access token", "Team → Service users → a user with the User role → Create token.")},
		Endpoints: []Endpoint{{Name: "peers", Path: "/api/peers"}, {Name: "users", Path: "/api/users"}},
		Fields: []Field{
			{Key: "online", Label: "Online", Format: FText, Default: true, From: peers, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := list(d, "peers", "")
				if err != nil {
					return nil, err
				}
				return ofTotal(countWhere(a, func(m map[string]any) bool { return m["connected"] == true }), float64(len(a))), nil
			}},
			{Key: "users", Label: "Users", Format: FNumber, Default: true, From: users,
				Value: count("users", "", func(m map[string]any) bool { return m["is_service_user"] != true })},
			{Key: "login_expired", Label: "Login expired", Format: FNumber, From: peers,
				Value: count("peers", "", func(m map[string]any) bool { return m["login_expired"] == true })},
		},
		Guide: Guide{
			Needs:    "The NetBird management address (https://api.netbird.io or your own) and a personal access token.",
			Steps:    []string{"In the dashboard open Team → Service users, add one with the User role (not Admin), then create a token for it."},
			ReadOnly: "A User-role service user can't change the network; Rackward sends only GET /api/peers and /api/users.",
			Failures: []string{"HTTP 401: the token expired or was deleted.",
				"Users is 0: a User-role token may only see itself on some versions; use an Admin token only if you accept the risk."},
		},
	})
}
