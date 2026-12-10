// Widget "strelaysrv", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/strelaysrv/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"status"}
	register(&Def{
		Slug: "strelaysrv", Name: "Syncthing relay", Upstream: up("strelaysrv"),
		Endpoints: []Endpoint{{Name: "status", Path: "/status"}},
		Fields: []Field{
			{Key: "numActiveSessions", Label: "Sessions", Format: FNumber, Default: true, From: from, Path: "numActiveSessions"},
			{Key: "numConnections", Label: "Connections", Format: FNumber, Default: true, From: from, Path: "numConnections"},
			{Key: "dataRelayed", Label: "Relayed", Format: FBytes, Default: true, From: from, Path: "bytesProxied"},
			{Key: "transferRate", Label: "Rate (1 h)", Format: FBitRate, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				f, err := getNum(d, "status", "kbps10s1m5m15m30m60m.5")
				return f * 1000, err
			}},
		},
		Guide: Guide{
			Needs:    "The relay's status address (strelaysrv -status-srv, port 22070).",
			Steps:    []string{"Nothing to set up: the status page is public."},
			ReadOnly: "Rackward sends only GET /status.",
			Failures: []string{"Connection refused: the relay runs with -status-srv=\"\" (status off)."},
		},
	})
}
