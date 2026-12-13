// Widget "channelsdvrserver", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/channelsdvrserver/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"dvr"}
	register(&Def{
		Slug: "channelsdvrserver", Name: "Channels DVR Server", Apps: []string{"channels-dvr"}, Upstream: up("channelsdvrserver"),
		Endpoints: []Endpoint{{Name: "dvr", Path: "/dvr"}},
		URLHelp:   "Channels DVR's address, usually http://host:8089.",
		Fields: []Field{
			{Key: "shows", Label: "Shows", Format: FNumber, Default: true, From: from, Path: "stats.groups"},
			{Key: "recordings", Label: "Recordings", Format: FNumber, Default: true, From: from, Path: "stats.files"},
			{Key: "scheduled", Label: "Scheduled", Format: FNumber, Default: true, From: from, Path: "stats.jobs"},
			{Key: "passes", Label: "Passes", Format: FNumber, Default: true, From: from, Path: "stats.rules"},
		},
		Guide: Guide{
			Needs:    "Channels DVR Server's address (port 8089). It needs no key on the local network.",
			Steps:    []string{"Nothing to set up: Channels DVR answers its status to the local network."},
			ReadOnly: "Rackward sends only GET requests to Channels DVR (httpx refuses anything else before it leaves).",
			Failures: []string{"Not a JSON answer: the address isn't the DVR server (port 8089)."},
		},
	})
}
