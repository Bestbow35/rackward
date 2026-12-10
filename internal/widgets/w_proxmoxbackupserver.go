// Widget "proxmoxbackupserver", ported from gethomepage/homepage v2.9.1
// (HOMEPAGE_REF): src/widgets/proxmoxbackupserver/widget.js and component.jsx.
// Homepage is licensed under the GNU GPL v3.0; this is a changed version:
// rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"strconv"
	"time"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		docs := Docs{}
		since := strconv.FormatInt(time.Now().Add(-24*time.Hour).Unix(), 10)
		paths := map[string]string{
			"datastore-usage": "/api2/json/status/datastore-usage",
			"tasks":           "/api2/json/nodes/localhost/tasks?errors=true&limit=100&since=" + since,
			"status":          "/api2/json/nodes/localhost/status",
		}
		for _, n := range need {
			v, err := c.GetJSON(ctx, paths[n], nil)
			if err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
	register(&Def{
		Slug: "proxmoxbackupserver", Name: "Proxmox Backup Server", Apps: []string{"proxmox-backup"},
		Upstream: up("proxmoxbackupserver"),
		Auth:     Auth{Kind: AuthHeader, Name: "Authorization", Prefix: "PBSAPIToken=", Join: []string{"token_id", ":", "token_secret"}},
		Inputs: []Input{
			{Name: "token_id", Label: "Token ID", Type: "text", Required: true, Default: "rackward@pbs!rackward"},
			{Name: "token_secret", Label: "Token secret", Type: "password", Secret: true, Required: true},
			{Name: "datastore", Label: "Datastore", Type: "text", Help: "Only this datastore's usage; empty = all of them."},
		},
		Adapter: adapter,
		Fields: []Field{
			{Key: "datastore_usage", Label: "Datastore", Format: FPercent, Default: true, From: []string{"datastore-usage"},
				Value: func(d Docs, c *Conf) (any, error) {
					a, err := list(d, "datastore-usage", "data")
					if err != nil {
						return nil, err
					}
					var used, total float64
					for _, m := range objs(a) {
						if c.In("datastore") != "" && str(m, "store") != c.In("datastore") {
							continue
						}
						u, _ := num(m["used"])
						t, _ := num(m["total"])
						used, total = used+u, total+t
					}
					return pct(used, total), nil
				}},
			{Key: "failed_tasks_24h", Label: "Failed tasks", Format: FNumber, Default: true, From: []string{"tasks"},
				Value: func(d Docs, _ *Conf) (any, error) {
					if t, ok := num(get(d, "tasks", "total")); ok {
						return t, nil
					}
					a, err := list(d, "tasks", "data")
					if err != nil {
						return nil, err
					}
					return float64(len(a)), nil
				}},
			{Key: "cpu_usage", Label: "CPU", Format: FPercent, Default: true, From: []string{"status"},
				Value: func(d Docs, _ *Conf) (any, error) {
					f, err := getNum(d, "status", "data.cpu")
					return f * 100, err
				}},
			{Key: "memory_usage", Label: "Memory", Format: FPercent, Default: true, From: []string{"status"},
				Value: func(d Docs, _ *Conf) (any, error) {
					u, err := getNum(d, "status", "data.memory.used")
					if err != nil {
						return nil, err
					}
					t, err := getNum(d, "status", "data.memory.total")
					if err != nil {
						return nil, err
					}
					return pct(u, t), nil
				}},
		},
		Borrow: []Borrow{{From: "source", Kind: "pbs", Inputs: map[string]string{"token_id": "token_id", "token_secret": "token_secret"}}},
		Guide: Guide{
			Needs: "PBS's address (port 8007) and an API token. If PBS is a source already, pick *Use the PBS source*.",
			Steps: []string{"Configuration → Access Control → User Management: add rackward@pbs.",
				"Permissions → Add → User Permission: path /, role Audit, user rackward@pbs.",
				"API Token → Add: user rackward@pbs, token name rackward. Copy the secret; give the token the same Audit permission."},
			ReadOnly: "The Audit role can only read. Rackward sends only GET.",
			Failures: []string{"HTTP 401: the token ID is user@realm!name, and the token needs its own permission (tokens don't inherit by default).",
				"Datastore shows 0 %: the token can't see any datastore (Datastore.Audit)."},
		},
	})
}
