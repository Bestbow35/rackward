// Widget "uptimekuma", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/uptimekuma/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "math"

func init() {
	hb := []string{"heartbeat"}
	beats := func(want bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			m, ok := get(d, "heartbeat", "heartbeatList").(map[string]any)
			if !ok {
				return nil, errorText("Uptime Kuma sent no heartbeats: check the status page slug")
			}
			n := 0
			for _, v := range m {
				a, _ := v.([]any)
				up := false
				if len(a) > 0 {
					last, _ := a[len(a)-1].(map[string]any)
					s, _ := num(last["status"])
					up = s == 1
				}
				if up == want {
					n++
				}
			}
			return float64(n), nil
		}
	}
	register(&Def{
		Slug: "uptimekuma", Name: "Uptime Kuma", Apps: []string{"uptime-kuma"}, Upstream: up("uptimekuma"),
		Inputs: []Input{required(Input{Name: "slug", Label: "Status page slug", Type: "text",
			Help: "The part after /status/ in the status page's address."})},
		Endpoints: []Endpoint{{Name: "page", Path: "/api/status-page/{slug}"}, {Name: "heartbeat", Path: "/api/status-page/heartbeat/{slug}"}},
		Fields: []Field{
			{Key: "up", Label: "Up", Format: FNumber, Default: true, From: hb, Value: beats(true)},
			{Key: "down", Label: "Down", Format: FNumber, Default: true, From: hb, Value: beats(false)},
			{Key: "uptime", Label: "Uptime", Format: FPercent, Default: true, From: hb, Value: func(d Docs, _ *Conf) (any, error) {
				m, _ := get(d, "heartbeat", "uptimeList").(map[string]any)
				if len(m) == 0 {
					return 0.0, nil
				}
				var s float64
				for _, v := range m {
					f, _ := num(v)
					s += f
				}
				return math.Round(s/float64(len(m))*1000) / 10, nil
			}},
			{Key: "incident", Label: "Incident", Format: FText, Default: true, From: []string{"page"}, Value: func(d Docs, _ *Conf) (any, error) {
				inc, _ := get(d, "page", "incident").(map[string]any)
				if inc == nil {
					return nil, errAbsent
				}
				return defaultStr(str(inc, "title"), "Yes"), nil
			}},
		},
		Guide: Guide{
			Needs:    "Uptime Kuma's address and the slug of a status page that lists the monitors to count.",
			Steps:    []string{"In Uptime Kuma open Status Pages → New Status Page, add the monitors, and save; the slug is in its address."},
			ReadOnly: "Rackward reads only the public status page's JSON (GET); no login and no key.",
			Failures: []string{"HTTP 404: the slug is wrong.",
				"Everything down: the status page has monitors that are paused."},
		},
	})
}
