// Widget "adguard", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/adguard/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine.

package widgets

func init() {
	from := []string{"stats"}
	register(&Def{
		Slug: "adguard", Name: "AdGuard Home", Apps: []string{"adguard"}, Upstream: up("adguard"),
		Auth:      Auth{Kind: AuthBasic},
		Inputs:    []Input{required(userInput), required(passInput)},
		Endpoints: []Endpoint{{Name: "stats", Path: "/control/stats"}},
		Fields: []Field{
			{Key: "queries", Label: "Queries", Format: FNumber, Default: true, From: from, Path: "num_dns_queries"},
			{Key: "blocked", Label: "Blocked", Format: FNumber, Default: true, From: from, Path: "num_blocked_filtering"},
			{Key: "filtered", Label: "Filtered", Format: FNumber, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					var s float64
					for _, k := range []string{"num_replaced_safebrowsing", "num_replaced_safesearch", "num_replaced_parental"} {
						f, err := getNum(d, "stats", k)
						if err != nil {
							return nil, err
						}
						s += f
					}
					return s, nil
				}},
			{Key: "latency", Label: "Latency", Format: FDuration, Default: true, From: from, Path: "avg_processing_time"},
		},
		Borrow: []Borrow{{From: "source", Kind: "adguard", Inputs: map[string]string{"username": "username", "password": "password"}}},
		Guide: Guide{
			Needs: "AdGuard Home's address and a user's name and password. If it is a source already, pick *Use the AdGuard Home source*.",
			Steps: []string{"AdGuard Home has no read-only users: use the account Rackward's source uses, or the admin account.",
				"The address is the web interface's (port 3000 or 80 by default)."},
			ReadOnly: "Rackward only sends GET /control/stats; AdGuard Home's API changes settings with POST, which is refused before it leaves.",
			Failures: []string{"HTTP 401 or 403: wrong username or password.",
				"HTTP 429: too many failed logins; AdGuard Home blocks the address for a while."},
		},
	})
}
