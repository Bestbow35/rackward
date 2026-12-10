// Widget "photoprism", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/photoprism/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine: an app password reads /api/v1/config without a login, and a login is kept between reads.

package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	login := func(ctx context.Context, c *Client, conf *Conf) error {
		v, _, err := c.PostJSON(ctx, "/api/v1/session", map[string]string{"username": conf.In("username"), "password": conf.In("password")}, nil)
		if err != nil {
			var se *httpx.StatusError
			if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusBadRequest) {
				return errorText("the login was refused: check the user name and password")
			}
			return err
		}
		d := Docs{"v": v}
		if tok, _ := get(d, "v", "access_token").(string); tok != "" {
			c.Session["token"], c.Session["header"] = tok, "Authorization"
			return nil
		}
		if id, _ := get(d, "v", "id").(string); id != "" {
			c.Session["token"], c.Session["header"] = id, "X-Session-ID" // PhotoPrism before 2024
			return nil
		}
		return errorText("the login gave no session")
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		if k := conf.In("key"); k != "" {
			v, err := c.GetJSON(ctx, "/api/v1/config", map[string]string{"Authorization": "Bearer " + k})
			return Docs{"config": v}, err
		}
		read := func() (any, error) {
			h := map[string]string{"X-Session-ID": c.Session["token"]}
			if c.Session["header"] == "Authorization" {
				h = map[string]string{"Authorization": "Bearer " + c.Session["token"]}
			}
			return c.GetJSON(ctx, "/api/v1/config", h)
		}
		if c.Session["token"] == "" {
			if err := login(ctx, c, conf); err != nil {
				return nil, err
			}
		}
		v, err := read()
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
			if err := login(ctx, c, conf); err != nil {
				return nil, err
			}
			v, err = read()
		}
		return Docs{"config": v}, err
	})
	from := []string{"config"}
	register(&Def{
		Slug: "photoprism", Name: "PhotoPrism", Apps: []string{"photoprism"}, Upstream: up("photoprism", "widget.js, proxy.js, component.jsx"),
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{optKey("App password", "Settings → Account → Apps and devices. Or a user below."), userInput, passInput},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/v1/session"},
		Fields: []Field{
			{Key: "albums", Label: "Albums", Format: FNumber, Default: true, From: from, Path: "count.albums"},
			{Key: "photos", Label: "Photos", Format: FNumber, Default: true, From: from, Path: "count.photos"},
			{Key: "videos", Label: "Videos", Format: FNumber, Default: true, From: from, Path: "count.videos"},
			{Key: "people", Label: "People", Format: FNumber, Default: true, From: from, Path: "count.people"},
		},
		Guide: Guide{
			Needs: "PhotoPrism's address and an app password (or a user name and password).",
			Steps: []string{"In PhotoPrism open Settings → Account → Apps and devices → Add, scope \"config\" or \"*\" with read access, and copy the password.",
				"With an app password Rackward signs in with no login at all."},
			ReadOnly: "With an app password Rackward sends only GET /api/v1/config. With a user name it also signs in once with POST /api/v1/session, and keeps that session between reads.",
			Failures: []string{"HTTP 401: the app password is wrong or expired.",
				"The login was refused: wrong user name or password."},
		},
	})
}
