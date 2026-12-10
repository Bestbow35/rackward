// Widget "cloudflared", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/cloudflared/widget.js and component.jsx. Homepage is licensed
// under the GNU GPL v3.0; this is a changed version: rewritten in Go for
// Rackward's server-side engine.

package widgets

import "strings"

func init() {
	const api = "https://api.cloudflare.com/client/v4/accounts/{accountid}/cfd_tunnel/{tunnelid}"
	register(&Def{
		Slug: "cloudflared", Name: "Cloudflare Tunnel", Upstream: up("cloudflared"),
		Auth: Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("API token", "A token with Account → Cloudflare Tunnel → Read."),
			{Name: "accountid", Label: "Account ID", Type: "text", Required: true},
			{Name: "tunnelid", Label: "Tunnel ID", Type: "text", Required: true, Help: "Zero Trust → Networks → Tunnels → the tunnel's ID."}},
		NoURL:    true,
		Internet: true, Calls: []string{"api.cloudflare.com"},
		Endpoints: []Endpoint{
			{Name: "cfd_tunnel", Path: api},
			{Name: "connections", Path: api + "/connections"},
		},
		Fields: []Field{
			{Key: "status", Label: "Status", Format: FText, Default: true, From: []string{"cfd_tunnel"},
				Value: func(d Docs, _ *Conf) (any, error) {
					s, _ := get(d, "cfd_tunnel", "result.status").(string)
					return capitalise(s), nil
				}},
			{Key: "origin_ip", Label: "Origin IP", Format: FText, Default: true, From: []string{"connections"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "connections", "result")
					if err != nil {
						return nil, err
					}
					for _, conn := range objs(a) {
						cs, _ := conn["conns"].([]any)
						for _, x := range objs(cs) {
							if ip := strings.TrimSpace(str(x, "origin_ip")); ip != "" {
								return ip, nil
							}
						}
					}
					return "-", nil
				}},
		},
		Borrow: []Borrow{{From: "source", Kind: "cloudflare", Inputs: map[string]string{"key": "api_token", "accountid": "account_id"}}},
		Guide: Guide{
			Needs: "A Cloudflare API token, the account ID and the tunnel's ID. It calls api.cloudflare.com, an internet " +
				"service; until the internet-widgets switch (M34) it can only borrow the Cloudflare source, which already calls it.",
			Steps: []string{"Cloudflare dashboard → My Profile → API Tokens → Create Token → Custom: Account → Cloudflare Tunnel → Read.",
				"Zero Trust → Networks → Tunnels: copy the tunnel's ID."},
			ReadOnly: "The token's only permission is Cloudflare Tunnel: Read. Rackward sends only GET.",
			Failures: []string{"HTTP 403: the token lacks Cloudflare Tunnel: Read on this account.",
				"HTTP 404: the tunnel ID belongs to another account."},
		},
	})
}
