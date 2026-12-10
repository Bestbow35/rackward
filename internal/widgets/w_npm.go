// Widget "npm", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/npm/widget.js, proxy.js and component.jsx. Homepage is licensed
// under the GNU GPL v3.0; this is a changed version: rewritten in Go for
// Rackward's server-side engine; the token is kept between reads.

package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		read := func() (any, error) {
			return c.GetJSON(ctx, "/api/nginx/proxy-hosts", map[string]string{"Authorization": "Bearer " + c.Session["token"]})
		}
		if c.Session["token"] == "" {
			if err := npmLogin(ctx, c, conf); err != nil {
				return nil, err
			}
		}
		v, err := read()
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
			if err := npmLogin(ctx, c, conf); err != nil {
				return nil, err
			}
			v, err = read()
		}
		if err != nil {
			return nil, err
		}
		return Docs{"hosts": v}, nil
	})
	from := []string{"hosts"}
	count := func(ok func(map[string]any) bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "hosts", "")
			if err != nil {
				return nil, err
			}
			return countWhere(a, ok), nil
		}
	}
	register(&Def{
		Slug: "npm", Name: "Nginx Proxy Manager", Apps: []string{"nginx-proxy-manager"},
		Upstream: up("npm", "widget.js", "proxy.js", "component.jsx"),
		Auth:     Auth{Kind: AuthSession},
		Inputs: []Input{{Name: "username", Label: "User's email", Type: "text", Required: true},
			required(passInput)},
		URLHelp:    "The admin port (http://<npm>:81).",
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/tokens"},
		Fields: []Field{
			{Key: "enabled", Label: "Enabled", Format: FNumber, Default: true, From: from,
				Value: count(func(m map[string]any) bool { return truthy(m["enabled"]) })},
			{Key: "disabled", Label: "Disabled", Format: FNumber, Default: true, From: from,
				Value: count(func(m map[string]any) bool { return !truthy(m["enabled"]) })},
			{Key: "total", Label: "Total", Format: FNumber, Default: true, From: from, Value: lenOf("hosts", "")},
		},
		Borrow: []Borrow{{From: "source", Kind: "npm", Inputs: map[string]string{"username": "email", "password": "password"}}},
		Guide: Guide{
			Needs: "NPM's admin address (:81) and a user's email and password. If NPM is a source already, pick *Use the Nginx Proxy Manager source*.",
			Steps: []string{"Users → Add User: rackward@…, not an administrator.",
				"Permissions: Item Visibility *All Items*, Proxy Hosts *View Only*, everything else *Hidden*."},
			ReadOnly: "A View Only user can't change a host. Rackward sends GET requests, and one POST: the login (the token is kept).",
			Failures: []string{"HTTP 401 at /api/tokens: wrong email or password.",
				"Total 0: the user's Proxy Hosts permission is Hidden."},
		},
	})
}

func npmLogin(ctx context.Context, c *Client, conf *Conf) error {
	delete(c.Session, "token")
	v, _, err := c.PostJSON(ctx, "/api/tokens", map[string]string{"identity": conf.In("username"), "secret": conf.In("password")}, nil)
	if err != nil {
		return err
	}
	tok, _ := get(Docs{"v": v}, "v", "token").(string)
	if tok == "" {
		return errors.New("NPM refused the login")
	}
	c.Session["token"] = tok
	return nil
}
