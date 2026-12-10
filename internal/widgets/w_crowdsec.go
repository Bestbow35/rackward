// Widget "crowdsec", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/crowdsec/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the session is kept between reads.

package widgets

import (
	"context"
	"strings"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		paths := map[string]string{}
		for _, n := range need {
			switch n {
			case "alerts":
				paths[n] = "/v1/alerts?limit=500&since=24h&with_decisions=false&include_capi=false"
			case "bans":
				paths[n] = "/v1/alerts?decision_type=ban&include_capi=false&has_active_decision=1&with_decisions=false"
			}
		}
		ua := map[string]string{"User-Agent": "Mozilla/5.0 (Rackward)"} // CrowdSec wants a user agent
		docs, err := bearerSession(ctx, c, func() (string, error) {
			v, _, err := c.PostJSON(ctx, "/v1/watchers/login", map[string]any{"machine_id": conf.In("username"),
				"password": conf.In("password"), "scenarios": []string{}}, ua)
			if err != nil {
				return "", errorText("the login was refused: check the machine ID and password")
			}
			tok, _ := get(Docs{"v": v}, "v", "token").(string)
			return tok, nil
		}, paths)
		if err != nil {
			return nil, err
		}
		for k, v := range docs {
			if v == nil {
				docs[k] = []any{} // "null": none
			}
		}
		return docs, nil
	})
	register(&Def{
		Slug: "crowdsec", Name: "CrowdSec", Apps: []string{"crowdsec"}, Upstream: up("crowdsec", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{required(Input{Name: "username", Label: "Machine ID", Type: "text"}),
			required(Input{Name: "password", Label: "Machine password", Type: "password", Secret: true})},
		Adapter:    adapter,
		AllowWrite: []string{"POST /v1/watchers/login"},
		Fields: []Field{
			{Key: "alerts", Label: "Alerts (24 h)", Format: FText, Default: true, From: []string{"alerts"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, _ := d["alerts"].([]any)
				s := fmtNum(float64(len(a)))
				if len(a) >= 500 {
					s += "+"
				}
				return s, nil
			}},
			{Key: "bans", Label: "Bans", Format: FNumber, Default: true, From: []string{"bans"}, Value: count("bans", "", nil)},
		},
		Guide: Guide{
			Needs: "The CrowdSec Local API's address (port 8080) and a machine ID and password made for Rackward.",
			Steps: []string{"On the CrowdSec host: cscli machines add rackward --password '<a long password>' -f /dev/null",
				"Use rackward as the machine ID. Don't reuse the agent's own machine: its login updates the machine's scenario list."},
			ReadOnly: strings.TrimSpace(sessionReadOnly("CrowdSec", "the watcher login")),
			Failures: []string{"The login was refused: wrong machine ID or password, or the machine isn't validated (cscli machines validate rackward).",
				"HTTP 403: Rackward's address isn't allowed by the Local API's trusted IPs."},
		},
	})
}
