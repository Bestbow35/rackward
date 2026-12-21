// Widget "audiobookshelf", ported from gethomepage/homepage v2.9.1
// (HOMEPAGE_REF): src/widgets/audiobookshelf/widget.js, proxy.js and
// component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"net/url"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		v, err := c.GetJSON(ctx, "/api/libraries", nil)
		if err != nil {
			return nil, err
		}
		libs, _ := get(Docs{"v": v}, "v", "libraries").([]any)
		out := []any{}
		for _, l := range objs(libs) {
			id := str(l, "id")
			if id == "" {
				continue
			}
			st, err := c.GetJSON(ctx, "/api/libraries/"+url.PathEscape(id)+"/stats", nil)
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{"mediaType": str(l, "mediaType"), "stats": st})
		}
		return Docs{"libraries": out}, nil
	})
	sum := func(kind, key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "libraries", "")
			if err != nil {
				return nil, err
			}
			var s float64
			for _, m := range objs(a) {
				if str(m, "mediaType") == kind {
					f, _ := num(get(Docs{"m": m}, "m", "stats."+key))
					s += f
				}
			}
			return s, nil
		}
	}
	from := []string{"libraries"}
	register(&Def{
		Slug: "audiobookshelf", Name: "Audiobookshelf", Apps: []string{"audiobookshelf"},
		Upstream: up("audiobookshelf", "widget.js", "proxy.js", "component.jsx"),
		Auth:     Auth{Kind: AuthBearer},
		Borrow:   []Borrow{{From: "media", Kind: "audiobookshelf", Inputs: map[string]string{"key": "api_key"}}},
		Inputs:   []Input{keyInput("API token", "Settings → Users → your user → API token, or an API key.")},
		Adapter:  adapter,
		Fields: []Field{
			{Key: "podcasts", Label: "Podcasts", Format: FNumber, Default: true, From: from, Value: sum("podcast", "totalItems")},
			{Key: "podcastsDuration", Label: "Podcast hours", Format: FDuration, Default: true, From: from, Value: sum("podcast", "totalDuration")},
			{Key: "books", Label: "Books", Format: FNumber, Default: true, From: from, Value: sum("book", "totalItems")},
			{Key: "booksDuration", Label: "Book hours", Format: FDuration, Default: true, From: from, Value: sum("book", "totalDuration")},
		},
		Guide: Guide{
			Needs: "Audiobookshelf's address and an API token.",
			Steps: []string{"In Audiobookshelf open Settings → API Keys and make a key for a user who can see the libraries (or copy a user's API token).",
				"A user without upload, update or delete rights is enough."},
			ReadOnly: "Rackward sends only GET requests to Audiobookshelf (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401: the token is wrong or expired.",
				"Fewer items than expected: the user can't see every library."},
		},
	})
}
