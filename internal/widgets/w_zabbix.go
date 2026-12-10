// Widget "zabbix", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/zabbix/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "context"

func init() {
	from := []string{"triggers"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		body := map[string]any{"jsonrpc": "2.0", "method": "trigger.get", "id": 1,
			"params": map[string]any{"output": []string{"triggerid", "description", "priority"}, "filter": map[string]any{"value": 1},
				"sortfield": "priority", "sortorder": "DESC", "monitored": "true"}}
		v, _, err := c.PostJSON(ctx, "/api_jsonrpc.php", body, map[string]string{"Authorization": "Bearer " + conf.In("key"),
			"Content-Type": "application/json-rpc"})
		if err != nil {
			return nil, err
		}
		if msg := get(Docs{"v": v}, "v", "error.data"); msg != nil {
			return nil, errorText("Zabbix: " + toString(msg))
		}
		return Docs{"triggers": get(Docs{"v": v}, "v", "result")}, nil
	})
	prio := func(p string) func(Docs, *Conf) (any, error) {
		return count("triggers", "", func(m map[string]any) bool { return toString(m["priority"]) == p })
	}
	register(&Def{
		Slug: "zabbix", Name: "Zabbix", Apps: []string{"zabbix"}, Upstream: up("zabbix") + "; src/utils/proxy/handlers/jsonrpc.js",
		Auth:     Auth{Kind: AuthSession},
		Inputs:   []Input{keyInput("API token", "Users → API tokens → Create API token, for a user with read-only access.")},
		Adapter:  adapter,
		AllowRPC: []string{"POST /api_jsonrpc.php trigger.get"},
		Fields: []Field{
			{Key: "unclassified", Label: "Not classified", Format: FNumber, From: from, Value: prio("0")},
			{Key: "information", Label: "Information", Format: FNumber, From: from, Value: prio("1")},
			{Key: "warning", Label: "Warning", Format: FNumber, Default: true, From: from, Value: prio("2")},
			{Key: "average", Label: "Average", Format: FNumber, Default: true, From: from, Value: prio("3")},
			{Key: "high", Label: "High", Format: FNumber, Default: true, From: from, Value: prio("4")},
			{Key: "disaster", Label: "Disaster", Format: FNumber, Default: true, From: from, Value: prio("5")},
		},
		Guide: Guide{
			Needs: "The Zabbix frontend's address and an API token.",
			Steps: []string{"Make a user (rackward) in a group with Read permission on the host groups to count, and the Guest role or a role without API write methods.",
				"Users → API tokens → Create API token for that user, and copy it."},
			ReadOnly: "Rackward sends one JSON-RPC method, trigger.get; any other method is refused before it leaves.",
			Failures: []string{"\"Not authorized\": the token is wrong or expired.",
				"All zeros: the user can't see those hosts (host group permissions)."},
		},
	})
}
