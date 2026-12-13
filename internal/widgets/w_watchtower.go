// Widget "watchtower", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/watchtower/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (the Prometheus text read here).

package widgets

import "strings"

func init() {
	from := []string{"metrics"}
	metric := func(name string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			s, _ := d["metrics"].(string)
			for _, line := range strings.Split(s, "\n") {
				if k, v, ok := strings.Cut(strings.TrimSpace(line), " "); ok && k == name {
					f, ok := num(v)
					if !ok {
						return nil, errorText("watchtower: " + name + " isn't a number")
					}
					return f, nil
				}
			}
			return nil, errorText("watchtower sent no " + name + ": is --http-api-metrics on?")
		}
	}
	register(&Def{
		Slug: "watchtower", Name: "Watchtower", Apps: []string{"watchtower"}, Upstream: up("watchtower", "widget.js", "proxy.js", "component.jsx"),
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("HTTP API token", "The WATCHTOWER_HTTP_API_TOKEN the container runs with.")},
		Endpoints: []Endpoint{{Name: "metrics", Path: "/v1/metrics", Text: true}},
		Accept:    "text/plain",
		Fields: []Field{
			{Key: "containers_scanned", Label: "Scanned", Format: FNumber, Default: true, From: from, Value: metric("watchtower_containers_scanned")},
			{Key: "containers_updated", Label: "Updated", Format: FNumber, Default: true, From: from, Value: metric("watchtower_containers_updated")},
			{Key: "containers_failed", Label: "Failed", Format: FNumber, Default: true, From: from, Value: metric("watchtower_containers_failed")},
		},
		Guide: Guide{
			Needs:    "Watchtower's HTTP API address (port 8080) and its API token.",
			Steps:    []string{"Run Watchtower with --http-api-metrics and WATCHTOWER_HTTP_API_TOKEN set, and publish port 8080 on the LAN only."},
			ReadOnly: "Rackward sends only GET /v1/metrics. Watchtower's /v1/update (which updates containers) is never called: httpx refuses anything that isn't a GET.",
			Failures: []string{"HTTP 401: wrong token.", "No metrics: --http-api-metrics is off."},
		},
	})
}
