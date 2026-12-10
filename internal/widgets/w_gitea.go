// Widget "gitea", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/gitea/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (counts from X-Total-Count).

package widgets

import (
	"context"
	"net/http"
	"strconv"
)

func init() {
	paths := map[string]string{
		"notifications": "/api/v1/notifications?limit=1",
		"issues":        "/api/v1/repos/issues/search?type=issues&limit=1",
		"pulls":         "/api/v1/repos/issues/search?type=pulls&limit=1",
		"repositories":  "/api/v1/repos/search?limit=1",
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, _ *Conf, need []string) (Docs, error) {
		docs := Docs{}
		for _, n := range need {
			_, h, err := c.Do(ctx, http.MethodGet, paths[n], nil, nil, false)
			if err != nil {
				return nil, err
			}
			total, err := strconv.ParseFloat(h.Get("X-Total-Count"), 64)
			if err != nil {
				return nil, errorText(n + ": no X-Total-Count in the answer (is this Gitea or Forgejo?)")
			}
			docs[n] = total
		}
		return docs, nil
	})
	f := func(key, label string) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: true, From: []string{key},
			Value: func(d Docs, _ *Conf) (any, error) { return d[key], nil }}
	}
	register(&Def{
		Slug: "gitea", Name: "Gitea / Forgejo", Apps: []string{"gitea", "forgejo"}, Upstream: up("gitea"),
		Auth:    Auth{Kind: AuthBearer},
		Inputs:  []Input{keyInput("Access token", "Settings → Applications → Generate token, with read scopes only.")},
		Adapter: adapter,
		Fields: []Field{f("notifications", "Notifications"), f("issues", "Issues"), f("pulls", "Pull requests"),
			f("repositories", "Repositories")},
		Guide: Guide{
			Needs: "Gitea's or Forgejo's address and an access token with read scopes.",
			Steps: []string{"Open Settings → Applications → Generate new token.",
				"Under permissions pick Read for issue, notification, repository and user, and No access for the rest."},
			ReadOnly: "The token's scopes are read only; Rackward also sends only GET requests with it.",
			Failures: []string{"HTTP 403: the token lacks a read scope.",
				"Counts are what the token's user can see."},
		},
	})
}
