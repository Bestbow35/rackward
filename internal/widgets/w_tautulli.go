// Widget "tautulli", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/tautulli/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine, with the stream counts as blocks.

package widgets

import (
	"sort"
)

func init() {
	from := []string{"activity"}
	register(&Def{
		Slug: "tautulli", Name: "Tautulli", Apps: []string{"tautulli"}, Upstream: up("tautulli"),
		Auth:      Auth{Kind: AuthQuery, Name: "apikey"},
		Inputs:    []Input{keyInput("API key", "Settings → Web Interface → API.")},
		Endpoints: []Endpoint{{Name: "activity", Path: "/api/v2?cmd=get_activity"}},
		Fields: []Field{
			{Key: "playing", Label: "Playing", Format: FNumber, Default: true, From: from, Value: tautulliNum("stream_count")},
			{Key: "transcoding", Label: "Transcoding", Format: FNumber, From: from, Value: tautulliNum("stream_count_transcode")},
			{Key: "bitrate", Label: "Bitrate", Format: FBitRate, From: from,
				Value: func(d Docs, c *Conf) (any, error) {
					kbps, err := tautulliNum("total_bandwidth")(d, c)
					if err != nil {
						return nil, err
					}
					return kbps.(float64) * 1000, nil
				}},
			{Key: "nowplaying", Label: "Now playing", Format: FList, Default: true, From: from, Value: tautulliNowPlaying},
		},
		Guide: Guide{
			Needs: "Tautulli's address and its API key.",
			Steps: []string{"In Tautulli open Settings → Web Interface, tick *Enable API* and copy the API key.",
				"Tautulli has one key: Rackward only ever asks it for the current activity."},
			ReadOnly: "Rackward sends only GET requests to Tautulli, and only the get_activity command (httpx refuses anything else before it leaves).",
			Failures: []string{"\"Check the Plex connection\": Tautulli can't reach Plex; fix that in Tautulli's settings.",
				"An error about the key: the API is off or the key was regenerated."},
		},
	})
}

// tautulliData is get_activity's data, or Tautulli's own error.
func tautulliData(d Docs) (map[string]any, error) {
	if r, _ := get(d, "activity", "response.result").(string); r != "" && r != "success" {
		msg, _ := get(d, "activity", "response.message").(string)
		return nil, errorText("Tautulli: " + defaultStr(msg, r))
	}
	data, _ := get(d, "activity", "response.data").(map[string]any)
	if len(data) == 0 {
		return nil, errorText("Tautulli has no activity: check its connection to Plex")
	}
	return data, nil
}

func tautulliNum(key string) func(Docs, *Conf) (any, error) {
	return func(d Docs, _ *Conf) (any, error) {
		data, err := tautulliData(d)
		if err != nil {
			return nil, err
		}
		f, _ := num(data[key])
		return f, nil
	}
}

// tautulliNowPlaying lists Plex's streams as Tautulli sees them.
func tautulliNowPlaying(d Docs, _ *Conf) (any, error) {
	data, err := tautulliData(d)
	if err != nil {
		return nil, err
	}
	ss, _ := data["sessions"].([]any)
	sessions := objs(ss)
	off := func(m map[string]any) float64 { f, _ := num(m["view_offset"]); return f }
	sort.SliceStable(sessions, func(i, j int) bool { return off(sessions[i]) < off(sessions[j]) })
	items := []Item{}
	for _, s := range sessions {
		title := str(s, "full_title")
		if title == "" {
			title = str(s, "title")
		}
		mode := "direct"
		if v := str(s, "video_decision"); v != "" && v != "direct play" && v != "copy" {
			mode = "transcoding"
		}
		row := Item{Title: title, Sub: joinSub(str(s, "friendly_name"), str(s, "state"), mode, clock(off(s)/1000))}
		if p, ok := num(s["progress_percent"]); ok {
			row.Progress = &p
		}
		items = append(items, row)
	}
	return items, nil
}
