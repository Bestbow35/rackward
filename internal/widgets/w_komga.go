// Widget "komga", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/komga/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine; it asks for one item per page, as only
// the totals are shown.

package widgets

import (
	"context"
	"net/http"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		hdr := map[string]string{}
		if conf.In("username") != "" && conf.In("password") != "" {
			hdr["Authorization"] = c.basicHeader(conf)
		} else if conf.In("key") != "" {
			hdr["X-API-Key"] = conf.In("key")
		}
		docs := Docs{}
		libs, err := c.GetJSON(ctx, "/api/v1/libraries", hdr)
		if err != nil {
			return nil, err
		}
		docs["libraries"] = libs
		for _, n := range []string{"series", "books"} {
			var v any
			if conf.In("version") == "2" {
				b, _, err := c.Do(ctx, http.MethodPost, "/api/v1/"+n+"/list?size=1", []byte("{}"), hdr, true)
				if err != nil {
					return nil, err
				}
				if v, err = decode(b, "/api/v1/"+n+"/list"); err != nil {
					return nil, err
				}
			} else if v, err = c.GetJSON(ctx, "/api/v1/"+n+"?size=1", hdr); err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
	register(&Def{
		Slug: "komga", Name: "Komga", Apps: []string{"komga"}, Upstream: up("komga", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{{Name: "key", Label: "API key", Type: "password", Secret: true, Help: "Account settings → API keys; or a username and password."},
			userInput, passInput,
			{Name: "version", Label: "API", Type: "select", Options: []string{"1", "2"}, Default: "1",
				Help: "2 for Komga 1.20 and later, which list series and books with a search request."}},
		Adapter:   adapter,
		AllowBody: []string{"POST /api/v1/series/list {}", "POST /api/v1/books/list {}"},
		Fields: []Field{
			{Key: "libraries", Label: "Libraries", Format: FNumber, Default: true, From: []string{"libraries"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "libraries", "")
					if err != nil {
						return nil, err
					}
					return countWhere(a, func(m map[string]any) bool { return !truthy(m["unavailable"]) }), nil
				}},
			{Key: "series", Label: "Series", Format: FNumber, Default: true, From: []string{"series"}, Path: "totalElements"},
			{Key: "books", Label: "Books", Format: FNumber, Default: true, From: []string{"books"}, Path: "totalElements"},
		},
		Guide: Guide{
			Needs: "Komga's address, and an API key or a user's name and password.",
			Steps: []string{"An API key is best: Account settings → API keys.",
				"Otherwise make a user without the admin role and type its name and password here.",
				"Komga 1.20 and later: choose API 2."},
			ReadOnly: "Rackward sends GET requests to Komga; with API 2 also POST series/list and books/list with an empty search ({}), which only read. Any other request is refused before it leaves.",
			Failures: []string{"HTTP 401: the key or the password is wrong.",
				"HTTP 404 or 405 on series: choose the other API version."},
		},
	})
}
