// Widget "qbittorrent", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/qbittorrent/widget.js, proxy.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

var qbitSeeding = []string{"uploading", "stalledUP", "forcedUP"}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		v, err := c.GetJSON(ctx, "/api/v2/torrents/info", nil)
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusForbidden && conf.In("username") != "" {
			// Not signed in (or the session expired): log in, then read again.
			form := url.Values{"username": {conf.In("username")}, "password": {conf.In("password")}}
			b, _, lerr := c.Do(ctx, http.MethodPost, "/api/v2/auth/login", []byte(form.Encode()),
				map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Referer": c.URL("")}, true)
			// A wrong password: 200 "Fails.", from 5.2 on 401. The right one: 200 "Ok.", from 5.2 on 204 without text.
			if (errors.As(lerr, &se) && se.Code == http.StatusUnauthorized) || strings.TrimSpace(string(b)) == "Fails." {
				return nil, errors.New("qBittorrent refused the username or password")
			}
			if lerr != nil {
				return nil, lerr
			}
			v, err = c.GetJSON(ctx, "/api/v2/torrents/info", nil)
		}
		if err != nil {
			return nil, err
		}
		return Docs{"torrents": v}, nil
	})
	from := []string{"torrents"}
	torrents := func(d Docs) ([]map[string]any, error) {
		a, err := list(d, "torrents", "")
		if err != nil {
			return nil, err
		}
		return objs(a), nil
	}
	count := func(ok func(map[string]any) bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			ts, err := torrents(d)
			if err != nil {
				return nil, err
			}
			n := 0
			for _, t := range ts {
				if ok(t) {
					n++
				}
			}
			return float64(n), nil
		}
	}
	rate := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "torrents", "")
			if err != nil {
				return nil, err
			}
			return sumOf(a, key) * 8, nil // bytes/s → bits/s
		}
	}
	done := func(t map[string]any) bool { p, _ := num(t["progress"]); return p == 1 }
	register(&Def{
		Slug: "qbittorrent", Name: "qBittorrent", Apps: []string{"qbittorrent"},
		Upstream: up("qbittorrent", "widget.js", "proxy.js", "component.jsx"),
		Auth:     Auth{Kind: AuthSession},
		Inputs: []Input{
			{Name: "username", Label: "Username", Type: "text", Help: "Leave empty when the Web UI skips the login for Rackward's address."},
			passInput,
		},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/v2/auth/login"},
		Fields: []Field{
			{Key: "leech", Label: "Leech", Format: FNumber, Default: true, From: from,
				Value: count(func(t map[string]any) bool { return !done(t) })},
			{Key: "download", Label: "Download", Format: FBitRate, Default: true, From: from, Value: rate("dlspeed")},
			{Key: "seed", Label: "Seed", Format: FNumber, Default: true, From: from,
				Value: count(func(t map[string]any) bool { return slices.Contains(qbitSeeding, str(t, "state")) })},
			{Key: "upload", Label: "Upload", Format: FBitRate, Default: true, From: from, Value: rate("upspeed")},
			{Key: "complete", Label: "Complete", Format: FNumber, From: from, Value: count(done)},
			{Key: "leechProgress", Label: "Downloading", Format: FList, From: from, Value: qbitLeeching},
		},
		Borrow: []Borrow{{From: "media", Kind: "qbittorrent", Inputs: map[string]string{}}},
		Guide: Guide{
			Needs: "qBittorrent's Web UI address. A username and password only if the Web UI asks Rackward to log in; " +
				"if qBittorrent is on the Media page already, pick *Use the media app*.",
			Steps: []string{"Tools → Options → Web UI: note the port.",
				"Either tick *Bypass authentication for clients in whitelisted IP subnets* and add Rackward's address, or type the Web UI's username and password here."},
			ReadOnly: "Rackward sends GET requests, and one POST: the login. Adding, pausing or deleting torrents is refused before it leaves.",
			Failures: []string{"HTTP 403: the Web UI wants a login; add the username and password, or whitelist Rackward's address.",
				"qBittorrent refused the username or password: check them; too many failures ban the address for a while."},
		},
	})
}

// qbitLeeching lists the torrents downloading, most active first (Homepage's order).
func qbitLeeching(d Docs, _ *Conf) (any, error) {
	a, err := list(d, "torrents", "")
	if err != nil {
		return nil, err
	}
	order := []string{"downloading", "forcedDL", "metaDL", "forcedMetaDL", "checkingDL", "stalledDL", "queuedDL", "pausedDL"}
	var ts []map[string]any
	for _, t := range objs(a) {
		s := str(t, "state")
		if strings.Contains(s, "DL") || s == "downloading" {
			ts = append(ts, t)
		}
	}
	rank := func(s string) int {
		if i := slices.Index(order, s); i >= 0 {
			return i
		}
		return len(order)
	}
	sort.SliceStable(ts, func(i, j int) bool {
		ri, rj := rank(str(ts[i], "state")), rank(str(ts[j], "state"))
		if ri != rj {
			return ri < rj
		}
		pi, _ := num(ts[i]["progress"])
		pj, _ := num(ts[j]["progress"])
		return pi > pj
	})
	items := []Item{}
	for _, t := range ts {
		p, _ := num(t["progress"])
		p *= 100
		items = append(items, Item{Title: str(t, "name"), Sub: str(t, "state"), Progress: &p})
	}
	return items, nil
}
