// Widget "flood", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/flood/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		v, err := c.GetJSON(ctx, "/api/torrents", nil)
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized {
			body := map[string]string{}
			if conf.In("username") != "" {
				body = map[string]string{"username": conf.In("username"), "password": conf.In("password")}
			}
			if _, _, err := c.PostJSON(ctx, "/api/auth/authenticate", body, nil); err != nil {
				return nil, err
			}
			v, err = c.GetJSON(ctx, "/api/torrents", nil)
		}
		if err != nil {
			return nil, err
		}
		return Docs{"torrents": v}, nil
	})
	torrents := func(d Docs) ([]torrent, error) {
		ts, ok := get(d, "torrents", "torrents").(map[string]any)
		if !ok {
			return nil, errorText("Flood sent no torrents")
		}
		var out []torrent
		for _, v := range ts {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			var status []string
			if a, ok := m["status"].([]any); ok {
				for _, s := range a {
					if s, ok := s.(string); ok {
						status = append(status, s)
					}
				}
			}
			p, _ := num(m["percentComplete"])
			dl, _ := num(m["downRate"])
			ul, _ := num(m["upRate"])
			eta, _ := num(m["eta"])
			state := "stopped"
			if len(status) > 0 {
				state = status[0]
			}
			out = append(out, torrent{name: str(m, "name"), state: state, progress: p, down: dl, up: ul, eta: eta,
				done: slices.Contains(status, "complete"), leeching: slices.Contains(status, "downloading")})
		}
		return out, nil
	}
	register(&Def{
		Slug: "flood", Name: "Flood", Apps: []string{"flood"}, Upstream: up("flood", "widget.js", "proxy.js", "component.jsx"),
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{userInput, passInput},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/auth/authenticate"},
		Fields:     torrentFields([]string{"torrents"}, torrents, true),
		Guide: Guide{
			Needs:    "Flood's address, and a Flood user's name and password (empty when Flood runs with auth none).",
			Steps:    []string{"Make a Flood user for Rackward, or use yours: Flood has no read-only users."},
			ReadOnly: sessionReadOnly("Flood", "the login"),
			Failures: []string{"HTTP 401 after the login: the username or password is wrong.",
				"Not a JSON answer: the address points at another app or a proxy's login page."},
		},
	})
}
