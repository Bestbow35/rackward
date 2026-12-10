// Widget "homebridge", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/homebridge/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the token is kept between reads.

package widgets

import "context"

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		paths := map[string]string{}
		for _, n := range need {
			paths[n] = map[string]string{"status": "/api/status/homebridge", "version": "/api/status/homebridge-version",
				"children": "/api/status/homebridge/child-bridges", "plugins": "/api/plugins"}[n]
		}
		return bearerSession(ctx, c, func() (string, error) {
			return loginToken(ctx, c, "/api/auth/login", map[string]string{"username": conf.In("username"), "password": conf.In("password")}, "access_token")
		}, paths)
	})
	register(&Def{
		Slug: "homebridge", Name: "Homebridge", Apps: []string{"homebridge"}, Upstream: up("homebridge", "widget.js", "proxy.js", "component.jsx"),
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{required(userInput), required(passInput)},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/auth/login"},
		Fields: []Field{
			{Key: "status", Label: "Status", Format: FText, Default: true, From: []string{"status"}, Value: func(d Docs, _ *Conf) (any, error) {
				return capitalise(toString(get(d, "status", "status"))), nil
			}},
			{Key: "updates", Label: "Updates", Format: FText, Default: true, From: []string{"version", "plugins"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, _ := d["plugins"].([]any)
				if truthy(get(d, "version", "updateAvailable")) || countWhere(a, func(m map[string]any) bool { return truthy(m["updateAvailable"]) }) > 0 {
					return "Update available", nil
				}
				return "Up to date", nil
			}},
			{Key: "child_bridges", Label: "Child bridges", Format: FText, Default: true, From: []string{"children"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, _ := d["children"].([]any)
				if len(a) == 0 {
					return nil, errAbsent
				}
				return ofTotal(countWhere(a, func(m map[string]any) bool { return str(m, "status") == "ok" }), float64(len(a))), nil
			}},
		},
		Guide: Guide{
			Needs:    "The Homebridge UI's address (port 8581) and a user's name and password.",
			Steps:    []string{"In the Homebridge UI open User Accounts and add a user (rackward) that isn't an administrator."},
			ReadOnly: sessionReadOnly("Homebridge", "the login") + " A non-admin user can't restart Homebridge or change plugins.",
			Failures: []string{"The login was refused: wrong username or password.", "HTTP 403 on plugins: some versions only show plugins to admins; untick Updates."},
		},
	})
}
