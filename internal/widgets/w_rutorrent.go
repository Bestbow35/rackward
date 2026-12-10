// Widget "rutorrent", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/rutorrent/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine.

package widgets

import "errors"

// ruTorrent's httprpc list: each torrent is an array of these positions.
const (
	rtState    = 3
	rtName     = 4
	rtSize     = 5
	rtDone     = 8
	rtUpRate   = 11
	rtDownRate = 12
	rtLeft     = 19
)

func init() {
	torrents := func(d Docs) ([]torrent, error) {
		ts, ok := get(d, "list", "t").(map[string]any)
		if !ok {
			if a, isList := get(d, "list", "t").([]any); isList && len(a) == 0 {
				return nil, nil // no torrents: PHP sends an empty list
			}
			return nil, errors.New("ruTorrent sent no torrent list")
		}
		at := func(a []any, i int) any {
			if i < len(a) {
				return a[i]
			}
			return nil
		}
		var out []torrent
		for _, v := range ts {
			a, ok := v.([]any)
			if !ok {
				continue
			}
			size, _ := num(at(a, rtSize))
			done, _ := num(at(a, rtDone))
			left, _ := num(at(a, rtLeft))
			up, _ := num(at(a, rtUpRate))
			dl, _ := num(at(a, rtDownRate))
			active := toString(at(a, rtState)) == "1"
			state := "stopped"
			if active {
				state = "started"
			}
			out = append(out, torrent{name: toString(at(a, rtName)), state: state, progress: pct(done, size),
				down: dl, up: up, done: left == 0, leeching: active && left > 0})
		}
		return out, nil
	}
	fields := torrentFields([]string{"list"}, torrents, false)
	fields[0].Default, fields[2].Default = false, false // Homepage shows active, upload and download
	register(&Def{
		Slug: "rutorrent", Name: "ruTorrent", Apps: []string{"rutorrent"}, Upstream: up("rutorrent", "widget.js", "proxy.js", "component.jsx"),
		Auth:   Auth{Kind: AuthBasic},
		Inputs: []Input{userInput, passInput},
		Endpoints: []Endpoint{{Name: "list", Path: "/plugins/httprpc/action.php", Method: "POST", Body: "mode=list",
			Header: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}}},
		AllowBody: []string{"POST /plugins/httprpc/action.php mode=list"},
		Fields: append([]Field{
			{Key: "active", Label: "Active", Format: FNumber, Default: true, From: []string{"list"},
				Value: func(d Docs, _ *Conf) (any, error) {
					ts, err := torrents(d)
					n := 0
					for _, t := range ts {
						if t.state == "started" {
							n++
						}
					}
					return float64(n), err
				}},
		}, fields[1], fields[3], fields[0], fields[2], fields[4]),
		Guide: Guide{
			Needs: "ruTorrent's address with its httprpc plugin, and the web server's username and password if it asks.",
			Steps: []string{"ruTorrent's httprpc plugin must be on (it is in most installs).",
				"The username and password are the web server's (HTTP basic auth in front of ruTorrent), if any."},
			ReadOnly: "Rackward sends one request only: POST mode=list, the torrent list. Any other body (starting, stopping or removing) is refused before it leaves.",
			Failures: []string{"HTTP 404: the httprpc plugin is off or missing.",
				"HTTP 401: the web server's username or password is wrong."},
		},
	})
}
