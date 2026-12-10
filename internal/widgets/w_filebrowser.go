// Widget "filebrowser", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/filebrowser/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the login is kept between reads.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	login := func(ctx context.Context, c *Client, conf *Conf) error {
		var hdr map[string]string
		if h := conf.In("auth_header"); h != "" {
			hdr = map[string]string{h: conf.In("username")} // File Browser behind a proxy that names the user
		}
		body := []byte(`{"username":"` + jsonEsc(conf.In("username")) + `","password":"` + jsonEsc(conf.In("password")) + `"}`)
		b, _, err := c.Do(ctx, http.MethodPost, "/api/login", body, hdr, true)
		if err != nil {
			var se *httpx.StatusError
			if errors.As(err, &se) && (se.Code == http.StatusForbidden || se.Code == http.StatusUnauthorized) {
				return errorText("the login was refused: check the username and password")
			}
			return err
		}
		tok := strings.Trim(strings.TrimSpace(string(b)), `"`)
		if tok == "" {
			return errorText("the login gave no token")
		}
		c.Session["token"] = tok
		return nil
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		if c.Session["token"] == "" {
			if err := login(ctx, c, conf); err != nil {
				return nil, err
			}
		}
		read := func() (any, error) {
			return c.GetJSON(ctx, "/api/usage", map[string]string{"X-Auth": c.Session["token"]})
		}
		v, err := read()
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
			if err := login(ctx, c, conf); err != nil {
				return nil, err
			}
			v, err = read()
		}
		return Docs{"usage": v}, err
	})
	from := []string{"usage"}
	register(&Def{
		Slug: "filebrowser", Name: "File Browser", Apps: []string{"filebrowser"}, Upstream: up("filebrowser", "widget.js, proxy.js, component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{required(userInput), passInput,
			{Name: "auth_header", Label: "Proxy user header", Type: "text",
				Help: "Only for File Browser behind a proxy login (auth method proxy): the header that names the user."}},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/login"},
		Fields: []Field{
			{Key: "available", Label: "Available", Format: FBytes, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				t, _ := num(get(d, "usage", "total"))
				u, _ := num(get(d, "usage", "used"))
				return t - u, nil
			}},
			{Key: "used", Label: "Used", Format: FBytes, Default: true, From: from, Value: numOr0("usage", "used")},
			{Key: "total", Label: "Total", Format: FBytes, Default: true, From: from, Value: numOr0("usage", "total")},
		},
		Guide: Guide{
			Needs: "File Browser's address and a user name and password.",
			Steps: []string{"In File Browser open Settings → User management → New, and make a user for Rackward.",
				"Untick every permission (create, rename, modify, delete, share, download, execute): reading the usage needs none."},
			ReadOnly: sessionReadOnly("File Browser", "POST /api/login"),
			Failures: []string{"The login was refused: wrong user name or password.",
				"HTTP 404: this File Browser has no /api/usage (it came in 2.x)."},
		},
	})
}
