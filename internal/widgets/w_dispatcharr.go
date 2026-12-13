// Widget "dispatcharr", ported from gethomepage/homepage v2.9.1
// (HOMEPAGE_REF): src/widgets/dispatcharr/widget.js, proxy.js and
// component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine, the
// active streams as a list.

package widgets

import (
	"context"
	"fmt"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		login := func() (string, error) {
			return loginToken(ctx, c, "/api/accounts/token/",
				map[string]string{"username": conf.In("username"), "password": conf.In("password")}, "access")
		}
		return bearerSession(ctx, c, login, map[string]string{"channels": "/api/channels/channels/", "streams": "/proxy/ts/status"})
	})
	register(&Def{
		Slug: "dispatcharr", Name: "Dispatcharr", Apps: []string{"dispatcharr"}, Upstream: up("dispatcharr", "widget.js", "proxy.js", "component.jsx"),
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{required(userInput), required(passInput)},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/accounts/token/"},
		Fields: []Field{
			{Key: "channels", Label: "Channels", Format: FNumber, Default: true, From: []string{"channels"}, Value: lenOf("channels", "")},
			{Key: "streams", Label: "Streams", Format: FNumber, Default: true, From: []string{"streams"}, Value: numOr0("streams", "count")},
			{Key: "activeStreams", Label: "Active streams", Format: FList, From: []string{"streams"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, _ := get(d, "streams", "channels").([]any)
					items := []Item{}
					for _, m := range objs(a) {
						title := str(m, "channel_name")
						if title == "" {
							title = str(m, "stream_name")
						}
						clients, _ := m["clients"].([]any)
						items = append(items, Item{Title: title,
							Sub: joinSub(fmt.Sprintf("%d clients", len(clients)), toString(defaultAny(m["avg_bitrate"])))})
					}
					return items, nil
				}},
		},
		Guide: Guide{
			Needs:    "Dispatcharr's address and a user's name and password.",
			Steps:    []string{"Make a Dispatcharr user for Rackward, or use an existing one, and type its name and password here."},
			ReadOnly: sessionReadOnly("Dispatcharr", "the login that returns a token"),
			Failures: []string{"The login was refused: check the username and password.",
				"Not a JSON answer: the address points at another app or a proxy's login page."},
		},
	})
}

// defaultAny is "" for a missing value.
func defaultAny(v any) any {
	if v == nil {
		return ""
	}
	return v
}
