// Widget "komodo", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/komodo/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"sort"
)

// komodoReads are Komodo's read requests: its /read endpoint takes the call
// in the body ({"type": …}).
var komodoReads = map[string]string{
	"containers": `{"type":"GetDockerContainersSummary","params":{}}`,
	"stacks":     `{"type":"GetStacksSummary","params":{}}`,
	"servers":    `{"type":"GetServersSummary","params":{}}`,
}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		docs := Docs{}
		for _, n := range need {
			b, _, err := c.Do(ctx, "POST", "/read", []byte(komodoReads[n]),
				map[string]string{"X-API-Key": conf.In("key"), "X-API-Secret": conf.In("secret")}, true)
			if err != nil {
				return nil, err
			}
			if docs[n], err = decode(b, "/read"); err != nil {
				return nil, err
			}
		}
		return docs, nil
	})
	var allow []string
	for _, b := range komodoReads {
		allow = append(allow, "POST /read "+b)
	}
	sort.Strings(allow)
	n := func(doc, key string) func(Docs, *Conf) (any, error) { return pathNum(doc, key) }
	ratio := func(doc, a, b string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			x, err := getNum(d, doc, a)
			if err != nil {
				return nil, err
			}
			y, _ := getNum(d, doc, b)
			return ofTotal(x, y), nil
		}
	}
	c, s, v := []string{"containers"}, []string{"stacks"}, []string{"servers"}
	register(&Def{
		Slug: "komodo", Name: "Komodo", Apps: []string{"komodo"}, Upstream: up("komodo", "widget.js", "proxy.js", "component.jsx"),
		Auth:      Auth{Kind: AuthSession},
		Inputs:    []Input{keyInput("API key", "Settings → API Keys."), required(Input{Name: "secret", Label: "API secret", Type: "password", Secret: true})},
		Adapter:   adapter,
		AllowBody: allow,
		Fields: []Field{
			{Key: "servers", Label: "Servers healthy", Format: FText, From: v, Value: ratio("servers", "healthy", "total")},
			{Key: "stacks", Label: "Stacks running", Format: FText, From: s, Value: ratio("stacks", "running", "total")},
			{Key: "containers", Label: "Containers running", Format: FText, From: c, Value: ratio("containers", "running", "total")},
			{Key: "total", Label: "Containers", Format: FNumber, Default: true, From: c, Value: n("containers", "total")},
			{Key: "running", Label: "Running", Format: FNumber, Default: true, From: c, Value: n("containers", "running")},
			{Key: "stopped", Label: "Stopped", Format: FNumber, Default: true, From: c, Value: n("containers", "stopped")},
			{Key: "unhealthy", Label: "Unhealthy", Format: FNumber, Default: true, From: c, Value: n("containers", "unhealthy")},
			{Key: "unknown", Label: "Unknown", Format: FNumber, From: c, Value: n("containers", "unknown")},
			{Key: "stacks_total", Label: "Stacks", Format: FNumber, From: s, Value: n("stacks", "total")},
			{Key: "stacks_down", Label: "Stacks down", Format: FNumber, From: s, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := getNum(d, "stacks", "stopped")
				if err != nil {
					return nil, err
				}
				b, _ := getNum(d, "stacks", "down")
				return a + b, nil
			}},
			{Key: "stacks_unhealthy", Label: "Stacks unhealthy", Format: FNumber, From: s, Value: n("stacks", "unhealthy")},
		},
		Borrow: []Borrow{{From: "source", Kind: "komodo", Inputs: map[string]string{"key": "api_key", "secret": "api_secret"}}},
		Guide: Guide{
			Needs: "Komodo Core's address, and an API key and secret.",
			Steps: []string{"Make a service user (rackward) without admin rights and give it Read on the servers and stacks to count.",
				"Settings → API Keys → New for that user; copy the key and the secret."},
			ReadOnly: "Rackward sends three fixed requests to Komodo's /read endpoint (container, stack and server summaries); /write and /execute are never called, and any other body is refused before it leaves.",
			Failures: []string{"HTTP 401: wrong key or secret.", "Zeros: the user has no Read permission on those resources."},
		},
	})
}
