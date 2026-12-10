package widgets

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Helpers the M33 widgets (media, books, downloads) share.

// byteRate is a field reading a byte rate (bytes/s) at path, shown as bits/s.
func byteRate(doc, path string) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) {
		f, err := getNum(d, doc, path)
		return f * 8, err
	}
}

// numOr0 reads a number at path; missing is 0 (Homepage's `?? 0`).
func numOr0(doc, path string) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) {
		if _, ok := d[doc]; !ok {
			return nil, fmt.Errorf("no %s answer", doc)
		}
		f, _ := num(get(d, doc, path))
		return f, nil
	}
}

// torrent is one transfer of a download client, in the shape the torrent
// widgets count and list.
type torrent struct {
	name     string
	state    string  // shown in the list
	progress float64 // 0–100
	down, up float64 // bytes/s
	done     bool    // complete (seeding or finished)
	leeching bool    // in the downloading list
	eta      float64 // seconds; <= 0 = unknown
}

// torrentFields are the leech / download / seed / upload blocks and the
// downloading list every torrent client widget shows. torrents reads the
// client's answer; leech counts what isn't done unless leech is set.
func torrentFields(from []string, torrents func(Docs) ([]torrent, error), leechIsDownloading bool) []Field {
	count := func(ok func(torrent) bool) func(Docs, *Conf) (any, error) {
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
	rate := func(up bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			ts, err := torrents(d)
			if err != nil {
				return nil, err
			}
			var s float64
			for _, t := range ts {
				if up {
					s += t.up
				} else {
					s += t.down
				}
			}
			return s * 8, nil
		}
	}
	leech := func(t torrent) bool { return !t.done }
	if leechIsDownloading {
		leech = func(t torrent) bool { return t.leeching }
	}
	return []Field{
		{Key: "leech", Label: "Leech", Format: FNumber, Default: true, From: from, Value: count(leech)},
		{Key: "download", Label: "Download", Format: FBitRate, Default: true, From: from, Value: rate(false)},
		{Key: "seed", Label: "Seed", Format: FNumber, Default: true, From: from, Value: count(func(t torrent) bool { return t.done })},
		{Key: "upload", Label: "Upload", Format: FBitRate, Default: true, From: from, Value: rate(true)},
		{Key: "leechProgress", Label: "Downloading", Format: FList, From: from,
			Value: func(d Docs, _ *Conf) (any, error) {
				ts, err := torrents(d)
				if err != nil {
					return nil, err
				}
				return downloading(ts), nil
			}},
	}
}

// downloading lists the transfers still downloading, the most done first
// (Homepage's leech progress order).
func downloading(ts []torrent) []Item {
	var l []torrent
	for _, t := range ts {
		if t.leeching {
			l = append(l, t)
		}
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].progress > l[j].progress })
	items := []Item{}
	for _, t := range l {
		p := t.progress
		sub := t.state
		if t.eta > 0 {
			sub += " · " + etaText(t.eta) + " left"
		}
		items = append(items, Item{Title: t.name, Sub: sub, Progress: &p})
	}
	return items
}

// etaText shows seconds as "2h 05m", "4m 10s" or "35s".
func etaText(s float64) string {
	n := int64(s)
	switch {
	case n >= 86400:
		return fmt.Sprintf("%dd %02dh", n/86400, n%86400/3600)
	case n >= 3600:
		return fmt.Sprintf("%dh %02dm", n/3600, n%3600/60)
	case n >= 60:
		return fmt.Sprintf("%dm %02ds", n/60, n%60)
	}
	return fmt.Sprintf("%ds", n)
}

// clock shows seconds as "1:02:03" or "02:03" (a stream's position).
func clock(s float64) string {
	n := int64(s)
	if n >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", n/3600, n%3600/60, n%60)
	}
	return fmt.Sprintf("%02d:%02d", n/60, n%60)
}

// joinSub joins the non-empty parts of a list row's second line.
func joinSub(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

// embySessions are Emby's and Jellyfin's sessions that are playing,
// earliest position first (Homepage's order).
func embySessions(d Docs) ([]map[string]any, error) {
	a, err := list(d, "sessions", "")
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for _, s := range objs(a) {
		if _, ok := s["NowPlayingItem"].(map[string]any); ok {
			out = append(out, s)
		}
	}
	pos := func(s map[string]any) float64 {
		f, _ := num(get(Docs{"s": s}, "s", "PlayState.PositionTicks"))
		return f
	}
	sort.SliceStable(out, func(i, j int) bool { return pos(out[i]) < pos(out[j]) })
	return out, nil
}

// embyFields are the count blocks and now playing of Emby and Jellyfin.
func embyFields(albums bool) []Field {
	counts := []string{"counts"}
	sessions := []string{"sessions"}
	fs := []Field{
		{Key: "movies", Label: "Movies", Format: FNumber, From: counts, Path: "MovieCount"},
		{Key: "series", Label: "Series", Format: FNumber, From: counts, Path: "SeriesCount"},
		{Key: "episodes", Label: "Episodes", Format: FNumber, From: counts, Path: "EpisodeCount"},
		{Key: "songs", Label: "Songs", Format: FNumber, From: counts, Path: "SongCount"},
	}
	if albums {
		fs = append(fs, Field{Key: "albums", Label: "Albums", Format: FNumber, From: counts, Path: "AlbumCount"})
	}
	return append(fs,
		Field{Key: "playing", Label: "Playing", Format: FNumber, Default: true, From: sessions,
			Value: func(d Docs, _ *Conf) (any, error) {
				ss, err := embySessions(d)
				return float64(len(ss)), err
			}},
		Field{Key: "transcoding", Label: "Transcoding", Format: FNumber, From: sessions,
			Value: func(d Docs, _ *Conf) (any, error) {
				ss, err := embySessions(d)
				n := 0
				for _, s := range ss {
					if direct, ok := get(Docs{"s": s}, "s", "TranscodingInfo.IsVideoDirect").(bool); ok && !direct {
						n++
					}
				}
				return float64(n), err
			}},
		Field{Key: "nowplaying", Label: "Now playing", Format: FList, Default: true, From: sessions, Value: embyNowPlaying},
	)
}

// embyNowPlaying lists what Emby or Jellyfin is playing: title, who, how far.
func embyNowPlaying(d Docs, _ *Conf) (any, error) {
	ss, err := embySessions(d)
	if err != nil {
		return nil, err
	}
	items := []Item{}
	for _, s := range ss {
		it, _ := s["NowPlayingItem"].(map[string]any)
		name, series := str(it, "Name"), str(it, "SeriesName")
		title := name
		switch {
		case str(it, "Type") == "Episode" && series != "":
			title = series + " · " + name
		case str(it, "Type") == "Audio":
			title = joinSub(str(it, "AlbumArtist"), str(it, "Album"), name)
		case series != "":
			title = name + " · " + series
		}
		ps, _ := s["PlayState"].(map[string]any)
		pos, _ := num(ps["PositionTicks"])
		run, ok := num(it["RunTimeTicks"])
		if !ok {
			run, _ = num(get(Docs{"i": it}, "i", "CurrentProgram.RunTimeTicks"))
		}
		state := "playing"
		if paused, _ := ps["IsPaused"].(bool); paused {
			state = "paused"
		}
		mode := "direct"
		if direct, ok := get(Docs{"s": s}, "s", "TranscodingInfo.IsVideoDirect").(bool); ok && !direct {
			mode = "transcoding"
		}
		row := Item{Title: title, Sub: joinSub(str(s, "UserName"), state, mode, clock(pos/1e7))}
		if run > 0 {
			p := min(1, pos/run) * 100
			row.Progress = &p
		}
		items = append(items, row)
	}
	return items, nil
}

// redact hides a secret that is part of a request path (Medusa's key, a
// session ID) from an error shown on the card.
func redact(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	for _, s := range secrets {
		if len(s) >= 4 {
			msg = strings.ReplaceAll(msg, s, "…")
		}
	}
	if msg == err.Error() {
		return err
	}
	return errors.New(msg)
}

// sessionReadOnly is the guide's read-only line for a widget that logs in.
func sessionReadOnly(app, login string) string {
	return "Rackward sends GET requests to " + app + ", and one POST: " + login + ". Anything else is refused " +
		"before it leaves (httpx's allow-list)."
}
