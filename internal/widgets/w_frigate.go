// Widget "frigate", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/frigate/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; recent events as a list.

package widgets

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		docs := Docs{}
		for _, n := range need {
			p := map[string]string{"stats": "/api/stats", "events": "/api/events?limit=5"}[n]
			v, err := c.GetJSON(ctx, p, nil)
			var se *httpx.StatusError
			if errors.As(err, &se) && se.Code == http.StatusUnauthorized && conf.In("username") != "" {
				if _, _, lerr := c.PostJSON(ctx, "/api/login", map[string]string{"user": conf.In("username"),
					"password": conf.In("password")}, nil); lerr != nil {
					return nil, errorText("the login was refused: check the username and password")
				}
				v, err = c.GetJSON(ctx, p, nil) // with the session cookie
			}
			if err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
	stats := []string{"stats"}
	register(&Def{
		Slug: "frigate", Name: "Frigate", Apps: []string{"frigate"}, Upstream: up("frigate", "widget.js", "proxy.js", "component.jsx"),
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{userInput, passInput},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/login"},
		Fields: []Field{
			{Key: "cameras", Label: "Cameras", Format: FNumber, Default: true, From: stats, Value: func(d Docs, _ *Conf) (any, error) {
				m, _ := get(d, "stats", "cameras").(map[string]any)
				return float64(len(m)), nil
			}},
			{Key: "uptime", Label: "Uptime", Format: FDuration, Default: true, From: stats, Path: "service.uptime"},
			{Key: "version", Label: "Version", Format: FText, Default: true, From: stats, Path: "service.version"},
			{Key: "events", Label: "Recent events", Format: FList, From: []string{"events"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := list(d, "events", "")
				if err != nil {
					return nil, err
				}
				items := []Item{}
				for _, e := range objs(a) {
					score, _ := num(get(Docs{"e": e}, "e", "data.score"))
					at, _ := num(e["start_time"])
					items = append(items, Item{Title: fmt.Sprintf("%s (%s %.0f %%)", str(e, "camera"), str(e, "label"), score*100),
						Sub: time.Unix(int64(at), 0).UTC().Format("2006-01-02 15:04 UTC")})
				}
				return items, nil
			}},
		},
		Guide: Guide{
			Needs:    "Frigate's address: port 5000 (no login) or 8971 with a user's name and password.",
			Steps:    []string{"On port 8971, add a user with the viewer role in Frigate's settings (Users) and enter it here."},
			ReadOnly: sessionReadOnly("Frigate", "the login, on port 8971") + " A viewer can't change cameras or settings.",
			Failures: []string{"HTTP 401: the login is on and the user is missing or wrong.", "No cameras: Frigate's config has none enabled."},
		},
	})
}
