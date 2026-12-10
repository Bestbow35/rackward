// Widget "uptimerobot", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/uptimerobot/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "context"

func init() {
	const body = "format=json&logs=1"
	from := []string{"monitors"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		b, _, err := c.Do(ctx, "POST", "https://api.uptimerobot.com/v2/getMonitors?api_key="+urlQuery(conf.In("key")), []byte(body),
			map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Cache-Control": "no-cache"}, true)
		if err != nil {
			return nil, redact(err, conf.In("key"), urlQuery(conf.In("key")))
		}
		v, err := decode(b, "/v2/getMonitors")
		if err != nil {
			return nil, err
		}
		if e := get(Docs{"v": v}, "v", "error.message"); e != nil {
			return nil, errorText("UptimeRobot: " + toString(e))
		}
		return Docs{"monitors": v}, nil
	})
	mons := func(d Docs) []map[string]any {
		a, _ := get(d, "monitors", "monitors").([]any)
		return objs(a)
	}
	one := func(d Docs) (map[string]any, error) {
		ms := mons(d)
		if len(ms) != 1 {
			return nil, errorText("the key reads more than one monitor: use a monitor-specific key")
		}
		return ms[0], nil
	}
	logOf := func(m map[string]any, typ float64) map[string]any {
		ls, _ := m["logs"].([]any)
		for _, l := range objs(ls) {
			if t, _ := num(l["type"]); t == typ {
				return l
			}
		}
		return nil
	}
	register(&Def{
		Slug: "uptimerobot", Name: "UptimeRobot", Upstream: up("uptimerobot"),
		Internet: true, Calls: []string{"api.uptimerobot.com"}, NoURL: true,
		Inputs:    []Input{keyInput("Read-only API key", "My Settings → API Settings → Read-Only API Key, or a Monitor-Specific key.")},
		Adapter:   adapter,
		AllowBody: []string{"POST /v2/getMonitors " + body},
		Fields: []Field{
			{Key: "sitesUp", Label: "Up", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				var n float64
				for _, m := range mons(d) {
					if s, _ := num(m["status"]); s == 2 {
						n++
					}
				}
				return n, nil
			}},
			{Key: "sitesDown", Label: "Down", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				var n float64
				for _, m := range mons(d) {
					if s, _ := num(m["status"]); s == 8 || s == 9 {
						n++
					}
				}
				return n, nil
			}},
			{Key: "status", Label: "Status", Format: FText, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				m, err := one(d)
				if err != nil {
					return nil, err
				}
				s, _ := num(m["status"])
				return map[float64]string{0: "Paused", 1: "Not checked yet", 2: "Up", 8: "Seems down", 9: "Down"}[s], nil
			}},
			{Key: "uptime", Label: "Up for", Format: FDuration, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				m, err := one(d)
				if err != nil {
					return nil, err
				}
				if s, _ := num(m["status"]); s != 2 {
					return 0.0, nil
				}
				f, _ := num(logOf(m, 2)["duration"])
				return f, nil
			}},
			{Key: "lastDown", Label: "Last down", Format: FDate, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				m, err := one(d)
				if err != nil {
					return nil, err
				}
				l := logOf(m, 1)
				if l == nil {
					return nil, errAbsent
				}
				return l["datetime"], nil
			}},
			{Key: "downDuration", Label: "Down for", Format: FDuration, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				m, err := one(d)
				if err != nil {
					return nil, err
				}
				l := logOf(m, 1)
				if l == nil {
					return nil, errAbsent
				}
				return l["duration"], nil
			}},
		},
		Guide: Guide{
			Needs: "Widgets that call internet services switched on (Settings → Home) and an UptimeRobot read-only API key.",
			Steps: []string{"In UptimeRobot open My Settings → API Settings and create the Read-Only API Key (or a Monitor-Specific key for one monitor's status).",
				"Up / Down count every monitor; Status, Up for and the last-down blocks need a monitor-specific key."},
			ReadOnly: "A read-only key can't change monitors. Rackward sends one POST, getMonitors with a fixed body, to api.uptimerobot.com only: UptimeRobot's v2 API reads with POST.",
			Failures: []string{"\"api_key not found\": wrong key.",
				"\"Widgets that call internet services are off\": turn them on in Settings → Home."},
		},
	})
}
