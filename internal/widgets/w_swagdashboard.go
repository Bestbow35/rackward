// Widget "swagdashboard", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/swagdashboard/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"stats"}
	register(&Def{
		Slug: "swagdashboard", Name: "SWAG dashboard", Apps: []string{"swag-dashboard"}, Upstream: up("swagdashboard"),
		Endpoints: []Endpoint{{Name: "stats", Path: "/?stats=true"}},
		Fields: []Field{
			{Key: "proxied", Label: "Proxied", Format: FNumber, Default: true, From: from, Path: "proxied"},
			{Key: "auth", Label: "Auth", Format: FNumber, Default: true, From: from, Path: "auth"},
			{Key: "outdated", Label: "Outdated", Format: FNumber, Default: true, From: from, Path: "outdated"},
			{Key: "banned", Label: "Banned", Format: FNumber, Default: true, From: from, Path: "banned"},
		},
		Guide: Guide{
			Needs:    "The SWAG dashboard mod's address (port 81 inside the LAN).",
			Steps:    []string{"Install the linuxserver/mods:swag-dashboard mod; Rackward reads its /?stats=true."},
			ReadOnly: "Rackward sends only GET /?stats=true.",
			Failures: []string{"Not a JSON answer: the address is SWAG's proxy port, not the dashboard's."},
		},
	})
}
