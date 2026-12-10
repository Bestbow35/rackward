// Widget "gamedig", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/gamedig/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; it speaks Valve's A2S and Minecraft's ping itself (gameproto.go) instead of the gamedig library, which knows hundreds of games.

package widgets

import (
	"context"
	"net"
	"net/url"
	"slices"
	"sort"
)

// valveGames are GameDig game IDs whose servers answer Valve's A2S_INFO, so a
// Homepage setting naming one carries over. The query port is the server's
// A2S query port (often the game port, or the game port + 1).
var valveGames = []string{"7d2d", "ark", "arkse", "conanexiles", "counterstrike15", "counterstrike16", "counterstrike2",
	"csgo", "cs2", "css", "dayz", "dod", "dods", "enshrouded", "garrysmod", "hl2dm", "insurgency", "insurgencysandstorm",
	"l4d", "l4d2", "left4dead", "left4dead2", "projectzomboid", "rust", "spaceengineers", "squad", "teamfortress2", "tf2",
	"theforest", "unturned", "valheim", "vrising"}

// gameProto is the protocol of a game setting.
func gameProto(game string) string {
	switch {
	case game == "minecraft" || game == "mc":
		return "minecraft"
	case game == "valve" || slices.Contains(valveGames, game):
		return "valve"
	}
	return ""
}

func gameAddr(conf *Conf, port string) (string, error) {
	u, err := url.Parse(conf.URL)
	if err != nil {
		return "", err
	}
	if u.Port() != "" {
		port = u.Port()
	}
	return net.JoinHostPort(u.Hostname(), port), nil
}

func init() {
	games := append([]string{"valve", "minecraft"}, valveGames...)
	sort.Strings(games[2:])
	from := []string{"server"}
	online := func(f func(d Docs) any) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			if get(d, "server", "online") != true {
				return nil, nil // offline: no value, like Homepage's "-"
			}
			return f(d), nil
		}
	}
	register(&Def{
		Slug: "gamedig", Name: "Game server", Upstream: up("gamedig", "widget.js, proxy.js, component.jsx"),
		Scheme:  "udp|tcp",
		URLHelp: "The server's query address: udp://host:port (A2S games: the query port; Minecraft: the game port).",
		Inputs: []Input{{Name: "game", Label: "Game", Type: "select", Options: games, Default: "valve", Required: true,
			Help: "valve: any game server that answers Valve's A2S (Source and most dedicated servers). Or the game's GameDig name."}},
		Adapter: AdapterFunc(func(ctx context.Context, _ *Client, conf *Conf, _ []string) (Docs, error) {
			proto := gameProto(conf.In("game"))
			if proto == "" {
				return nil, errorText("the game " + conf.In("game") + " isn't supported: pick valve or minecraft")
			}
			port := "27015"
			if proto == "minecraft" {
				port = "25565"
			}
			addr, err := gameAddr(conf, port)
			if err != nil {
				return nil, err
			}
			st, err := gameQuery(ctx, proto, addr)
			if err != nil {
				return Docs{"server": map[string]any{"online": false}}, nil // Homepage shows offline, not an error
			}
			return Docs{"server": st}, nil
		}),
		Fields: []Field{
			{Key: "status", Label: "Status", Format: FText, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				if get(d, "server", "online") == true {
					return "Online", nil
				}
				return "Offline", nil
			}},
			{Key: "name", Label: "Name", Format: FText, From: from, Value: online(func(d Docs) any { return get(d, "server", "name") })},
			{Key: "map", Label: "Map", Format: FText, Default: true, From: from, Value: online(func(d Docs) any { return get(d, "server", "map") })},
			{Key: "currentPlayers", Label: "Players", Format: FText, Default: true, From: from, Value: online(func(d Docs) any {
				p, _ := num(get(d, "server", "players"))
				m, _ := num(get(d, "server", "maxplayers"))
				return ofTotal(p, m)
			})},
			{Key: "players", Label: "Players", Format: FNumber, From: from, Value: online(func(d Docs) any { return get(d, "server", "players") })},
			{Key: "maxPlayers", Label: "Max players", Format: FNumber, From: from, Value: online(func(d Docs) any { return get(d, "server", "maxplayers") })},
			{Key: "bots", Label: "Bots", Format: FNumber, From: from, Value: online(func(d Docs) any { return get(d, "server", "bots") })},
			{Key: "ping", Label: "Ping (ms)", Format: FNumber, Default: true, From: from, Value: online(func(d Docs) any { return get(d, "server", "ping") })},
		},
		Guide: Guide{
			Needs: "The game server's query address, reachable from Rackward.",
			Steps: []string{"Source and other A2S games: give the server's query port (often 27015; Valheim's is the game port + 1) and pick valve.",
				"Minecraft: give the game port (25565) and pick minecraft.",
				"Other GameDig protocols aren't spoken yet: the game must answer A2S or Minecraft's ping."},
			ReadOnly: "Rackward sends one status query (A2S_INFO, or Minecraft's status ping) with a 10-second deadline. Neither protocol can change the server.",
			Failures: []string{"Offline: no answer on that port (a firewall, or the game port instead of the query port).",
				"A2S answers split across packets aren't read: such servers show offline."},
		},
	})
}
