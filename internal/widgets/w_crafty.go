// Widget "crafty" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"context"
	"net/url"
)

// craftyServers caps how many servers' figures are read.
const craftyServers = 30

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, _ *Conf, _ []string) (Docs, error) {
		v, err := c.GetJSON(ctx, "/api/v2/servers", nil)
		if err != nil {
			return nil, err
		}
		a, err := listOrNone(Docs{"s": v}, "s", "data")
		if err != nil {
			return nil, err
		}
		var out []any
		for i, s := range objs(a) {
			if i == craftyServers {
				break
			}
			id := toString(s["server_id"])
			v, err := c.GetJSON(ctx, "/api/v2/servers/"+url.PathEscape(id)+"/stats", nil)
			if err != nil {
				return nil, err
			}
			st, _ := get(Docs{"s": v}, "s", "data").(map[string]any)
			out = append(out, map[string]any{"name": str(s, "server_name"), "running": truthy(st["running"]), "online": st["online"], "max": st["max"]})
		}
		return Docs{"servers": map[string]any{"list": out}}, nil
	})
	from := []string{"servers"}
	running := func(m map[string]any) bool { return m["running"] == true }
	register(&Def{
		Slug: "crafty", Name: "Crafty Controller", Own: true, Apps: []string{"crafty"}, Upstream: "Rackward",
		Auth:    Auth{Kind: AuthBearer},
		Inputs:  []Input{keyInput("API token", "Your user → API Keys.")},
		Adapter: adapter,
		Fields: []Field{
			{Key: "servers", Label: "Running", Format: FText, Default: true, From: from, Value: ofAll("servers", "list", running)},
			{Key: "players", Label: "Players", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := listOrNone(d, "servers", "list")
				n := 0.0
				for _, m := range objs(a) {
					if running(m) {
						p, _ := num(m["online"])
						n += p
					}
				}
				return n, err
			}},
			{Key: "list", Label: "Servers", Format: FList, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := listOrNone(d, "servers", "list")
				var out []Item
				for _, m := range objs(a) {
					it := Item{Title: str(m, "name"), Sub: "Stopped"}
					if running(m) {
						on, _ := num(m["online"])
						most, _ := num(m["max"])
						it.Sub = ofTotal(on, most) + " players"
					}
					out = append(out, it)
				}
				return out, err
			}},
		},
		Guide: simpleGuide("Crafty", "Crafty's address (https, port 8443) and an API token.",
			[]string{"In Crafty make a user (rackward) with a role that has the servers to show and no permissions on them.",
				"Open that user → API Keys and create a key without any permission.",
				"Turn on Accept a self-signed certificate if Crafty still has its own."},
			"A server is missing: the user's role doesn't have it."),
	})
}
