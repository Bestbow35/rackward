// Widget "booklore", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/booklore/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine.

package widgets

import (
	"context"
	"strings"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		login := func() (string, error) {
			return loginToken(ctx, c, "/api/v1/auth/login",
				map[string]string{"username": conf.In("username"), "password": conf.In("password")}, "accessToken")
		}
		return bearerSession(ctx, c, login, map[string]string{"libraries": "/api/v1/libraries", "books": "/api/v1/books"})
	})
	status := func(want string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "books", "")
			if err != nil {
				return nil, err
			}
			return countWhere(a, func(m map[string]any) bool { return strings.ToUpper(toString(m["readStatus"])) == want }), nil
		}
	}
	register(&Def{
		Slug: "booklore", Name: "Booklore", Apps: []string{"booklore"}, Upstream: up("booklore", "widget.js", "proxy.js", "component.jsx"),
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{required(userInput), required(passInput)},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/v1/auth/login"},
		Fields: []Field{
			{Key: "libraries", Label: "Libraries", Format: FNumber, Default: true, From: []string{"libraries"}, Value: lenOf("libraries", "")},
			{Key: "books", Label: "Books", Format: FNumber, Default: true, From: []string{"books"}, Value: lenOf("books", "")},
			{Key: "reading", Label: "Reading", Format: FNumber, Default: true, From: []string{"books"}, Value: status("READING")},
			{Key: "finished", Label: "Finished", Format: FNumber, Default: true, From: []string{"books"}, Value: status("READ")},
		},
		Guide: Guide{
			Needs: "Booklore's address and a Booklore user's name and password.",
			Steps: []string{"Make a Booklore user without admin or upload rights, and type its name and password here.",
				"Reading and Finished count that user's own progress."},
			ReadOnly: sessionReadOnly("Booklore", "the login"),
			Failures: []string{"The login was refused: check the username and password.",
				"Not a JSON answer: the address points at another app or a proxy's login page."},
		},
	})
}
