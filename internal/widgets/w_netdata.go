// Widget "netdata", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/netdata/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"info"}
	register(&Def{
		Slug: "netdata", Name: "Netdata", Apps: []string{"netdata"}, Upstream: up("netdata"),
		Endpoints: []Endpoint{{Name: "info", Path: "/api/v1/info"}},
		Fields: []Field{
			{Key: "warnings", Label: "Warnings", Format: FNumber, Default: true, From: from, Path: "alarms.warning"},
			{Key: "criticals", Label: "Critical", Format: FNumber, Default: true, From: from, Path: "alarms.critical"},
		},
		Guide: Guide{
			Needs:    "The Netdata agent's address (port 19999).",
			Steps:    []string{"Nothing to set up: the agent's /api/v1/info answers without a key on the LAN."},
			ReadOnly: "Rackward sends only GET /api/v1/info.",
			Failures: []string{"Not a JSON answer: the address points at Netdata Cloud or a proxy login, not the agent."},
		},
	})
}
