// Widget "kavita", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/kavita/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine.

package widgets

import "context"

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		login := func() (string, error) {
			body := map[string]string{"username": "", "password": "", "apiKey": ""}
			if conf.In("username") != "" && conf.In("password") != "" {
				body["username"], body["password"] = conf.In("username"), conf.In("password")
			} else {
				body["apiKey"] = conf.In("key")
			}
			return loginToken(ctx, c, "/api/Account/login", body, "token")
		}
		return bearerSession(ctx, c, login, map[string]string{"stats": "/api/Stats/server/stats"})
	})
	from := []string{"stats"}
	register(&Def{
		Slug: "kavita", Name: "Kavita", Apps: []string{"kavita"}, Upstream: up("kavita", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{{Name: "key", Label: "API key", Type: "password", Secret: true, Help: "User settings → 3rd Party Clients; or a username and password."},
			userInput, passInput},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/Account/login"},
		Fields: []Field{
			{Key: "seriesCount", Label: "Series", Format: FNumber, Default: true, From: from, Path: "seriesCount"},
			{Key: "totalFiles", Label: "Files", Format: FNumber, Default: true, From: from, Path: "totalFiles"},
		},
		Guide: Guide{
			Needs: "Kavita's address, and a user's API key (or name and password).",
			Steps: []string{"In Kavita open your user settings → 3rd Party Clients and copy the API key.",
				"The server statistics need an admin user's key."},
			ReadOnly: sessionReadOnly("Kavita", "the login that turns the key into a token"),
			Failures: []string{"The login was refused: the key or password is wrong.",
				"HTTP 401 on the statistics: the user isn't an admin."},
		},
	})
}
