// Widget "pihole", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/pihole/widget.js, proxy.js and component.jsx. Homepage is licensed
// under the GNU GPL v3.0; this is a changed version: rewritten in Go for
// Rackward's server-side engine; the v6 session is kept between reads.

package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		if conf.In("version") == "5" {
			v, err := c.GetJSON(ctx, "/admin/api.php?summaryRaw&auth="+urlQuery(conf.In("key")), nil)
			if err != nil {
				return nil, err
			}
			return Docs{"summary": map[string]any{
				"queries": get(Docs{"v": v}, "v", "dns_queries_today"), "blocked": get(Docs{"v": v}, "v", "ads_blocked_today"),
				"percent": get(Docs{"v": v}, "v", "ads_percentage_today"), "gravity": get(Docs{"v": v}, "v", "domains_being_blocked")}}, nil
		}
		v, err := piholeGet(ctx, c, conf)
		if err != nil {
			return nil, err
		}
		d := Docs{"v": v}
		return Docs{"summary": map[string]any{
			"queries": get(d, "v", "queries.total"), "blocked": get(d, "v", "queries.blocked"),
			"percent": get(d, "v", "queries.percent_blocked"), "gravity": get(d, "v", "gravity.domains_being_blocked")}}, nil
	})
	from := []string{"summary"}
	register(&Def{
		Slug: "pihole", Name: "Pi-hole", Apps: []string{"pihole"}, Upstream: up("pihole", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{
			{Name: "key", Label: "App password", Type: "password", Secret: true,
				Help: "v6: Settings → Web interface / API → Configure app password. v5: the API token. Empty if Pi-hole has no password."},
			{Name: "version", Label: "Version", Type: "select", Options: []string{"6", "5"}, Default: "6"},
		},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/auth"},
		Fields: []Field{
			{Key: "queries", Label: "Queries", Format: FNumber, Default: true, From: from, Value: pathNum("summary", "queries")},
			{Key: "blocked", Label: "Blocked", Format: FNumber, Default: true, From: from, Value: pathNum("summary", "blocked")},
			{Key: "blocked_percent", Label: "Blocked %", Format: FPercent, Default: true, From: from, Value: pathNum("summary", "percent")},
			{Key: "gravity", Label: "Gravity", Format: FNumber, Default: true, From: from, Value: pathNum("summary", "gravity")},
		},
		Borrow: []Borrow{{From: "source", Kind: "pihole", Inputs: map[string]string{"key": "password"}}},
		Guide: Guide{
			Needs: "Pi-hole's address and an app password (v6). If Pi-hole is a source already, pick *Use the Pi-hole source*.",
			Steps: []string{"Pi-hole v6: Settings → Web interface / API → Expert → Configure app password; copy it.",
				"Pi-hole v5: Settings → API → Show API token."},
			ReadOnly: "Rackward logs in (one POST to /api/auth, the session is kept) and reads the summary with GET. " +
				"Pi-hole's app password could change settings, but nothing else is ever sent.",
			Failures: []string{"HTTP 401 at /api/auth: wrong app password.",
				"Pi-hole runs out of API seats: other tools that log in every read use them up; Rackward keeps one session."},
		},
	})
}

// piholeGet reads the v6 summary, logging in first when there's a password
// and again once if the session expired.
func piholeGet(ctx context.Context, c *Client, conf *Conf) (any, error) {
	read := func() (any, error) {
		h := map[string]string{}
		if sid := c.Session["sid"]; sid != "" {
			h["X-FTL-SID"] = sid
		}
		return c.GetJSON(ctx, "/api/stats/summary", h)
	}
	if c.Session["sid"] == "" && conf.In("key") != "" {
		if err := piholeLogin(ctx, c, conf.In("key")); err != nil {
			return nil, err
		}
	}
	v, err := read()
	var se *httpx.StatusError
	if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) && conf.In("key") != "" {
		if err := piholeLogin(ctx, c, conf.In("key")); err != nil {
			return nil, err
		}
		v, err = read()
	}
	return v, err
}

func piholeLogin(ctx context.Context, c *Client, pass string) error {
	delete(c.Session, "sid")
	v, _, err := c.PostJSON(ctx, "/api/auth", map[string]string{"password": pass}, nil)
	if err != nil {
		return err
	}
	sid, _ := get(Docs{"v": v}, "v", "session.sid").(string)
	if sid == "" {
		return errors.New("pi-hole refused the app password")
	}
	c.Session["sid"] = sid
	return nil
}
