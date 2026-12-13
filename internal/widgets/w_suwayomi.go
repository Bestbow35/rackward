// Widget "suwayomi", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/suwayomi/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine; every count is read in one query.

package widgets

import (
	"context"
	"strconv"
	"strings"
)

// suwayomiCounts are the counts, with their GraphQL condition and test.
var suwayomiCounts = []struct {
	key, label, cond string
	dl, rd           int // 1 = must be true, 0 = must be false, -1 = either
}{
	{"download", "Downloaded", "isDownloaded: true", 1, -1},
	{"nondownload", "Not downloaded", "isDownloaded: false", 0, -1},
	{"read", "Read", "isRead: true", -1, 1},
	{"unread", "Unread", "isRead: false", -1, 0},
	{"downloadedread", "Downloaded & read", "isDownloaded: true, isRead: true", 1, 1},
	{"downloadedunread", "Downloaded & unread", "isDownloaded: true, isRead: false", 1, 0},
	{"nondownloadedread", "Not downloaded & read", "isDownloaded: false, isRead: true", 0, 1},
	{"nondownloadedunread", "Not downloaded & unread", "isDownloaded: false, isRead: false", 0, 0},
}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		var body map[string]any
		cat := strings.TrimSpace(conf.In("category"))
		if id, err := strconv.Atoi(cat); err == nil {
			body = map[string]any{"operationName": "category", "variables": map[string]any{"id": id},
				"query": "query category($id: Int!) { category(id: $id) { mangas { nodes { chapters { nodes { isRead isDownloaded } } } } } }"}
		} else {
			var q strings.Builder
			for _, s := range suwayomiCounts {
				q.WriteString(" " + s.key + ": chapters(condition: {" + s.cond + "} filter: {inLibrary: {equalTo: true}}) { totalCount }")
			}
			body = map[string]any{"operationName": "Counts", "query": "query Counts {" + q.String() + " }"}
		}
		hdr := map[string]string{}
		if conf.In("username") != "" {
			hdr["Authorization"] = c.basicHeader(conf)
		}
		v, _, err := c.PostJSON(ctx, "/api/graphql", body, hdr)
		if err != nil {
			return nil, err
		}
		if msg := get(Docs{"v": v}, "v", "errors.0.message"); msg != nil {
			return nil, errorText("Suwayomi: " + toString(msg))
		}
		data, _ := get(Docs{"v": v}, "v", "data").(map[string]any)
		counts := map[string]any{}
		if catDoc, ok := data["category"].(map[string]any); ok {
			n := make([]float64, len(suwayomiCounts))
			mangas, _ := get(Docs{"c": catDoc}, "c", "mangas.nodes").([]any)
			for _, m := range objs(mangas) {
				chs, _ := get(Docs{"m": m}, "m", "chapters.nodes").([]any)
				for _, ch := range objs(chs) {
					dl, _ := ch["isDownloaded"].(bool)
					rd, _ := ch["isRead"].(bool)
					for i, s := range suwayomiCounts {
						if match(s.dl, dl) && match(s.rd, rd) {
							n[i]++
						}
					}
				}
			}
			for i, s := range suwayomiCounts {
				counts[s.key] = n[i]
			}
		} else {
			for _, s := range suwayomiCounts {
				f, _ := num(get(Docs{"d": data}, "d", s.key+".totalCount"))
				counts[s.key] = f
			}
		}
		return Docs{"counts": counts}, nil
	})
	var fields []Field
	for i, s := range suwayomiCounts {
		fields = append(fields, Field{Key: s.key, Label: s.label, Format: FNumber, Default: i < 4,
			From: []string{"counts"}, Value: pathNum("counts", s.key)})
	}
	register(&Def{
		Slug: "suwayomi", Name: "Suwayomi", Apps: []string{"suwayomi"}, Upstream: up("suwayomi", "widget.js", "proxy.js", "component.jsx"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{userInput, passInput,
			{Name: "category", Label: "Category ID", Type: "text", Help: "Count one category only; empty = the whole library."}},
		Adapter:  adapter,
		AllowRPC: []string{"POST /api/graphql query"},
		Fields:   fields,
		Guide: Guide{
			Needs:    "Suwayomi's address, and its username and password if basic auth is on.",
			Steps:    []string{"The username and password are Suwayomi's basic-auth ones (server.conf: basicAuthUsername), if set."},
			ReadOnly: "Rackward sends one GraphQL query only (chapter counts); httpx refuses any request with a mutation before it leaves.",
			Failures: []string{"HTTP 401: the username or password is wrong.",
				"Suwayomi: an error about category: no category with that ID."},
		},
	})
}

// match: want 1 = must be true, 0 = must be false, -1 = either.
func match(want int, v bool) bool { return want < 0 || (want == 1) == v }
