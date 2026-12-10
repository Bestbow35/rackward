// Widget "authentik", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/authentik/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"time"
)

func init() {
	users := []string{"users"}
	register(&Def{
		Slug: "authentik", Name: "authentik", Apps: []string{"authentik"}, Upstream: up("authentik"),
		Auth:   Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("API token", "Directory → Tokens and App passwords: an API token for a user with view permissions only."), versionInput("2", "1", "2")},
		Adapter: AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
			paths := map[string]string{}
			for _, n := range need {
				switch {
				case n == "users":
					paths["users"] = "/api/v3/core/users/?page_size=1"
				case conf.In("version") == "1":
					paths["login"] = "/api/v3/events/events/per_month/?action=login"
					paths["login_failed"] = "/api/v3/events/events/per_month/?action=login_failed"
				default:
					paths["volume"] = "/api/v3/events/events/volume/?actions=login&actions=login_failed&actions=authorize_application&history_days=1"
				}
			}
			docs := Docs{}
			for n, p := range paths {
				v, err := c.GetJSON(ctx, p, nil)
				if err != nil {
					return nil, err
				}
				docs[n] = v
			}
			return docs, nil
		}),
		Fields: []Field{
			{Key: "users", Label: "Users", Format: FNumber, Default: true, From: users, Path: "pagination.count"},
			{Key: "loginsLast24H", Label: "Logins (24 h)", Format: FNumber, Default: true, From: []string{"events"}, Value: authentikEvents("login")},
			{Key: "failedLoginsLast24H", Label: "Failed (24 h)", Format: FNumber, Default: true, From: []string{"events"}, Value: authentikEvents("login_failed")},
			{Key: "authorizationsLast24H", Label: "Authorizations (24 h)", Format: FNumber, From: []string{"events"}, Value: authentikEvents("authorize_application")},
		},
		Guide: Guide{
			Needs: "authentik's address and an API token.",
			Steps: []string{"Make a user (rackward) and give it, through a role, only view permissions on users and events.",
				"Directory → Tokens and App passwords → Create: intent API, for that user; copy the key. Pick API version 1 for authentik before 2025.2."},
			ReadOnly: "A view-only user can't change anything; Rackward sends only GET requests.",
			Failures: []string{"HTTP 403: the token's user lacks view permission on users or events.",
				"Authorizations need API version 2."},
		},
	})
}

// authentikEvents counts one action in the last 24 hours: from the per-month
// lists (version 1) or the event volume (version 2).
func authentikEvents(action string) func(Docs, *Conf) (any, error) {
	return func(d Docs, c *Conf) (any, error) {
		if c.In("version") == "1" {
			if action == "authorize_application" {
				return nil, errNotOnVersion
			}
			a, err := list(d, action, "")
			if err != nil {
				return nil, err
			}
			since := float64(nowFunc().Add(-24 * time.Hour).UnixMilli())
			var s float64
			for _, m := range objs(a) {
				x, _ := num(m["x_cord"])
				y, _ := num(m["y_cord"])
				if x >= since {
					s += y
				}
			}
			return s, nil
		}
		a, err := list(d, "volume", "")
		if err != nil {
			return nil, err
		}
		var s float64
		for _, m := range objs(a) {
			if str(m, "action") == action {
				f, _ := num(m["count"])
				s += f
			}
		}
		return s, nil
	}
}
