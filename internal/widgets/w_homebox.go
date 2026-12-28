// Widget "homebox", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/homebox/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the login is kept between reads.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	login := func(ctx context.Context, c *Client, conf *Conf) error {
		form := url.Values{"username": {conf.In("username")}, "password": {conf.In("password")}}
		b, _, err := c.Do(ctx, http.MethodPost, "/api/v1/users/login", []byte(form.Encode()),
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, true)
		if err != nil {
			var se *httpx.StatusError
			if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden || se.Code == http.StatusBadRequest) {
				return errorText("the login was refused: check the e-mail and password")
			}
			return err
		}
		v, err := decode(b, "/api/v1/users/login")
		if err != nil {
			return err
		}
		tok, _ := get(Docs{"v": v}, "v", "token").(string)
		if tok == "" {
			return errorText("the login gave no token")
		}
		c.Session["token"] = tok
		return nil
	}
	paths := map[string]string{"stats": "/api/v1/groups/statistics", "group": "/api/v1/groups"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		read := func() (Docs, error) {
			docs := Docs{}
			for _, n := range need {
				v, err := c.GetJSON(ctx, paths[n], map[string]string{"Authorization": c.Session["token"]})
				if err != nil {
					return nil, err
				}
				docs[n] = v
			}
			return docs, nil
		}
		if c.Session["token"] == "" {
			if err := login(ctx, c, conf); err != nil {
				return nil, err
			}
		}
		docs, err := read()
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
			if err := login(ctx, c, conf); err != nil {
				return nil, err
			}
			docs, err = read()
		}
		return docs, err
	})
	from := []string{"stats"}
	f := func(key, label, path string, def bool) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: def, From: from, Path: path}
	}
	register(&Def{
		Slug: "homebox", Name: "Homebox", Apps: []string{"homebox"}, Upstream: up("homebox", "widget.js, proxy.js, component.jsx"),
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{required(Input{Name: "username", Label: "E-mail", Type: "text"}), required(passInput)},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/v1/users/login"},
		Fields: []Field{
			f("items", "Items", "totalItems", true),
			f("totalWithWarranty", "With warranty", "totalWithWarranty", false),
			f("locations", "Locations", "totalLocations", true),
			{Key: "labels", Label: "Labels", Format: FNumber, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				if n, ok := num(get(d, "stats", "totalTags")); ok { // what newer versions call them
					return n, nil
				}
				return getNum(d, "stats", "totalLabels")
			}},
			f("users", "Users", "totalUsers", false),
			{Key: "totalValue", Label: "Total value", Format: FText, Default: true, From: []string{"stats", "group"}, Value: func(d Docs, _ *Conf) (any, error) {
				v, err := getNum(d, "stats", "totalItemPrice")
				if err != nil {
					return nil, err
				}
				cur, _ := get(d, "group", "currency").(string)
				return money(v, cur), nil
			}},
		},
		Guide: Guide{
			Needs:    "Homebox's address and an account's e-mail and password.",
			Steps:    []string{"Use an account of the group whose numbers you want (Homebox has no read-only role: a separate account is safest)."},
			ReadOnly: sessionReadOnly("Homebox", "POST /api/v1/users/login"),
			Failures: []string{"The login was refused: wrong e-mail or password."},
		},
	})
}
