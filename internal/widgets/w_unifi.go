// Widget "unifi", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/unifi/widget.js, proxy.js and component.jsx. Homepage is licensed
// under the GNU GPL v3.0; this is a changed version: rewritten in Go for
// Rackward's server-side engine; the console type is set (as the UniFi source
// does) instead of guessed, and the session is kept between reads.

package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		prefix, login := "/proxy/network", "/api/auth/login"
		if conf.In("flavor") == "controller" {
			prefix, login = "", "/api/login"
		}
		hdr := map[string]string{}
		if k := conf.In("key"); k != "" {
			hdr["X-API-KEY"] = k
		}
		read := func() (any, error) { return c.GetJSON(ctx, prefix+"/api/stat/sites", hdr) }
		v, err := read()
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden) && conf.In("key") == "" &&
			conf.In("username") != "" {
			if _, _, lerr := c.PostJSON(ctx, login, map[string]string{"username": conf.In("username"),
				"password": conf.In("password")}, nil); lerr != nil {
				return nil, lerr
			}
			v, err = read()
		}
		if err != nil {
			return nil, err
		}
		a, _ := Lookup(v, "data")
		sites, _ := a.([]any)
		want := conf.In("site")
		for _, s := range objs(sites) {
			if (want == "" && str(s, "name") == "default") || (want != "" && (str(s, "desc") == want || str(s, "name") == want)) {
				return Docs{"site": s}, nil
			}
		}
		if want == "" {
			want = "default"
		}
		return nil, errors.New("site " + want + " not found")
	})
	health := func(d Docs, sub string) map[string]any {
		a, _ := list(d, "site", "health")
		for _, h := range objs(a) {
			if str(h, "subsystem") == sub {
				return h
			}
		}
		return nil
	}
	shown := func(h map[string]any) bool { return h != nil && str(h, "status") != "unknown" }
	users := func(sub, key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			h := health(d, sub)
			if !shown(h) {
				return nil, nil
			}
			n, _ := num(h[key])
			return n, nil
		}
	}
	status := func(sub string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			h := health(d, sub)
			if !shown(h) {
				return nil, nil
			}
			return upDown(str(h, "status") == "ok"), nil
		}
	}
	from := []string{"site"}
	register(&Def{
		Slug: "unifi", Info: true, Name: "UniFi Network", Apps: []string{"unifi"}, Upstream: up("unifi", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{
			{Name: "flavor", Label: "Type", Type: "select", Options: []string{"unifi-os", "controller"}, Default: "unifi-os"},
			{Name: "site", Label: "Site", Type: "text", Help: "The site's name or description; empty = default."},
			userInput, passInput,
			{Name: "key", Label: "API key (instead of username + password)", Type: "password", Secret: true},
		},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/auth/login", "POST /api/login"},
		Fields: []Field{
			{Key: "uptime", Label: "Uptime", Format: FDuration, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					h := health(d, "wan")
					if h == nil {
						return nil, nil
					}
					u, ok := num(get(Docs{"h": h}, "h", "gw_system-stats.uptime"))
					if !ok {
						return nil, nil
					}
					return u, nil
				}},
			{Key: "wan", Label: "WAN", Format: FText, Default: true, From: from, Value: status("wan")},
			{Key: "lan_users", Label: "LAN users", Format: FNumber, Default: true, From: from, Value: users("lan", "num_user")},
			{Key: "wlan_users", Label: "WLAN users", Format: FNumber, Default: true, From: from, Value: users("wlan", "num_user")},
			{Key: "lan_devices", Label: "LAN devices", Format: FNumber, From: from, Value: users("lan", "num_adopted")},
			{Key: "wlan_devices", Label: "WLAN devices", Format: FNumber, From: from, Value: users("wlan", "num_adopted")},
			{Key: "lan", Label: "LAN", Format: FText, From: from, Value: status("lan")},
			{Key: "wlan", Label: "WLAN", Format: FText, From: from, Value: status("wlan")},
		},
		Borrow: []Borrow{{From: "source", Kind: "unifi", Inputs: map[string]string{"flavor": "flavor", "site": "site",
			"username": "username", "password": "password", "key": "api_key"}}},
		Guide: Guide{
			Needs: "The console's address and a local View Only account (or an API key). If UniFi is a source already, pick " +
				"*Use the UniFi Network source*.",
			Steps: []string{"UniFi OS: Admins & Users → Create New Admin → Restrict to local access only, role View Only for Network, MFA off.",
				"Or Integrations → Create API Key, and type it instead of the username and password."},
			ReadOnly: "A View Only admin can't change anything. Rackward sends GET requests, and one POST: the login (the session is kept).",
			Failures: []string{"HTTP 401 at login: wrong password, or MFA is on for that account.",
				"site … not found: type the site's name (default) or its description as UniFi shows it.",
				"HTTP 404: a self-hosted controller needs Type: controller."},
		},
	})
}
