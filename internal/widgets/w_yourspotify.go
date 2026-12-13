// Widget "yourspotify", ported from gethomepage/homepage v2.9.1
// (HOMEPAGE_REF): src/widgets/yourspotify/widget.js and component.jsx.
// Homepage is licensed under the GNU GPL v3.0; this is a changed version:
// rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"net/url"
	"time"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		start := time.Now().UTC()
		switch conf.In("period") {
		case "day":
			start = start.AddDate(0, 0, -1)
		case "month":
			start = start.AddDate(0, -1, 0)
		case "year":
			start = start.AddDate(-1, 0, 0)
		case "all":
			start = time.Date(2006, 4, 23, 0, 0, 0, 0, time.UTC) // Spotify's start, as Homepage
		default:
			start = start.AddDate(0, 0, -7)
		}
		q := url.Values{"timeSplit": {"all"}, "start": {start.Format("2006-01-02T15:04:05.000Z")}}
		paths := map[string]string{"songs": "songs_per", "time": "time_per", "artists": "different_artists_per"}
		docs := Docs{}
		for _, n := range need {
			v, err := c.GetJSON(ctx, "/spotify/"+paths[n]+"?"+q.Encode(), nil)
			if err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
	register(&Def{
		Slug: "yourspotify", Name: "Your Spotify", Apps: []string{"your-spotify"}, Upstream: up("yourspotify"),
		Auth: Auth{Kind: AuthQuery, Name: "token"},
		Inputs: []Input{keyInput("Public token", "Settings → Account → Public token."),
			{Name: "period", Label: "Period", Type: "select", Options: []string{"day", "week", "month", "year", "all"}, Default: "week"}},
		URLHelp: "Your Spotify's API (server) address, not the web client's.",
		Adapter: adapter,
		Fields: []Field{
			{Key: "songs", Label: "Songs", Format: FNumber, Default: true, From: []string{"songs"}, Value: numOr0("songs", "0.count")},
			{Key: "time", Label: "Time", Format: FDuration, Default: true, From: []string{"time"},
				Value: func(d Docs, _ *Conf) (any, error) {
					f, _ := num(get(d, "time", "0.count"))
					return f / 1000, nil
				}},
			{Key: "artists", Label: "Artists", Format: FNumber, Default: true, From: []string{"artists"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, _ := get(d, "artists", "0.artists").([]any)
					return float64(len(a)), nil
				}},
		},
		Guide: Guide{
			Needs: "Your Spotify's server (API) address and a public token.",
			Steps: []string{"In Your Spotify open Settings → Account and generate the public token.",
				"The public token can only read your statistics."},
			ReadOnly: "The public token only reads, and Rackward sends only GET requests (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401 or 403: the token was regenerated or revoked.",
				"Not a JSON answer: the address is the web client's; use the server's (API) address."},
		},
	})
}
