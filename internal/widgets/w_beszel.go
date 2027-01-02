// Widget "beszel", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/beszel/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the session is kept between reads.

package widgets

import (
	"context"
	"fmt"
)

func init() {
	from := []string{"systems"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		// The hub's users and its superusers are two lists of accounts. A read-only user is in the first.
		// The hub's first account is in both, and as a user it sees only the systems shared with it, so superusers go first.
		logins := []string{"/api/collections/_superusers/auth-with-password", "/api/collections/users/auth-with-password"}
		if conf.In("version") == "1" {
			logins[0] = "/api/admins/auth-with-password"
		}
		read := func() (Docs, error) {
			return bearerSession(ctx, c, func() (tok string, err error) {
				for _, path := range logins {
					tok, err = loginToken(ctx, c, path, map[string]string{"identity": conf.In("username"), "password": conf.In("password")}, "token")
					if err == nil {
						return tok, nil
					}
				}
				return "", err
			}, map[string]string{"systems": "/api/collections/systems/records?page=1&perPage=500&sort=%2Bcreated"})
		}
		kept := c.Session["token"] != ""
		docs, err := read()
		if n, ok := num(get(docs, "systems", "totalItems")); err == nil && kept && ok && n == 0 {
			c.Session["token"] = "" // a login that ran out isn't refused: the hub lists nothing
			docs, err = read()
		}
		return docs, err
	})
	system := func(d Docs, c *Conf) (map[string]any, error) {
		a, err := list(d, "systems", "items")
		if err != nil {
			return nil, errorText("Beszel sent no systems")
		}
		id := c.In("systemId")
		if id == "" {
			return nil, errorText("set the system to show")
		}
		for _, s := range objs(a) {
			if str(s, "id") == id || str(s, "name") == id {
				return s, nil
			}
		}
		return nil, fmt.Errorf("system %s not found", id)
	}
	sys := func(key string, f Format, label string, path string, def bool) Field {
		return Field{Key: key, Label: label, Format: f, Default: def, From: from, Value: func(d Docs, c *Conf) (any, error) {
			s, err := system(d, c)
			if err != nil {
				return nil, err
			}
			return get(Docs{"s": s}, "s", path), nil
		}}
	}
	register(&Def{
		Slug: "beszel", Name: "Beszel", Apps: []string{"beszel"}, Upstream: up("beszel", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{required(Input{Name: "username", Label: "Email", Type: "text"}), required(passInput),
			{Name: "systemId", Label: "System", Type: "text", Help: "Optional: a system's name or ID, for its own blocks."},
			versionInput("2", "1", "2")},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/collections/users/auth-with-password", "POST /api/collections/_superusers/auth-with-password", "POST /api/admins/auth-with-password"},
		Fields: []Field{
			{Key: "systems", Label: "Systems", Format: FNumber, Default: true, From: from, Path: "totalItems"},
			{Key: "up", Label: "Up", Format: FText, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := list(d, "systems", "items")
				if err != nil {
					return nil, err
				}
				t, _ := num(get(d, "systems", "totalItems"))
				return ofTotal(countWhere(a, func(m map[string]any) bool { return str(m, "status") == "up" }), t), nil
			}},
			sys("name", FText, "Name", "name", false),
			{Key: "status", Label: "Status", Format: FText, From: from, Value: func(d Docs, c *Conf) (any, error) {
				s, err := system(d, c)
				if err != nil {
					return nil, err
				}
				return capitalise(str(s, "status")), nil
			}},
			sys("updated", FDate, "Updated", "updated", false),
			sys("cpu", FPercent, "CPU", "info.cpu", false),
			sys("memory", FPercent, "Memory", "info.mp", false),
			sys("disk", FPercent, "Disk", "info.dp", false),
			sys("network", FByteRate, "Network", "info.bb", false),
			sys("temp", FTemp, "Temp", "info.dt", false),
			sys("load", FNumber, "Load", "info.la.0", false),
			sys("gpu", FPercent, "GPU", "info.g", false),
			sys("uptime", FDuration, "Uptime", "info.u", false),
			sys("agent", FText, "Agent", "info.v", false),
		},
		Guide: Guide{
			Needs: "Beszel's hub address (port 8090) and a user's email and password.",
			Steps: []string{"In Beszel, your picture → Users → New record: an email, a password, role readonly, verified on. Then your picture → Systems → open each system to show → users → add the new one.",
				"Version 2 is Beszel 0.9 and newer; version 1 the older ones, where a superuser's login works too."},
			ReadOnly: sessionReadOnly("Beszel", "its PocketBase login"),
			Failures: []string{"Login refused: wrong email or password.", "0 systems: none is shared with this user.", "System not found: the name or ID doesn't match one the user can see."},
		},
	})
}
