// Widget "medusa", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/medusa/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine. Medusa's v1 API takes the key in the path, so errors are
// shown with the key hidden.

package widgets

import (
	"context"
	"net/url"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		key := conf.In("key")
		cmds := map[string]string{"stats": "shows.stats", "future": "future"}
		docs := Docs{}
		for _, n := range need {
			v, err := c.GetJSON(ctx, "/api/v1/"+url.PathEscape(key)+"/?cmd="+cmds[n], nil)
			if err != nil {
				return nil, redact(err, key, url.PathEscape(key))
			}
			if r, _ := get(Docs{"v": v}, "v", "result").(string); r != "" && r != "success" {
				msg, _ := get(Docs{"v": v}, "v", "message").(string)
				return nil, errorText("Medusa: " + defaultStr(msg, r))
			}
			docs[n] = v
		}
		return docs, nil
	})
	register(&Def{
		Slug: "medusa", Name: "Medusa", Apps: []string{"medusa"}, Upstream: up("medusa"),
		Auth:    Auth{Kind: AuthSession},
		Inputs:  []Input{keyInput("API key", "Settings → General → Interface → API key.")},
		Adapter: adapter,
		Fields: []Field{
			{Key: "wanted", Label: "Wanted", Format: FNumber, Default: true, From: []string{"future"},
				Value: func(d Docs, _ *Conf) (any, error) {
					n := 0
					for _, k := range []string{"later", "missed", "soon", "today"} {
						a, _ := get(d, "future", "data."+k).([]any)
						n += len(a)
					}
					return float64(n), nil
				}},
			{Key: "queued", Label: "Queued", Format: FNumber, Default: true, From: []string{"stats"}, Path: "data.ep_snatched"},
			{Key: "series", Label: "Series", Format: FNumber, Default: true, From: []string{"stats"}, Path: "data.shows_active"},
		},
		Guide: Guide{
			Needs: "Medusa's address and its API key.",
			Steps: []string{"In Medusa open Settings → General → Interface and copy (or generate) the API key.",
				"Medusa has one key: Rackward only asks it for shows.stats and future."},
			ReadOnly: "Rackward sends only GET requests to Medusa, and only the shows.stats and future commands (httpx refuses anything else before it leaves).",
			Failures: []string{"Medusa: WRONG API KEY (or HTTP 401): the key was regenerated; copy it again.",
				"Not a JSON answer: the address points at another app or a proxy's login page."},
		},
	})
}
