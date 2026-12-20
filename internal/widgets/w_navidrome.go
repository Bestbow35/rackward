// Widget "navidrome", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/navidrome/widget.js and component.jsx. Homepage is licensed
// under the GNU GPL v3.0; this is a changed version: rewritten in Go for
// Rackward's server-side engine. It takes the password and makes a new salted
// Subsonic token for every read (Homepage asks for a token and a salt).

package widgets

import (
	"context"
	"crypto/md5" //nolint:gosec // the Subsonic API's token is md5(password + salt) by its spec
	"crypto/rand"
	"encoding/hex"
	"net/url"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		salt := make([]byte, 8)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
		s := hex.EncodeToString(salt)
		sum := md5.Sum([]byte(conf.In("password") + s)) //nolint:gosec // the Subsonic API's token
		q := url.Values{"u": {conf.In("username")}, "t": {hex.EncodeToString(sum[:])}, "s": {s},
			"v": {"1.16.1"}, "c": {"rackward"}, "f": {"json"}}
		if conf.In("username") == "" { // a media app with an API key (Navidrome 0.65 and newer)
			q = url.Values{"apiKey": {conf.In("password")}, "v": {"1.16.1"}, "c": {"rackward"}, "f": {"json"}}
		}
		v, err := c.GetJSON(ctx, "/rest/getNowPlaying?"+q.Encode(), nil)
		if err != nil {
			return nil, err
		}
		if st, _ := get(Docs{"v": v}, "v", "subsonic-response.status").(string); st != "ok" {
			msg, _ := get(Docs{"v": v}, "v", "subsonic-response.error.message").(string)
			return nil, errorText("Navidrome: " + defaultStr(msg, "the request failed"))
		}
		return Docs{"nowplaying": v}, nil
	})
	entries := func(d Docs) []map[string]any {
		a, _ := get(d, "nowplaying", "subsonic-response.nowPlaying.entry").([]any)
		return objs(a)
	}
	from := []string{"nowplaying"}
	register(&Def{
		Slug: "navidrome", Name: "Navidrome", Apps: []string{"navidrome"}, Upstream: up("navidrome"),
		Auth:    Auth{Kind: AuthSession},
		Borrow:  []Borrow{{From: "media", Kind: "navidrome", Inputs: map[string]string{"username": "username", "password": "password"}}},
		Inputs:  []Input{required(userInput), required(passInput)},
		Adapter: adapter,
		Fields: []Field{
			{Key: "playing", Label: "Playing", Format: FNumber, From: from,
				Value: func(d Docs, _ *Conf) (any, error) { return float64(len(entries(d))), nil }},
			{Key: "nowplaying", Label: "Now playing", Format: FList, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					items := []Item{}
					for _, e := range entries(d) {
						title := str(e, "title")
						if a := str(e, "artist"); a != "" {
							title = a + " - " + title
						}
						items = append(items, Item{Title: title, Sub: joinSub(str(e, "album"), str(e, "username"))})
					}
					return items, nil
				}},
		},
		Guide: Guide{
			Needs: "Navidrome's address, and a user's name and password.",
			Steps: []string{"Make a Navidrome user that isn't an admin and type its name and password here.",
				"Rackward sends a salted token (Subsonic's md5(password + salt)), never the password itself.",
				"If Navidrome is on the Media page already, pick Use the media app and type nothing."},
			ReadOnly: "Rackward sends only GET requests to Navidrome's Subsonic API, and only getNowPlaying (httpx refuses anything else before it leaves).",
			Failures: []string{"Navidrome: Wrong username or password: check them.",
				"Now playing stays empty: nothing is playing right now."},
		},
	})
}
