// Widget "jackett", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/jackett/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine.

package widgets

import (
	"context"
	"net/http"
	"net/url"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		if pw := conf.In("password"); pw != "" {
			// The admin password form sets a cookie (kept in the client's jar).
			form := url.Values{"password": {pw}}
			if _, _, err := c.Do(ctx, http.MethodPost, "/UI/Dashboard", []byte(form.Encode()),
				map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, true); err != nil {
				return nil, err
			}
		}
		v, err := c.GetJSON(ctx, "/api/v2.0/indexers?configured=true", nil)
		if err != nil {
			return nil, err
		}
		return Docs{"indexers": v}, nil
	})
	from := []string{"indexers"}
	register(&Def{
		Slug: "jackett", Name: "Jackett", Apps: []string{"jackett"}, Upstream: up("jackett", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthQuery, Name: "apikey"},
		Inputs: []Input{keyInput("API key", "At the top of Jackett's dashboard."),
			{Name: "password", Label: "Admin password", Type: "password", Secret: true, Help: "Only if Jackett has an admin password."}},
		Adapter:    adapter,
		AllowWrite: []string{"POST /UI/Dashboard"},
		Fields: []Field{
			{Key: "configured", Label: "Configured", Format: FNumber, Default: true, From: from, Value: lenOf("indexers", "")},
			{Key: "errored", Label: "Errored", Format: FNumber, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "indexers", "")
					if err != nil {
						return nil, err
					}
					return countWhere(a, func(m map[string]any) bool { return truthy(m["last_error"]) }), nil
				}},
		},
		Guide: Guide{
			Needs: "Jackett's address and its API key; the admin password too if Jackett has one.",
			Steps: []string{"Copy the API key from the top of Jackett's dashboard.",
				"If Jackett asks for an admin password in the browser, type it here as well: the indexer list needs it."},
			ReadOnly: sessionReadOnly("Jackett", "the admin password form, when there is a password"),
			Failures: []string{"Not a JSON answer: the admin password is missing or wrong (Jackett sent its login page).",
				"HTTP 401: the API key is wrong."},
		},
	})
}
