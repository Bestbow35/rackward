// Widget "unraid", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/unraid/widget.js, proxy.js and component.jsx. Homepage is licensed
// under the GNU GPL v3.0; this is a changed version: rewritten in Go for
// Rackward's server-side engine; with the Unraid source borrowed, pools come
// from what Rackward holds.

package widgets

import (
	"context"
	"errors"
)

// unraidQuery is the one GraphQL read (a query, never a mutation).
const unraidQuery = `{ array { state capacity { kilobytes { free total used } } caches { name fsType fsSize fsFree fsUsed } }
 metrics { memory { active available percentTotal } cpu { percentTotal } }
 notifications { overview { unread { total } } } }`

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		v, _, err := c.PostJSON(ctx, "/graphql", map[string]string{"query": unraidQuery},
			map[string]string{"X-API-Key": conf.In("key")})
		if err != nil {
			return nil, err
		}
		if e := get(Docs{"v": v}, "v", "errors.0.message"); e != nil {
			return nil, errors.New("Unraid: " + toString(e))
		}
		data, _ := Lookup(v, "data")
		return Docs{"data": data}, nil
	})
	from := []string{"data"}
	kb := func(path string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			f, err := getNum(d, "data", path)
			return f * 1000, err
		}
	}
	register(&Def{
		Slug: "unraid", Name: "Unraid", Apps: []string{"unraid"}, Upstream: up("unraid", "widget.js", "proxy.js", "component.jsx"),
		Auth:     Auth{Kind: AuthSession},
		Inputs:   []Input{keyInput("API key", "Settings → Management Access → API Keys, with the viewer role.")},
		Adapter:  adapter,
		AllowRPC: []string{"POST /graphql query"},
		Fields: []Field{
			{Key: "status", Label: "Status", Format: FText, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					s, _ := get(d, "data", "array.state").(string)
					return capitalise(lower(s)), nil
				}},
			{Key: "cpu", Label: "CPU", Format: FPercent, Default: true, From: from, Value: pathNum("data", "metrics.cpu.percentTotal")},
			{Key: "memoryPercent", Label: "Memory", Format: FPercent, Default: true, From: from, Value: pathNum("data", "metrics.memory.percentTotal")},
			{Key: "notifications", Label: "Notifications", Format: FNumber, Default: true, From: from,
				Value: pathNum("data", "notifications.overview.unread.total")},
			{Key: "memoryAvailable", Label: "Memory free", Format: FBytes, From: from, Value: pathNum("data", "metrics.memory.available")},
			{Key: "memoryUsed", Label: "Memory used", Format: FBytes, From: from, Value: pathNum("data", "metrics.memory.active")},
			{Key: "arrayUsedSpace", Label: "Array used", Format: FBytes, From: from, Value: kb("array.capacity.kilobytes.used")},
			{Key: "arrayFree", Label: "Array free", Format: FBytes, From: from, Value: kb("array.capacity.kilobytes.free")},
			{Key: "arrayUsedPercent", Label: "Array used %", Format: FPercent, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					u, err := getNum(d, "data", "array.capacity.kilobytes.used")
					if err != nil {
						return nil, err
					}
					t, err := getNum(d, "data", "array.capacity.kilobytes.total")
					return pct(u, t), err
				}},
			{Key: "pools", Label: "Pools", Format: FList, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					a, _ := list(d, "data", "array.caches")
					items := []Item{}
					for _, m := range objs(a) {
						if str(m, "fsType") == "" {
							continue
						}
						u, _ := num(m["fsUsed"])
						t, _ := num(m["fsSize"])
						p := pct(u, t)
						items = append(items, Item{Title: str(m, "name"), Sub: str(m, "fsType"), Progress: &p})
					}
					return items, nil
				},
				StoreFrom: []string{DocPools}, StoreValue: poolList},
		},
		Borrow: []Borrow{{From: "source", Kind: "unraid", Store: true, Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs: "Unraid's address and an API key (Unraid 7.2 or the Unraid Connect plugin). If Unraid is a source already, " +
				"pick *Use the Unraid source*.",
			Steps: []string{"Settings → Management Access → API Keys → Create: name rackward, role VIEWER.",
				"Copy the key; it is shown once."},
			ReadOnly: "The VIEWER role can only read. Rackward sends one GraphQL query (POST /graphql) and never a mutation.",
			Failures: []string{"HTTP 401 or 403: the key was deleted or lacks the viewer role.",
				"HTTP 404 at /graphql: the API isn't installed (Unraid older than 7.2 needs the Unraid Connect plugin)."},
		},
	})
}
