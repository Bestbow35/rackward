// Widget "qui", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/qui/widget.js and component.jsx. Homepage is licensed under the
// GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine.

package widgets

import (
	"context"
	"fmt"
	"net/url"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		path := "/api/torrents/cross-instance?limit=1"
		if in := conf.In("instance"); in != "" {
			path = "/api/instances/" + url.PathEscape(in) + "/torrents?limit=1"
		}
		v, err := c.GetJSON(ctx, path, nil)
		if err != nil {
			return nil, err
		}
		if _, ok := get(Docs{"v": v}, "v", "stats").(map[string]any); !ok {
			return nil, errorText("qui sent no torrent stats")
		}
		return Docs{"torrents": v}, nil
	})
	from := []string{"torrents"}
	n := func(d Docs, path string) float64 { f, _ := num(get(d, "torrents", path)); return f }
	hasStatus := func(d Docs) bool { _, ok := get(d, "torrents", "counts.status").(map[string]any); return ok }
	pair := func(a, b float64) string { return fmt.Sprintf("%.0f / %.0f", a, b) }
	register(&Def{
		Slug: "qui", Name: "qui", Apps: []string{"qui"}, Upstream: up("qui"),
		Auth:    Auth{Kind: AuthHeader, Name: "X-API-Key"},
		Inputs:  []Input{keyInput("API key", "Settings → API Keys."), {Name: "instance", Label: "Instance ID", Type: "text", Help: "One qBittorrent instance's ID; empty = all instances."}},
		Adapter: adapter,
		Fields: []Field{
			{Key: "leech", Label: "Leech", Format: FText, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					inc := n(d, "stats.downloading")
					if hasStatus(d) {
						inc = n(d, "counts.status.all") - n(d, "counts.status.completed")
					}
					return pair(n(d, "stats.downloading"), inc), nil
				}},
			{Key: "download", Label: "Download", Format: FBitRate, Default: true, From: from, Value: byteRate("torrents", "stats.totalDownloadSpeed")},
			{Key: "seed", Label: "Seed", Format: FText, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					done := n(d, "stats.seeding")
					if hasStatus(d) {
						done = n(d, "counts.status.completed")
					}
					return pair(n(d, "stats.seeding"), done), nil
				}},
			{Key: "upload", Label: "Upload", Format: FBitRate, Default: true, From: from, Value: byteRate("torrents", "stats.totalUploadSpeed")},
			{Key: "total", Label: "Total", Format: FNumber, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					if hasStatus(d) {
						return n(d, "counts.status.all"), nil
					}
					return n(d, "stats.total"), nil
				}},
			{Key: "errored", Label: "Errored", Format: FNumber, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					if hasStatus(d) {
						return n(d, "counts.status.errored"), nil
					}
					return n(d, "stats.error"), nil
				}},
			{Key: "ratio", Label: "Ratio", Format: FNumber, From: from, Value: pathNum("torrents", "serverState.global_ratio")},
			{Key: "freeSpace", Label: "Free", Format: FBytes, From: from, Value: pathNum("torrents", "serverState.free_space_on_disk")},
		},
		Guide: Guide{
			Needs: "qui's address and an API key.",
			Steps: []string{"In qui open Settings → API Keys and create a key named Rackward.",
				"For one qBittorrent instance only, type its ID (the number in the instance's address in qui)."},
			ReadOnly: "Rackward sends only GET requests to qui (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401: the key is wrong or was deleted.",
				"HTTP 404: no instance with that ID."},
		},
	})
}
