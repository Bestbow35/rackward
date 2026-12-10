// Widget "wgeasy", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/wgeasy/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"strconv"
	"time"
)

func init() {
	from := []string{"clients"}
	register(&Def{
		Slug: "wgeasy", Name: "wg-easy", Apps: []string{"wg-easy"}, Upstream: up("wgeasy"),
		Auth: Auth{Kind: AuthBasic},
		Inputs: []Input{userInput, required(passInput), versionInput("2", "1", "2"),
			{Name: "threshold", Label: "Connected within (min)", Type: "number", Default: "2",
				Help: "A client counts as connected when its last handshake is this recent."}},
		Adapter: AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
			p, hdr := "/api/client", map[string]string(nil)
			if conf.In("version") == "1" {
				p = "/api/wireguard/client"
			}
			if conf.In("username") == "" {
				hdr = map[string]string{"Authorization": conf.In("password")} // wg-easy 14: the password as it is
			}
			v, err := c.GetJSON(ctx, p, hdr)
			return Docs{"clients": v}, err
		}),
		Fields: []Field{
			{Key: "connected", Label: "Connected", Format: FNumber, Default: true, From: from, Value: func(d Docs, c *Conf) (any, error) {
				mins, err := strconv.ParseFloat(defaultStr(c.In("threshold"), "2"), 64)
				if err != nil {
					mins = 2
				}
				now := nowFunc()
				return count("clients", "", func(m map[string]any) bool {
					t, err := time.Parse(time.RFC3339, str(m, "latestHandshakeAt"))
					return err == nil && now.Sub(t) < time.Duration(mins*float64(time.Minute))
				})(d, c)
			}},
			{Key: "enabled", Label: "Enabled", Format: FNumber, Default: true, From: from, Value: count("clients", "", func(m map[string]any) bool { return m["enabled"] == true })},
			{Key: "disabled", Label: "Disabled", Format: FNumber, From: from, Value: count("clients", "", func(m map[string]any) bool { return m["enabled"] != true })},
			{Key: "total", Label: "Total", Format: FNumber, Default: true, From: from, Value: count("clients", "", nil)},
		},
		Guide: Guide{
			Needs: "wg-easy's address (port 51821) and its admin login: username and password for version 15 (API version 2), the password alone for older ones.",
			Steps: []string{"Version 15 and newer: enter the admin username and password.",
				"Older releases (API version 1): leave the username empty and enter the PASSWORD set for the container."},
			ReadOnly: "wg-easy has no read-only users, so Rackward only ever sends GET for the client list (httpx refuses the rest).",
			Failures: []string{"HTTP 401: wrong username or password.", "HTTP 404: the API version doesn't match the release."},
		},
	})
}
