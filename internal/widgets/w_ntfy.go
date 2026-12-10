// Widget "ntfy", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/ntfy/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

func init() {
	last := func(d Docs) map[string]any {
		s, _ := d["messages"].(string)
		var out map[string]any
		for _, line := range strings.Split(s, "\n") {
			var m map[string]any
			if json.Unmarshal([]byte(strings.TrimSpace(line)), &m) == nil && (m["event"] == nil || m["event"] == "message") {
				out = m
			}
		}
		return out
	}
	val := func(f func(m map[string]any) any) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			m := last(d)
			if m == nil {
				return nil, nil // none since ntfy's cache began
			}
			return f(m), nil
		}
	}
	prio := []string{"", "min", "low", "default", "high", "urgent"}
	from := []string{"messages"}
	register(&Def{
		Slug: "ntfy", Name: "ntfy", Apps: []string{"ntfy"}, Upstream: up("ntfy"),
		Inputs: []Input{required(Input{Name: "topic", Label: "Topic", Type: "text"}),
			optKey("Access token", "Account → Access tokens (or a user below; empty for a public topic)."), userInput, passInput},
		Adapter: AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
			b, _, err := c.Do(ctx, http.MethodGet, "/{topic}/json?poll=1&since=latest", nil, keyOrBasic("Authorization", "Bearer ")(conf), false)
			return Docs{"messages": string(b)}, err
		}),
		Fields: []Field{
			{Key: "title", Label: "Title", Format: FText, Default: true, From: from, Value: val(func(m map[string]any) any { return m["title"] })},
			{Key: "message", Label: "Message", Format: FText, Default: true, From: from, Value: val(func(m map[string]any) any { return m["message"] })},
			{Key: "priority", Label: "Priority", Format: FText, Default: true, From: from, Value: val(func(m map[string]any) any {
				p, ok := num(m["priority"])
				if !ok || p < 1 || p > 5 {
					p = 3
				}
				return prio[int(p)]
			})},
			{Key: "lastReceived", Label: "Received", Format: FDate, Default: true, From: from, Value: val(func(m map[string]any) any { return m["time"] })},
			{Key: "tags", Label: "Tags", Format: FText, From: from, Value: val(func(m map[string]any) any {
				var t []string
				a, _ := m["tags"].([]any)
				for _, x := range a {
					t = append(t, toString(x))
				}
				if len(t) == 0 {
					return nil
				}
				return strings.Join(t, ", ")
			})},
		},
		Guide: Guide{
			Needs: "ntfy's address and the topic, plus a token or user that may read it if the topic isn't public.",
			Steps: []string{"Make a read-only user: ntfy user add rackward, then ntfy access rackward <topic> read-only.",
				"Then ntfy token add rackward, and paste the token (or give the user name and password)."},
			ReadOnly: "Rackward polls the topic with GET (poll=1, the last message only); a read-only user can't publish.",
			Failures: []string{"HTTP 403: the user may not read the topic.",
				"Nothing shows: no message since ntfy's cache began (12 hours by default)."},
		},
	})
}
