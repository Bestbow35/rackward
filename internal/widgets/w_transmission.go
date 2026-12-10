// Widget "transmission", ported from gethomepage/homepage v2.9.1
// (HOMEPAGE_REF): src/widgets/transmission/widget.js, proxy.js and
// component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the RPC
// path is fixed at /transmission/rpc, so the guard can check it.

package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// transmissionGet is the one call: the torrent list, with the fields shown.
var transmissionGet = map[string]any{"method": "torrent-get", "arguments": map[string]any{
	"fields": []string{"name", "percentDone", "status", "rateDownload", "rateUpload", "eta"}}}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		basic := map[string]string{}
		post := func() (any, http.Header, error) {
			hdr := map[string]string{}
			if sid := c.Session["sid"]; sid != "" {
				hdr["X-Transmission-Session-Id"] = sid
			}
			for k, v := range basic {
				hdr[k] = v
			}
			return c.PostJSON(ctx, "/transmission/rpc", transmissionGet, hdr)
		}
		if conf.In("username") != "" || conf.In("password") != "" {
			basic["Authorization"] = c.basicHeader(conf)
		}
		v, h, err := post()
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusConflict && h.Get("X-Transmission-Session-Id") != "" {
			// Transmission's CSRF handshake: repeat with the session ID it sent.
			c.Session["sid"] = h.Get("X-Transmission-Session-Id")
			v, _, err = post()
		}
		if err != nil {
			return nil, err
		}
		if r, _ := get(Docs{"v": v}, "v", "result").(string); r != "success" {
			return nil, errorText("Transmission: " + defaultStr(r, "no result"))
		}
		return Docs{"torrents": v}, nil
	})
	torrents := func(d Docs) ([]torrent, error) {
		a, err := list(d, "torrents", "arguments.torrents")
		if err != nil {
			return nil, err
		}
		states := []string{"stopped", "check pending", "checking", "download pending", "downloading", "seed pending", "seeding"}
		var out []torrent
		for _, m := range objs(a) {
			p, _ := num(m["percentDone"])
			dl, _ := num(m["rateDownload"])
			ul, _ := num(m["rateUpload"])
			st, _ := num(m["status"])
			eta, _ := num(m["eta"])
			state := ""
			if i := int(st); i >= 0 && i < len(states) {
				state = states[i]
			}
			out = append(out, torrent{name: str(m, "name"), state: state, progress: p * 100, down: dl, up: ul,
				done: p == 1, leeching: p < 1 && (st == 3 || st == 4), eta: eta})
		}
		return out, nil
	}
	register(&Def{
		Slug: "transmission", Name: "Transmission", Apps: []string{"transmission"},
		Upstream: up("transmission", "widget.js", "proxy.js", "component.jsx"),
		Auth:     Auth{Kind: AuthSession},
		Inputs:   []Input{userInput, passInput},
		Adapter:  adapter,
		AllowRPC: []string{"POST /transmission/rpc torrent-get"},
		Fields:   torrentFields([]string{"torrents"}, torrents, false),
		Guide: Guide{
			Needs: "Transmission's Web UI address (port 9091), and its username and password if it asks for them.",
			Steps: []string{"The username and password are the RPC ones (settings.json: rpc-username, rpc-password).",
				"If rpc-whitelist is on, add Rackward's address to it."},
			ReadOnly: "Rackward sends one RPC call only: torrent-get, which reads the torrent list. Any other method (adding, starting or removing torrents) is refused before it leaves.",
			Failures: []string{"HTTP 401: the username or password is wrong.",
				"HTTP 403: rpc-whitelist doesn't hold Rackward's address.",
				"HTTP 404: Transmission's RPC isn't at /transmission/rpc (a changed rpc-url); Rackward reads only that path."},
		},
	})
}
