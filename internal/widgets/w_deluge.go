// Widget "deluge", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/deluge/widget.js, proxy.js and component.jsx, and
// src/utils/proxy/handlers/jsonrpc.js. Homepage is licensed under the GNU GPL
// v3.0; this is a changed version: rewritten in Go for Rackward's server-side
// engine.

package widgets

import (
	"context"
)

// delugeFields are the torrent keys web.update_ui is asked for.
var delugeFields = []string{"queue", "name", "total_wanted", "state", "progress", "download_payload_rate",
	"upload_payload_rate", "total_remaining", "eta"}

func init() {
	call := func(ctx context.Context, c *Client, method string, params any) (map[string]any, error) {
		v, _, err := c.PostJSON(ctx, "/json", map[string]any{"method": method, "params": params, "id": 1}, nil)
		if err != nil {
			return nil, err
		}
		m, _ := v.(map[string]any)
		return m, nil
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		update := func() (map[string]any, error) {
			return call(ctx, c, "web.update_ui", []any{delugeFields, map[string]any{}})
		}
		m, err := update()
		if err != nil {
			return nil, err
		}
		if code, _ := num(get(Docs{"m": m}, "m", "error.code")); code == 1 {
			// Not signed in (or the session expired): log in, then read again.
			lm, err := call(ctx, c, "auth.login", []any{conf.In("password")})
			if err != nil {
				return nil, err
			}
			if ok, _ := lm["result"].(bool); !ok {
				return nil, errorText("Deluge refused the password")
			}
			if m, err = update(); err != nil {
				return nil, err
			}
		}
		if msg, _ := get(Docs{"m": m}, "m", "error.message").(string); msg != "" {
			return nil, errorText("Deluge: " + msg)
		}
		return Docs{"ui": m["result"]}, nil
	})
	torrents := func(d Docs) ([]torrent, error) {
		ts, ok := get(d, "ui", "torrents").(map[string]any)
		if !ok {
			return nil, errorText("Deluge sent no torrents")
		}
		var out []torrent
		for _, v := range ts {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			left, _ := num(m["total_remaining"])
			p, _ := num(m["progress"])
			dl, _ := num(m["download_payload_rate"])
			ul, _ := num(m["upload_payload_rate"])
			eta, _ := num(m["eta"])
			out = append(out, torrent{name: str(m, "name"), state: str(m, "state"), progress: p, down: dl, up: ul,
				done: left == 0, leeching: str(m, "state") == "Downloading", eta: eta})
		}
		return out, nil
	}
	register(&Def{
		Slug: "deluge", Name: "Deluge", Apps: []string{"deluge"},
		Upstream: up("deluge", "widget.js", "proxy.js", "component.jsx") + "; src/utils/proxy/handlers/jsonrpc.js",
		Auth:     Auth{Kind: AuthSession},
		Inputs:   []Input{required(Input{Name: "password", Label: "Web UI password", Type: "password", Secret: true})},
		Adapter:  adapter,
		AllowRPC: []string{"POST /json web.update_ui", "POST /json auth.login"},
		Fields:   torrentFields([]string{"ui"}, torrents, false),
		Guide: Guide{
			Needs:    "The Deluge Web UI's address (port 8112) and its password.",
			Steps:    []string{"The Web UI password is the one you type in Deluge's browser login (Preferences → Interface)."},
			ReadOnly: "Rackward sends two JSON-RPC calls only: auth.login and web.update_ui, which reads the torrent list. Any other method is refused before it leaves.",
			Failures: []string{"Deluge refused the password: check it in Preferences → Interface.",
				"\"Not connected\" errors: the Web UI isn't connected to a daemon; connect it in the Connection Manager."},
		},
	})
}
