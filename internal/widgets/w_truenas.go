// Widget "truenas", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/truenas/widget.js, proxy.js, component.jsx and pool.jsx. Homepage
// is licensed under the GNU GPL v3.0; this is a changed version: rewritten in
// Go for Rackward's server-side engine, over the TrueNAS collector's read-only
// JSON-RPC client (its method allow-list); with the TrueNAS source borrowed,
// pools come from what Rackward holds.

package widgets

import (
	"context"
	"encoding/json"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/collector/truenas"
)

// truenasRPC is the TrueNAS read (a variable: tests answer it without a NAS).
var truenasRPC = func(ctx context.Context, c *Client, conf *Conf, methods []string) (map[string]json.RawMessage, error) {
	tlsCfg, err := httpx.TLSConfig(httpx.Options{Insecure: conf.Insecure, CertSHA256: conf.CertSHA256})
	if err != nil {
		return nil, err
	}
	return truenas.ReadRPC(ctx, conf.URL, conf.In("key"), tlsCfg, methods...)
}

func init() {
	methods := map[string]string{"status": "system.info", "alerts": "alert.list", "pools": "pool.query"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		var ms []string
		for _, n := range need {
			ms = append(ms, methods[n])
		}
		got, err := truenasRPC(ctx, c, conf, ms)
		if err != nil {
			return nil, err
		}
		docs := Docs{}
		for _, n := range need {
			var v any
			if err := json.Unmarshal(got[methods[n]], &v); err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
	register(&Def{
		Slug: "truenas", Name: "TrueNAS", Apps: []string{"truenas"},
		Upstream: up("truenas", "widget.js", "proxy.js", "component.jsx", "pool.jsx"),
		Auth:     Auth{Kind: AuthSession},
		Inputs:   []Input{keyInput("API key", "A key of a user with the Read-only Admin role.")},
		Adapter:  adapter,
		URLHelp:  "https://… : TrueNAS only takes API keys over HTTPS.",
		Fields: []Field{
			{Key: "load", Label: "Load", Format: FNumber, Default: true, From: []string{"status"}, Value: pathNum("status", "loadavg.0")},
			{Key: "uptime", Label: "Uptime", Format: FDuration, Default: true, From: []string{"status"}, Value: pathNum("status", "uptime_seconds")},
			{Key: "alerts", Label: "Alerts", Format: FNumber, Default: true, From: []string{"alerts"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "alerts", "")
					if err != nil {
						return nil, err
					}
					return countWhere(a, func(m map[string]any) bool { return m["dismissed"] == false }), nil
				}},
			{Key: "pools", Label: "Pools", Format: FList, From: []string{"pools"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "pools", "")
					if err != nil {
						return nil, err
					}
					items := []Item{}
					for _, m := range objs(a) {
						items = append(items, Item{Title: str(m, "name"), Sub: map[bool]string{true: "healthy", false: str(m, "status")}[truthy(m["healthy"])]})
					}
					return items, nil
				},
				StoreFrom: []string{DocPools}, StoreValue: poolList},
		},
		Borrow: []Borrow{{From: "source", Kind: "truenas", Store: true, Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs: "TrueNAS's HTTPS address and an API key. If TrueNAS is a source already, pick *Use the TrueNAS source*: " +
				"pools then come from what Rackward holds.",
			Steps: []string{"Credentials → Users → Add: rackward, with the Read-only Admin role (Privileges).",
				"Credentials → API Keys (or the user's menu → API Keys) → Add, for user rackward. Copy the key."},
			ReadOnly: "Read-only Admin can only read; Rackward's client also refuses any JSON-RPC method that isn't a read.",
			Failures: []string{"login: API key refused: the key was revoked, or TrueNAS revoked it because it was sent over plain HTTP.",
				"websocket … HTTP 403: an older TrueNAS without /api/current; update TrueNAS (25.04 or later)."},
		},
	})
}
