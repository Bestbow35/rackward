// Widget "fileflows", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/fileflows/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine.

package widgets

import "context"

func init() {
	// Version 1 answers /api/status; newer versions only /webhook/fenrus, with
	// capitalised keys. The adapter reads the one the version says and names it "status".
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		path := "/api/status"
		if conf.In("version") == "2" {
			path = "/webhook/fenrus"
		}
		v, err := c.GetJSON(ctx, path, nil)
		if err != nil {
			return nil, err
		}
		return Docs{"status": v}, nil
	})
	pick := func(v1, v2 string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			if c.In("version") == "2" {
				return getNum(d, "status", v2)
			}
			return getNum(d, "status", v1)
		}
	}
	from := []string{"status"}
	register(&Def{
		Slug: "fileflows", Name: "FileFlows", Apps: []string{"fileflows"}, Upstream: up("fileflows"),
		Auth: Auth{Kind: AuthNone},
		Inputs: []Input{{Name: "version", Label: "API", Type: "select", Options: []string{"1", "2"}, Default: "1",
			Help: "1: /api/status (older versions). 2: /webhook/fenrus (newer versions, where /api needs a subscription)."}},
		Adapter: adapter,
		Fields: []Field{
			{Key: "queue", Label: "Queue", Format: FNumber, Default: true, From: from, Value: pick("queue", "Unprocessed")},
			{Key: "processing", Label: "Processing", Format: FNumber, Default: true, From: from, Value: pick("processing", "Processing")},
			{Key: "processed", Label: "Processed", Format: FNumber, Default: true, From: from, Value: pick("processed", "Processed")},
			{Key: "time", Label: "Time", Format: FText, Default: true, From: from,
				Value: func(d Docs, c *Conf) (any, error) {
					if c.In("version") == "2" {
						return nil, errNotOnVersion
					}
					if s, _ := get(d, "status", "time").(string); s != "" {
						return s, nil
					}
					return "0:00", nil
				}},
			{Key: "failed", Label: "Failed", Format: FNumber, From: from,
				Value: func(d Docs, c *Conf) (any, error) {
					if c.In("version") != "2" {
						return nil, errNotOnVersion
					}
					return getNum(d, "status", "Failed")
				}},
		},
		Borrow: []Borrow{{From: "media", Kind: "fileflows", Inputs: map[string]string{}}},
		Guide: Guide{
			Needs:    "FileFlows' address. No key: its status is open to anyone who can reach it.",
			Steps:    []string{"Use FileFlows' web address (port 19200 by default).", "On a newer FileFlows pick API 2."},
			ReadOnly: "Rackward only reads the status with GET; it never starts, stops or changes a flow.",
			Failures: []string{"HTTP 404 or a page that isn't JSON on API 1: newer versions keep /api behind a subscription; pick API 2."},
		},
	})
}
