// Widget "pyload", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/pyload/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine. pyLoad-ng is read with GET and an API key
// or basic auth; pyLoad 0.4 with its session login.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		// pyLoad-ng: GET with the key or basic auth.
		hdr := map[string]string{}
		if k := conf.In("key"); k != "" {
			hdr["X-API-Key"] = k
		} else if conf.In("username") != "" {
			hdr["Authorization"] = c.basicHeader(conf)
		}
		v, err := c.GetJSON(ctx, "/api/status_server", hdr)
		var se *httpx.StatusError
		if err == nil {
			return Docs{"status": v}, nil
		}
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized {
			return nil, errors.New("pyLoad refused the key or the username and password")
		}
		if !errors.As(err, &se) || se.Code != http.StatusNotFound {
			return nil, err
		}
		// pyLoad 0.4: a session from /api/login, then statusServer with it.
		status := func() ([]byte, error) {
			form := url.Values{"session": {c.Session["sid"]}}
			b, _, err := c.Do(ctx, http.MethodPost, "/api/statusServer", []byte(form.Encode()),
				map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, true)
			return b, err
		}
		login := func() error {
			form := url.Values{"username": {conf.In("username")}, "password": {conf.In("password")}}
			b, _, err := c.Do(ctx, http.MethodPost, "/api/login", []byte(form.Encode()),
				map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, true)
			if err != nil {
				return err
			}
			sid := strings.Trim(strings.TrimSpace(string(b)), `"`)
			if sid == "" || sid == "false" {
				return errors.New("pyLoad refused the username or password")
			}
			c.Session["sid"] = sid
			return nil
		}
		if c.Session["sid"] == "" {
			if err := login(); err != nil {
				return nil, err
			}
		}
		b, err := status()
		if errors.As(err, &se) && (se.Code == http.StatusForbidden || se.Code == http.StatusUnauthorized) {
			if err := login(); err != nil {
				return nil, err
			}
			b, err = status()
		}
		if err != nil {
			return nil, err
		}
		v, err = decode(b, "/api/statusServer")
		if err != nil {
			return nil, err
		}
		return Docs{"status": v}, nil
	})
	from := []string{"status"}
	register(&Def{
		Slug: "pyload", Name: "pyLoad", Apps: []string{"pyload"}, Upstream: up("pyload", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{{Name: "key", Label: "API key", Type: "password", Secret: true, Help: "pyLoad-ng only; or a username and password."},
			userInput, passInput},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/login", "POST /api/statusServer"},
		Fields: []Field{
			{Key: "speed", Label: "Speed", Format: FBitRate, Default: true, From: from, Value: byteRate("status", "speed")},
			{Key: "active", Label: "Active", Format: FNumber, Default: true, From: from, Path: "active"},
			{Key: "queue", Label: "Queue", Format: FNumber, Default: true, From: from, Path: "queue"},
			{Key: "total", Label: "Total", Format: FNumber, Default: true, From: from, Path: "total"},
		},
		Guide: Guide{
			Needs: "pyLoad's address, and an API key (pyLoad-ng) or a user's name and password.",
			Steps: []string{"pyLoad-ng: make an API key in the settings, or use a user with only the *status* permission.",
				"pyLoad 0.4: a user with only the *status* permission is enough."},
			ReadOnly: "Rackward sends GET requests to pyLoad-ng. With pyLoad 0.4 it sends two POSTs only: the login and statusServer, which reads the status. Anything else is refused before it leaves.",
			Failures: []string{"pyLoad refused the key or the username and password: check them.",
				"Not a JSON answer: the address points at another app or a proxy's login page."},
		},
	})
}
