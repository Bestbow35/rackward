// Widget "minecraft", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/minecraft/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (Server List Ping in gameproto.go).

package widgets

import "context"

func init() {
	from := []string{"server"}
	register(&Def{
		Slug: "minecraft", Name: "Minecraft", Upstream: up("minecraft", "widget.js, proxy.js, component.jsx"),
		Scheme:  "tcp|udp",
		URLHelp: "The server's address: tcp://host[:25565] (Homepage's udp:// works too).",
		Adapter: AdapterFunc(func(ctx context.Context, _ *Client, conf *Conf, _ []string) (Docs, error) {
			addr, err := gameAddr(conf, "25565")
			if err != nil {
				return nil, err
			}
			st, err := gameQuery(ctx, "minecraft", addr)
			if err != nil {
				return Docs{"server": map[string]any{"online": false}}, nil // Homepage shows Down, not an error
			}
			return Docs{"server": st}, nil
		}),
		Fields: []Field{
			{Key: "status", Label: "Status", Format: FText, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				return upDown(get(d, "server", "online") == true), nil
			}},
			{Key: "players", Label: "Players", Format: FText, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				if get(d, "server", "online") != true {
					return nil, nil
				}
				p, _ := num(get(d, "server", "players"))
				m, _ := num(get(d, "server", "maxplayers"))
				return ofTotal(p, m), nil
			}},
			{Key: "version", Label: "Version", Format: FText, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				return get(d, "server", "version"), nil
			}},
		},
		Guide: Guide{
			Needs:    "The Minecraft server's address and port, reachable from Rackward (Java edition).",
			Steps:    []string{"Enter tcp://<host>:25565 (or the port the server listens on). Nothing to set up on the server."},
			ReadOnly: "Rackward sends the status ping the game's server list sends, with a 10-second deadline. It can't change the server.",
			Failures: []string{"Down: no answer on that port.",
				"Bedrock servers answer a different protocol and show Down."},
		},
	})
}
