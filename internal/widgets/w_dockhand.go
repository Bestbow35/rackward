// Widget "dockhand", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/dockhand/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the session is kept between reads.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	from := []string{"stats"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		var hdr map[string]string
		if k := conf.In("key"); k != "" {
			hdr = map[string]string{"Authorization": "Bearer " + k}
		}
		v, err := c.GetJSON(ctx, "/api/dashboard/stats", hdr)
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized && conf.In("key") == "" && conf.In("username") != "" {
			if _, _, lerr := c.PostJSON(ctx, "/api/auth/login", map[string]string{"username": conf.In("username"),
				"password": conf.In("password")}, nil); lerr != nil {
				return nil, errorText("the login was refused: check the username and password")
			}
			v, err = c.GetJSON(ctx, "/api/dashboard/stats", nil) // the session cookie
		}
		return Docs{"stats": v}, err
	})
	envs := func(d Docs, c *Conf) ([]map[string]any, error) {
		a, err := list(d, "stats", "")
		if err != nil {
			return nil, err
		}
		all := objs(a)
		want := c.In("environment")
		if want == "" {
			return all, nil
		}
		for _, e := range all {
			if strings.EqualFold(toString(e["name"]), want) || toString(e["id"]) == want {
				return []map[string]any{e}, nil
			}
		}
		return nil, errorText("environment " + want + " not found")
	}
	sum := func(path string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			es, err := envs(d, c)
			if err != nil {
				return nil, err
			}
			var s float64
			for _, e := range es {
				f, _ := num(get(Docs{"e": e}, "e", path))
				s += f
			}
			return s, nil
		}
	}
	avg := func(path string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			es, err := envs(d, c)
			if err != nil || len(es) == 0 {
				return 0.0, err
			}
			s, _ := sum(path)(d, c)
			return s.(float64) / float64(len(es)), nil
		}
	}
	register(&Def{
		Slug: "dockhand", Name: "Dockhand", Apps: []string{"dockhand"}, Upstream: up("dockhand", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{{Name: "key", Label: "API token", Type: "password", Secret: true, Help: "Or a username and password."},
			userInput, passInput, {Name: "environment", Label: "Environment", Type: "text", Help: "Optional: one environment's name or ID."}},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/auth/login"},
		Fields: []Field{
			{Key: "running", Label: "Running", Format: FNumber, Default: true, From: from, Value: sum("containers.running")},
			{Key: "stopped", Label: "Stopped", Format: FNumber, From: from, Value: func(d Docs, c *Conf) (any, error) {
				t, err := sum("containers.total")(d, c)
				if err != nil {
					return nil, err
				}
				r, _ := sum("containers.running")(d, c)
				return t.(float64) - r.(float64), nil
			}},
			{Key: "paused", Label: "Paused", Format: FNumber, From: from, Value: sum("containers.paused")},
			{Key: "pending_updates", Label: "Updates", Format: FNumber, From: from, Value: sum("containers.pendingUpdates")},
			{Key: "total", Label: "Total", Format: FNumber, Default: true, From: from, Value: sum("containers.total")},
			{Key: "cpu", Label: "CPU", Format: FPercent, Default: true, From: from, Value: avg("metrics.cpuPercent")},
			{Key: "memory", Label: "Memory", Format: FPercent, Default: true, From: from, Value: avg("metrics.memoryPercent")},
			{Key: "images", Label: "Images", Format: FNumber, From: from, Value: sum("images.total")},
			{Key: "volumes", Label: "Volumes", Format: FNumber, From: from, Value: sum("volumes.total")},
			{Key: "stacks", Label: "Stacks", Format: FText, From: from, Value: func(d Docs, c *Conf) (any, error) {
				r, err := sum("stacks.running")(d, c)
				if err != nil {
					return nil, err
				}
				t, _ := sum("stacks.total")(d, c)
				return ofTotal(r.(float64), t.(float64)), nil
			}},
			{Key: "events_today", Label: "Events today", Format: FNumber, From: from, Value: sum("events.today")},
		},
		Borrow: []Borrow{{From: "source", Kind: "dockhand", Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs:    "Dockhand's address and an API token, or a username and password.",
			Steps:    []string{"In Dockhand open Settings → API tokens and create one for a user with the viewer role."},
			ReadOnly: sessionReadOnly("Dockhand", "the login, when no token is set"),
			Failures: []string{"HTTP 401: wrong token, username or password.", "Environment not found: check its name in Dockhand."},
		},
	})
}
