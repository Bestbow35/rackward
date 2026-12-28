// Widget "kopia", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/kopia/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"regexp"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

var kopiaToken = regexp.MustCompile(`<meta name="kopia-csrf-token" content="([^"]+)"`)

func init() {
	from := []string{"sources"}
	// Kopia's API wants the token from its web page and the cookie that came with it next to the login.
	adapter := AdapterFunc(func(ctx context.Context, c *Client, _ *Conf, _ []string) (Docs, error) {
		page, _, err := c.Do(ctx, http.MethodGet, "/", nil, nil, false)
		var se *httpx.StatusError
		if err != nil && (!errors.As(err, &se) || se.Code != http.StatusNotFound) { // 404: a server without its web page
			return nil, err
		}
		hdr := map[string]string{}
		if m := kopiaToken.FindSubmatch(page); m != nil {
			hdr["X-Kopia-Csrf-Token"] = string(m[1])
		}
		v, err := c.GetJSON(ctx, "/api/v1/sources", hdr)
		return Docs{"sources": v}, err
	})
	source := func(d Docs, c *Conf) (map[string]any, error) {
		a, err := list(d, "sources", "sources")
		if err != nil {
			return nil, err
		}
		for _, s := range objs(a) {
			src, _ := s["source"].(map[string]any)
			if (c.In("snapshotHost") == "" || str(src, "host") == c.In("snapshotHost")) &&
				(c.In("snapshotPath") == "" || str(src, "path") == c.In("snapshotPath")) {
				return s, nil
			}
		}
		return nil, errorText("no snapshot source matches the host and path set")
	}
	f := func(fn func(s map[string]any) (any, error)) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			s, err := source(d, c)
			if err != nil {
				return nil, err
			}
			return fn(s)
		}
	}
	register(&Def{
		Slug: "kopia", Name: "Kopia", Apps: []string{"kopia"}, Upstream: up("kopia"),
		Auth: Auth{Kind: AuthBasic},
		Inputs: []Input{userInput, passInput,
			{Name: "snapshotHost", Label: "Snapshot host", Type: "text", Help: "Optional: show the source of this host."},
			{Name: "snapshotPath", Label: "Snapshot path", Type: "text", Help: "Optional: show the source of this path."}},
		Borrow:  []Borrow{{From: "source", Kind: "kopia", Inputs: map[string]string{"username": "username", "password": "password"}}},
		Adapter: adapter,
		Fields: []Field{
			{Key: "status", Label: "Status", Format: FText, Default: true, From: from, Value: f(func(s map[string]any) (any, error) {
				return capitalise(str(s, "status")), nil
			})},
			{Key: "size", Label: "Size", Format: FBytes, Default: true, From: from, Value: f(func(s map[string]any) (any, error) {
				return getNum(Docs{"s": s}, "s", "lastSnapshot.stats.totalSize")
			})},
			{Key: "lastrun", Label: "Last run", Format: FDate, Default: true, From: from, Value: f(func(s map[string]any) (any, error) {
				if e, _ := num(get(Docs{"s": s}, "s", "lastSnapshot.stats.errorCount")); e > 0 {
					return "Failed", nil
				}
				return get(Docs{"s": s}, "s", "lastSnapshot.startTime"), nil
			})},
			{Key: "nextrun", Label: "Next run", Format: FDate, Default: true, From: from, Value: f(func(s map[string]any) (any, error) {
				return s["nextSnapshotTime"], nil
			})},
		},
		Guide: Guide{
			Needs: "The Kopia server's address (kopia server start, port 51515) and its username and password.",
			Steps: []string{"Use the --server-username and --server-password the server was started with.",
				"With several sources, set the host and path of the one to show; otherwise the first is shown."},
			ReadOnly: "Rackward sends only GET / (for the token Kopia wants) and GET /api/v1/sources; it never starts a snapshot.",
			Failures: []string{"HTTP 401: wrong server username or password.",
				"TLS errors: Kopia uses a self-signed certificate by default; tick Don't verify its certificate."},
		},
	})
}
