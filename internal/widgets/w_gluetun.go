// Widget "gluetun", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/gluetun/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	ip := []string{"ip"}
	register(&Def{
		Slug: "gluetun", Name: "Gluetun", Apps: []string{"gluetun"}, Upstream: up("gluetun"),
		Auth: Auth{Kind: AuthHeader, Name: "X-API-Key", Optional: true},
		Inputs: []Input{{Name: "key", Label: "API key", Type: "password", Secret: true,
			Help: "Only if Gluetun's control server asks for one (HTTP_CONTROL_SERVER_AUTH_CONFIG_FILEPATH)."},
			versionInput("1", "1", "2")},
		Adapter: byVersion(map[string]func(*Conf) string{
			"ip": fixed("/v1/publicip/ip"),
			"pf": func(c *Conf) string {
				if c.In("version") == "2" {
					return "/v1/portforward"
				}
				return "/v1/openvpn/portforwarded"
			},
		}),
		Fields: []Field{
			{Key: "public_ip", Label: "Public IP", Format: FText, Default: true, From: ip, Path: "public_ip"},
			{Key: "region", Label: "Region", Format: FText, Default: true, From: ip, Path: "region"},
			{Key: "country", Label: "Country", Format: FText, Default: true, From: ip, Path: "country"},
			{Key: "port_forwarded", Label: "Forwarded port", Format: FNumber, From: []string{"pf"}, Path: "port"},
		},
		Guide: Guide{
			Needs: "The address of Gluetun's control server (port 8000).",
			Steps: []string{"Gluetun's control server is on by default. Newer Gluetun versions ask for a key: make a role in its auth config with only GET routes and an apikey, and enter it.",
				"Pick API version 2 for Gluetun 3.40 or newer (the forwarded port moved to /v1/portforward)."},
			ReadOnly: "Rackward sends only GET requests; the control server's PUT routes (VPN on/off, settings) are never called.",
			Failures: []string{"HTTP 401: the control server wants a key, or the key's role doesn't allow these routes.",
				"No forwarded port: port forwarding is off, or the VPN provider doesn't offer it."},
		},
	})
}
