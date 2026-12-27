// Widget "paperlessngx", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/paperlessngx/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"net/http"
)

func init() {
	from := []string{"stats"}
	register(&Def{
		Slug: "paperlessngx", Name: "Paperless-ngx", Apps: []string{"paperless"}, Upstream: up("paperlessngx"),
		Inputs: []Input{optKey("API token", "Your profile → API auth token. Or a user below."), userInput, passInput},
		Adapter: gets(map[string]func(*Conf) string{"stats": fixed("/api/statistics/?format=json")},
			keyOrBasic("Authorization", "Token ")),
		Version: func(ctx context.Context, c *Client, conf *Conf) (string, error) { // a header of every answer to a user
			_, h, err := c.Do(ctx, http.MethodGet, "/api/statistics/?format=json", nil, keyOrBasic("Authorization", "Token ")(conf), false)
			return h.Get("X-Version"), err
		},
		Fields: []Field{
			{Key: "inbox", Label: "Inbox", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				v := get(d, "stats", "documents_inbox")
				if v == nil {
					return nil, errAbsent // no inbox tag
				}
				return v, nil
			}},
			{Key: "total", Label: "Documents", Format: FNumber, Default: true, From: from, Path: "documents_total"},
		},
		Guide: Guide{
			Needs: "Paperless-ngx's address and an API token (or a user name and password).",
			Steps: []string{"In Paperless open your profile (top right) → API Auth Token, generate one and copy it.",
				"For a token that only reads, make a user with view permissions only and use its token."},
			ReadOnly: "Rackward sends only GET /api/statistics/ (its answer also names the version).",
			Failures: []string{"HTTP 401: wrong token.", "No Inbox block: no tag is marked as the inbox tag."},
		},
	})
}
