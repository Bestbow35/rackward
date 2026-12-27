// Widget "wazuh" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"context"
	"net/http"
)

func init() {
	const login = "/security/user/authenticate"
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		return bearerSession(ctx, c, func() (string, error) {
			b, _, err := c.Do(ctx, http.MethodPost, login, nil, map[string]string{"Authorization": basicAuth(conf.In("username"), conf.In("password"))}, true)
			if err != nil {
				return "", loginRefused(err)
			}
			v, err := decode(b, login)
			tok, _ := get(Docs{"v": v}, "v", "data.token").(string)
			return tok, err
		}, map[string]string{"agents": "/agents/summary/status"})
	})
	from := []string{"agents"}
	f := func(key, label string, def bool) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: def, From: from, Path: "data.connection." + key}
	}
	register(&Def{
		Slug: "wazuh", Name: "Wazuh", Own: true, Apps: []string{"wazuh"}, Upstream: "Rackward",
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{required(userInput), required(passInput)},
		URLHelp:    "The Wazuh server's API, usually https://<server>:55000 (not the dashboard).",
		Adapter:    adapter,
		AllowWrite: []string{"POST " + login},
		Fields: []Field{f("active", "Active", true), f("disconnected", "Disconnected", true), f("total", "Agents", true),
			f("never_connected", "Never connected", false), f("pending", "Pending", false)},
		Guide: Guide{
			Needs: "The address of the Wazuh server's API (port 55000) and an API user.",
			Steps: []string{"In the dashboard open Server management → Security → Users and create a user (rackward).",
				"Give it the role readonly.", "Turn on Accept a self-signed certificate if the API has the one Wazuh made."},
			ReadOnly: "The role readonly can't change anything. " + sessionReadOnly("Wazuh", "its login"),
			Failures: []string{"The login was refused: the API's users are not the dashboard's (admin); use one from Security → Users.",
				"Not a JSON answer: the address is the dashboard's. The API has its own port, 55000."},
		},
	})
}
