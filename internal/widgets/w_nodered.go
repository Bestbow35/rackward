// Widget "nodered" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"context"
)

func init() {
	const report = "/diagnostics"
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		if conf.In("username") == "" { // no login set up (adminAuth)
			v, err := c.GetJSON(ctx, report, nil)
			return Docs{"report": v}, err
		}
		return bearerSession(ctx, c, func() (string, error) {
			return loginToken(ctx, c, "/auth/token", map[string]string{"client_id": "node-red-admin", "grant_type": "password", "scope": "read",
				"username": conf.In("username"), "password": conf.In("password")}, "access_token")
		}, map[string]string{"report": report})
	})
	from := []string{"report"}
	register(&Def{
		Slug: "nodered", Name: "Node-RED", Own: true, Apps: []string{"node-red"}, Upstream: "Rackward",
		Auth:       Auth{Kind: AuthSession, Optional: true},
		Inputs:     []Input{userInput, passInput},
		Adapter:    adapter,
		AllowWrite: []string{"POST /auth/token"},
		Fields: []Field{
			{Key: "state", Label: "Flows", Format: FText, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				switch s, _ := get(d, "report", "runtime.flows.state").(string); s {
				case "start":
					return "Running", nil
				case "stop":
					return "Stopped", nil
				case "safe":
					return "Safe mode", nil
				default:
					return s, nil
				}
			}},
			{Key: "version", Label: "Version", Format: FText, Default: true, From: from, Path: "runtime.version"},
			{Key: "modules", Label: "Modules", Format: FNumber, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				m, _ := get(d, "report", "runtime.modules").(map[string]any)
				return float64(len(m)), nil
			}},
			{Key: "memory", Label: "Memory", Format: FBytes, Default: true, From: from, Path: "nodejs.memoryUsage.rss"},
		},
		Guide: Guide{
			Needs: "Node-RED's editor address (port 1880), and a user if the editor asks for a login.",
			Steps: []string{"Without adminAuth in settings.js, leave the login empty.",
				`With it, add a user to adminAuth: {username: "rackward", password: "<hash from node-red admin hash-pw>", permissions: "read"}, and restart Node-RED.`},
			ReadOnly: `A user with permissions "read" can't change or deploy flows. ` + sessionReadOnly("Node-RED", "its login"),
			Failures: []string{"HTTP 401: Node-RED has a login, and the widget has none.",
				"HTTP 403 or 404: the report is switched off in settings.js (diagnostics: enabled false)."},
		},
	})
}
