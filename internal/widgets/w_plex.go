// Widget "plex", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/plex/widget.js, proxy.js and component.jsx. Homepage is licensed
// under the GNU GPL v3.0; this is a changed version: rewritten in Go for
// Rackward's server-side engine, reading Plex's JSON answers (not XML), with
// now playing added (decision 0065: M33's lists start with Plex).

package widgets

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// plexCountsEvery: library sizes change slowly; Homepage caches them 10 min.
const plexCountsEvery = 10 * time.Minute

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		docs := Docs{}
		want := map[string]bool{}
		for _, n := range need {
			want[n] = true
		}
		if want["sessions"] {
			v, err := c.GetJSON(ctx, "/status/sessions", nil)
			if err != nil {
				return nil, err
			}
			docs["sessions"] = v
		}
		if want["counts"] {
			counts, err := plexCounts(ctx, c)
			if err != nil {
				return nil, err
			}
			docs["counts"] = counts
		}
		return docs, nil
	})
	count := func(k string) func(Docs, *Conf) (any, error) { return pathNum("counts", k) }
	register(&Def{
		Slug: "plex", Name: "Plex", Apps: []string{"plex"}, Upstream: up("plex", "widget.js", "proxy.js", "component.jsx"),
		Auth:    Auth{Kind: AuthHeader, Name: "X-Plex-Token"},
		Inputs:  []Input{keyInput("Plex token", "The X-Plex-Token of the server's owner or a managed user.")},
		Adapter: adapter,
		Fields: []Field{
			{Key: "streams", Label: "Streams", Format: FNumber, Default: true, From: []string{"sessions"},
				Value: func(d Docs, _ *Conf) (any, error) {
					if v, ok := num(get(d, "sessions", "MediaContainer.size")); ok {
						return v, nil
					}
					return 0.0, nil
				}},
			{Key: "albums", Label: "Albums", Format: FNumber, Default: true, From: []string{"counts"}, Value: count("albums")},
			{Key: "movies", Label: "Movies", Format: FNumber, Default: true, From: []string{"counts"}, Value: count("movies")},
			{Key: "tv", Label: "TV shows", Format: FNumber, Default: true, From: []string{"counts"}, Value: count("tv")},
			{Key: "nowplaying", Label: "Now playing", Format: FList, From: []string{"sessions"}, Value: plexNowPlaying},
		},
		Borrow: []Borrow{{From: "media", Kind: "plex", Inputs: map[string]string{"key": "api_key"}}},
		Guide: mediaGuide("Plex", []string{
			"Sign in to Plex Web, open any item's ⋯ → Get Info → View XML, and copy the X-Plex-Token from the address.",
			"A managed user's token sees only that user's libraries; the owner's sees everything. Either works.",
		}, "Streams stay 0 with a managed user's token: only the owner sees everyone's streams."),
	})
}

// plexCounts sums movies, shows and albums over the libraries, at most every
// plexCountsEvery (kept in the client's session).
func plexCounts(ctx context.Context, c *Client) (map[string]any, error) {
	if at, err := time.Parse(time.RFC3339, c.Session["counts_at"]); err == nil && time.Since(at) < plexCountsEvery {
		out := map[string]any{}
		for _, k := range []string{"movies", "tv", "albums"} {
			f, _ := strconv.ParseFloat(c.Session["counts_"+k], 64)
			out[k] = f
		}
		return out, nil
	}
	v, err := c.GetJSON(ctx, "/library/sections", nil)
	if err != nil {
		return nil, err
	}
	dirs, _ := Lookup(v, "MediaContainer.Directory")
	arr, _ := dirs.([]any)
	totals := map[string]float64{}
	for _, m := range objs(arr) {
		typ, key := str(m, "type"), str(m, "key")
		var bucket, path string
		switch typ {
		case "movie":
			bucket, path = "movies", "/library/sections/"+key+"/all"
		case "show":
			bucket, path = "tv", "/library/sections/"+key+"/all"
		case "artist":
			bucket, path = "albums", "/library/sections/"+key+"/albums"
		default:
			continue
		}
		if strings.ContainsAny(key, "/?#") {
			continue
		}
		lv, err := c.GetJSON(ctx, path+"?X-Plex-Container-Start=0&X-Plex-Container-Size=0", nil)
		if err != nil {
			return nil, fmt.Errorf("library %s: %w", key, err)
		}
		n, ok := num(get(Docs{"l": lv}, "l", "MediaContainer.totalSize"))
		if !ok {
			n, _ = num(get(Docs{"l": lv}, "l", "MediaContainer.size"))
		}
		totals[bucket] += n
	}
	out := map[string]any{}
	c.Session["counts_at"] = time.Now().UTC().Format(time.RFC3339)
	for _, k := range []string{"movies", "tv", "albums"} {
		out[k] = totals[k]
		c.Session["counts_"+k] = strconv.FormatFloat(totals[k], 'f', -1, 64)
	}
	return out, nil
}

// plexNowPlaying lists what's playing: title, who, and how far.
func plexNowPlaying(d Docs, _ *Conf) (any, error) {
	md, _ := Lookup(d["sessions"], "MediaContainer.Metadata")
	arr, _ := md.([]any)
	items := []Item{}
	for _, m := range objs(arr) {
		title := str(m, "title")
		if gp := str(m, "grandparentTitle"); gp != "" {
			title = gp + " · " + title
		}
		var who []string
		if u, ok := m["User"].(map[string]any); ok && str(u, "title") != "" {
			who = append(who, str(u, "title"))
		}
		if p, ok := m["Player"].(map[string]any); ok && str(p, "state") != "" {
			who = append(who, str(p, "state"))
		}
		it := Item{Title: title, Sub: strings.Join(who, " · ")}
		off, ok1 := num(m["viewOffset"])
		dur, ok2 := num(m["duration"])
		if ok1 && ok2 && dur > 0 {
			p := off / dur * 100
			it.Progress = &p
		}
		items = append(items, it)
	}
	return items, nil
}
