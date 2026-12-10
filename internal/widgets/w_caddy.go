// Widget "caddy", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/caddy/widget.js and component.jsx. Homepage is licensed under the
// GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine, read through the read-only window the Caddy source uses.

package widgets

func init() {
	from := []string{"upstreams"}
	sum := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "upstreams", "")
			if err != nil {
				return nil, err
			}
			return sumOf(a, key), nil
		}
	}
	register(&Def{
		Slug: "caddy", Name: "Caddy", Upstream: up("caddy"),
		Auth:      Auth{Kind: AuthBasic, Optional: true},
		Inputs:    []Input{userInput, passInput},
		URLHelp:   "The read-only window (http://<caddy>:2020), never the admin API itself.",
		Endpoints: []Endpoint{{Name: "upstreams", Path: "/reverse_proxy/upstreams"}},
		Fields: []Field{
			{Key: "upstreams", Label: "Upstreams", Format: FNumber, Default: true, From: from, Value: lenOf("upstreams", "")},
			{Key: "requests", Label: "Requests", Format: FNumber, Default: true, From: from, Value: sum("num_requests")},
			{Key: "requests_failed", Label: "Failed", Format: FNumber, Default: true, From: from, Value: sum("fails")},
		},
		Borrow: []Borrow{{From: "source", Kind: "caddy", Inputs: map[string]string{"username": "username", "password": "password"}}},
		Guide: Guide{
			Needs: "The Caddy source's read-only window (setup guide, Caddy), with one more path let through. If Caddy is a " +
				"source already, pick *Use the Caddy source*.",
			Steps: []string{"Caddy's admin API has no authentication and can rewrite the config: never point Rackward at :2019.",
				"In the window's `@read` matcher add the path: `path /config /config/* /reverse_proxy/upstreams`.",
				"`systemctl reload caddy`; `curl -u rackward:… http://<caddy>:2020/reverse_proxy/upstreams` answers JSON."},
			ReadOnly: "The window passes GET only; anything else answers 403. Rackward sends only GET.",
			Failures: []string{"HTTP 403: the window doesn't let /reverse_proxy/upstreams through yet.",
				"Upstreams 0: no site uses reverse_proxy."},
		},
	})
}
