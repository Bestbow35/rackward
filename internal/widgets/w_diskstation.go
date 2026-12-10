// Widget "diskstation", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/diskstation/widget.js and component.jsx, and the Synology sign-in
// of src/utils/proxy/handlers/synology.js. Homepage is licensed under the GNU
// GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine (the login is a POST, so the password isn't in a URL);
// with the Synology source borrowed, volumes come from what Rackward holds.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

func init() {
	reads := map[string]string{
		"system_info":    "api=SYNO.Core.System&version=1&method=info",
		"system_storage": "api=SYNO.Core.System&version=1&method=info&type=storage",
		"utilization":    "api=SYNO.Core.System.Utilization&version=1&method=get",
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		sid, err := synoLogin(ctx, c, conf)
		if err != nil {
			return nil, err
		}
		defer func() {
			_, _, _ = c.Do(context.WithoutCancel(ctx), http.MethodGet, "/webapi/auth.cgi?api=SYNO.API.Auth&version=6&method=logout&session=rackward&_sid="+url.QueryEscape(sid), nil, nil, true)
		}()
		docs := Docs{}
		for _, n := range need {
			v, err := c.GetJSON(ctx, "/webapi/entry.cgi?"+reads[n]+"&_sid="+url.QueryEscape(sid), nil)
			if err != nil {
				return nil, err
			}
			if ok, _ := get(Docs{"v": v}, "v", "success").(bool); !ok {
				code, _ := num(get(Docs{"v": v}, "v", "error.code"))
				return nil, errors.New("DSM refused " + n + " (error " + itoa(int(code)) + ")")
			}
			docs[n] = v
		}
		return docs, nil
	})
	volume := func(d Docs, c *Conf) (map[string]any, error) {
		a, err := list(d, "system_storage", "data.vol_info")
		if err != nil {
			return nil, err
		}
		for _, m := range objs(a) {
			if c.In("volume") == "" || str(m, "name") == c.In("volume") {
				return m, nil
			}
		}
		return nil, errors.New("no volume " + c.In("volume"))
	}
	register(&Def{
		Slug: "diskstation", Name: "Synology DiskStation", Apps: []string{"synology"},
		Upstream: up("diskstation", "widget.js", "component.jsx") + "; src/utils/proxy/handlers/synology.js",
		Auth:     Auth{Kind: AuthSession},
		Inputs: []Input{required(userInput), required(passInput),
			{Name: "volume", Label: "Volume", Type: "text", Help: "The volume whose free space is shown (volume_1); empty = the first."}},
		Adapter:    adapter,
		AllowWrite: []string{"POST /webapi/auth.cgi"},
		Fields: []Field{
			{Key: "uptime", Label: "Uptime", Format: FDuration, Default: true, From: []string{"system_info"},
				Value: func(d Docs, _ *Conf) (any, error) {
					s, _ := get(d, "system_info", "data.up_time").(string)
					return hms(s)
				}},
			{Key: "volumeAvailable", Label: "Free", Format: FBytes, Default: true, From: []string{"system_storage"},
				Value: func(d Docs, c *Conf) (any, error) {
					v, err := volume(d, c)
					if err != nil {
						return nil, err
					}
					u, _ := num(v["used_size"])
					t, _ := num(v["total_size"])
					return t - u, nil
				}},
			{Key: "cpu", Label: "CPU", Format: FPercent, Default: true, From: []string{"utilization"},
				Value: func(d Docs, _ *Conf) (any, error) {
					u, err := getNum(d, "utilization", "data.cpu.user_load")
					if err != nil {
						return nil, err
					}
					s, err := getNum(d, "utilization", "data.cpu.system_load")
					return u + s, err
				}},
			{Key: "mem", Label: "Memory", Format: FPercent, Default: true, From: []string{"utilization"},
				Value: func(d Docs, _ *Conf) (any, error) {
					if r, ok := num(get(d, "utilization", "data.memory.real_usage")); ok {
						return r, nil
					}
					av, _ := getNum(d, "utilization", "data.memory.avail_real")
					ca, _ := getNum(d, "utilization", "data.memory.cached")
					t, err := getNum(d, "utilization", "data.memory.total_real")
					if err != nil {
						return nil, err
					}
					return 100 - pct(av+ca, t), nil
				}},
			{Key: "volumes", Label: "Volumes", Format: FList, From: []string{"system_storage"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "system_storage", "data.vol_info")
					if err != nil {
						return nil, err
					}
					items := []Item{}
					for _, m := range objs(a) {
						u, _ := num(m["used_size"])
						t, _ := num(m["total_size"])
						p := pct(u, t)
						items = append(items, Item{Title: str(m, "name"), Sub: str(m, "status"), Progress: &p})
					}
					return items, nil
				},
				StoreFrom: []string{DocPools}, StoreValue: poolList},
		},
		Borrow: []Borrow{{From: "source", Kind: "synology", Store: true, Inputs: map[string]string{"username": "username", "password": "password"}}},
		Guide: Guide{
			Needs: "DSM's address (5001 for HTTPS) and a user's name and password. If the NAS is a source already, pick " +
				"*Use the Synology source*: volumes then come from what Rackward holds.",
			Steps: []string{"Control Panel → User & Group → Create: rackward, in the users group only, with 2-step verification off.",
				"Applications: deny everything except DSM (needed to sign in to the API)."},
			ReadOnly: "A plain user can't change the system. Rackward sends GET requests, and one POST: the login; it logs out after each read.",
			Failures: []string{"DSM error 400: wrong username or password. 403: the account has 2-step verification on.",
				"DSM refused system_storage (error 105): the user may not read storage; uptime, CPU and memory still work."},
		},
	})
}

// synoLogin signs in (a POST, so the password isn't in a URL) and returns the session ID.
func synoLogin(ctx context.Context, c *Client, conf *Conf) (string, error) {
	return synoLoginAs(ctx, c, conf, "rackward")
}

// synoLoginAs signs in to DSM with a session name (Download Station's APIs
// want "DownloadStation").
func synoLoginAs(ctx context.Context, c *Client, conf *Conf, session string) (string, error) {
	form := url.Values{"api": {"SYNO.API.Auth"}, "version": {"6"}, "method": {"login"}, "account": {conf.In("username")},
		"passwd": {conf.In("password")}, "session": {session}, "format": {"sid"}}
	b, _, err := c.Do(ctx, http.MethodPost, "/webapi/auth.cgi", []byte(form.Encode()),
		map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, true)
	if err != nil {
		return "", err
	}
	v, err := decode(b, "/webapi/auth.cgi")
	if err != nil {
		return "", err
	}
	sid, _ := get(Docs{"v": v}, "v", "data.sid").(string)
	if sid == "" {
		code, _ := num(get(Docs{"v": v}, "v", "error.code"))
		return "", errors.New("DSM refused the login (error " + itoa(int(code)) + ")")
	}
	return sid, nil
}
