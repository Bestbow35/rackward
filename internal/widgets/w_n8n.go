// Widget "n8n" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"context"
	"net/url"
	"time"
)

// n8nPages caps how many pages of 250 workflows are read.
const n8nPages = 8

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		hdr := map[string]string{"X-N8N-API-KEY": conf.In("key")}
		docs := Docs{}
		for _, n := range need {
			if n == "failed" {
				v, err := c.GetJSON(ctx, "/api/v1/executions?status=error&limit=100", hdr)
				if err != nil {
					return nil, err
				}
				docs[n] = v
				continue
			}
			var all []any
			next := ""
			for range n8nPages {
				v, err := c.GetJSON(ctx, "/api/v1/workflows?limit=250"+next, hdr)
				if err != nil {
					return nil, err
				}
				page := Docs{"p": v}
				a, err := listOrNone(page, "p", "data")
				if err != nil {
					return nil, err
				}
				all = append(all, a...)
				cur, _ := get(page, "p", "nextCursor").(string)
				if cur == "" {
					break
				}
				next = "&cursor=" + url.QueryEscape(cur)
			}
			docs[n] = map[string]any{"data": all}
		}
		return docs, nil
	})
	w := []string{"workflows"}
	register(&Def{
		Slug: "n8n", Name: "n8n", Own: true, Apps: []string{"n8n"}, Upstream: "Rackward",
		Auth:    Auth{Kind: AuthHeader, Name: "X-N8N-API-KEY"},
		Inputs:  []Input{keyInput("API key", "Settings → n8n API.")},
		Adapter: adapter,
		Fields: []Field{
			{Key: "active", Label: "Active", Format: FNumber, Default: true, From: w,
				Value: countOf("workflows", "data", func(m map[string]any) bool { return m["active"] == true })},
			{Key: "workflows", Label: "Workflows", Format: FNumber, Default: true, From: w,
				Value: countOf("workflows", "data", func(m map[string]any) bool { return m["isArchived"] != true })},
			{Key: "failed", Label: "Failed today", Format: FNumber, Default: true, From: []string{"failed"},
				Value: countOf("failed", "data", func(m map[string]any) bool { return within(str(m, "startedAt"), 24*time.Hour) })},
		},
		Guide: simpleGuide("n8n", "n8n's address and an API key.",
			[]string{"In n8n open Settings → n8n API and create a key.",
				"If it asks for scopes, tick only workflow:list and execution:list."},
			"Failed today stops at 100: that many runs failed in the last 24 hours.",
			"Failed today is 0 although runs failed: n8n is set not to save failed executions."),
	})
}
