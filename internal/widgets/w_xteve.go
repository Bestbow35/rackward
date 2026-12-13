// Widget "xteve", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/xteve/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine.

package widgets

import (
	"context"
	"errors"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		body := map[string]any{"cmd": "status"}
		if conf.In("username") != "" && conf.In("password") != "" {
			v, _, err := c.PostJSON(ctx, "/api/", map[string]any{"cmd": "login", "username": conf.In("username"),
				"password": conf.In("password")}, nil)
			if err != nil {
				return nil, err
			}
			if ok, _ := get(Docs{"v": v}, "v", "status").(bool); !ok {
				return nil, errors.New("xTeVe refused the username or password")
			}
			body["token"] = get(Docs{"v": v}, "v", "token")
		}
		v, _, err := c.PostJSON(ctx, "/api/", body, nil)
		if err != nil {
			return nil, err
		}
		return Docs{"status": v}, nil
	})
	key := func(k string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			m, _ := d["status"].(map[string]any)
			f, _ := num(m[k])
			return f, nil
		}
	}
	from := []string{"status"}
	register(&Def{
		Slug: "xteve", Name: "xTeVe", Apps: []string{"xteve"}, Upstream: up("xteve", "widget.js", "proxy.js", "component.jsx"),
		Auth:     Auth{Kind: AuthSession},
		Inputs:   []Input{userInput, passInput},
		Adapter:  adapter,
		AllowRPC: []string{"POST /api/ cmd status", "POST /api/ cmd login"},
		Fields: []Field{
			{Key: "streams_all", Label: "All streams", Format: FNumber, Default: true, From: from, Value: key("streams.all")},
			{Key: "streams_active", Label: "Active streams", Format: FNumber, Default: true, From: from, Value: key("streams.active")},
			{Key: "streams_xepg", Label: "XEPG channels", Format: FNumber, Default: true, From: from, Value: key("streams.xepg")},
		},
		Guide: Guide{
			Needs: "xTeVe's address, with its API on, and a username and password if xTeVe has authentication.",
			Steps: []string{"In xTeVe open Settings and tick *API*.",
				"With authentication on, the user needs API access (Users → API)."},
			ReadOnly: "Rackward sends two API commands only: login and status. Any other command (like an M3U update) is refused before it leaves.",
			Failures: []string{"xTeVe refused the username or password: check them and the user's API access.",
				"HTTP 423 or an error: the API is off in xTeVe's settings."},
		},
	})
}
