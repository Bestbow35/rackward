// Widget "unifi_drive", ported from gethomepage/homepage v2.9.1
// (HOMEPAGE_REF): src/widgets/unifi_drive/widget.js, proxy.js and
// component.jsx, and src/utils/proxy/handlers/unifi.js. Homepage is licensed
// under the GNU GPL v3.0; this is a changed version: rewritten in Go for
// Rackward's server-side engine; the session is kept between reads.

package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		const path = "/proxy/drive/api/v2/storage"
		v, err := c.GetJSON(ctx, path, nil)
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) {
			hdr := map[string]string{}
			if _, h, gerr := c.Do(ctx, http.MethodGet, "/", nil, map[string]string{"Accept": "text/html"}, true); gerr == nil {
				if t := h.Get("X-Csrf-Token"); t != "" {
					hdr["X-CSRF-Token"] = t
				}
			}
			if _, _, lerr := c.PostJSON(ctx, "/api/auth/login", map[string]any{"username": conf.In("username"),
				"password": conf.In("password"), "remember": true}, hdr); lerr != nil {
				return nil, errorText("the login was refused: check the username and password")
			}
			v, err = c.GetJSON(ctx, path, nil)
		}
		return Docs{"storage": v}, err
	})
	from := []string{"storage"}
	pools := func(d Docs) ([]map[string]any, error) {
		a, _ := get(d, "storage", "pools").([]any)
		ps := objs(a)
		if len(ps) == 0 {
			return nil, errorText("UniFi Drive has no storage pools")
		}
		return ps, nil
	}
	sum := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			ps, err := pools(d)
			if err != nil {
				return nil, err
			}
			var s float64
			for _, p := range ps {
				f, _ := num(p[key])
				s += f
			}
			return s, nil
		}
	}
	register(&Def{
		Slug: "unifi_drive", Name: "UniFi Drive", Apps: []string{"unifi"}, Upstream: up("unifi_drive", "widget.js", "proxy.js", "component.jsx") +
			"; src/utils/proxy/handlers/unifi.js",
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{required(userInput), required(passInput)},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/auth/login"},
		Fields: []Field{
			{Key: "total", Label: "Total", Format: FBytes, Default: true, From: from, Value: sum("capacity")},
			{Key: "used", Label: "Used", Format: FBytes, Default: true, From: from, Value: sum("usage")},
			{Key: "available", Label: "Free", Format: FBytes, Default: true, From: from, Value: func(d Docs, c *Conf) (any, error) {
				t, err := sum("capacity")(d, c)
				if err != nil {
					return nil, err
				}
				u, _ := sum("usage")(d, c)
				return max(0, t.(float64)-u.(float64)), nil
			}},
			{Key: "status", Label: "Status", Format: FText, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				ps, err := pools(d)
				if err != nil {
					return nil, err
				}
				st := str(ps[0], "status")
				for _, p := range ps {
					if str(p, "status") == "degraded" {
						st = "degraded"
					}
				}
				switch st {
				case "fullyOperational", "noDataProtectionYet":
					return "Healthy", nil
				case "degraded":
					return "Degraded", nil
				}
				return st, nil
			}},
		},
		Borrow: []Borrow{{From: "source", Kind: "unifi_drive", Inputs: map[string]string{"username": "username", "password": "password"}}},
		Guide: Guide{
			Needs:    "The UniFi console's address (the UNAS or Cloud Key that runs Drive) and a local user's name and password. If the NAS is a source already, pick *Use the UniFi NAS (UNAS) source*.",
			Steps:    []string{"In UniFi OS open Admins & Users → Add admin: a local-only account with View Only access to Drive."},
			ReadOnly: sessionReadOnly("the UniFi console", "the login") + " A View Only admin can't change shares or pools.",
			Failures: []string{"The login was refused: wrong password, or the account needs MFA (use a local account without it).",
				"HTTP 404: the console doesn't run UniFi Drive."},
		},
	})
}
