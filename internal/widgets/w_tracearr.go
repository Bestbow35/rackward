// Widget "tracearr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/tracearr/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine, the summary and the streams both offered as fields.

package widgets

import "sort"

func init() {
	from := []string{"streams"}
	register(&Def{
		Slug: "tracearr", Name: "Tracearr", Apps: []string{"tracearr"}, Upstream: up("tracearr"),
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("API key", "Settings → API → public API key.")},
		Endpoints: []Endpoint{{Name: "streams", Path: "/api/v1/public/streams"}},
		Fields: []Field{
			{Key: "streams", Label: "Streams", Format: FNumber, Default: true, From: from, Value: numOr0("streams", "summary.total")},
			{Key: "transcodes", Label: "Transcodes", Format: FNumber, From: from, Value: numOr0("streams", "summary.transcodes")},
			{Key: "directplay", Label: "Direct play", Format: FNumber, From: from, Value: numOr0("streams", "summary.directPlays")},
			{Key: "bitrate", Label: "Bitrate", Format: FText, From: from,
				Value: func(d Docs, _ *Conf) (any, error) { return toString(get(d, "streams", "summary.totalBitrate")), nil }},
			{Key: "nowplaying", Label: "Now playing", Format: FList, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "streams", "data")
					if err != nil {
						return nil, err
					}
					ss := objs(a)
					pos := func(m map[string]any) float64 { f, _ := num(m["progressMs"]); return f }
					sort.SliceStable(ss, func(i, j int) bool { return pos(ss[i]) < pos(ss[j]) })
					items := []Item{}
					for _, s := range ss {
						title := str(s, "mediaTitle")
						if str(s, "mediaType") == "episode" && str(s, "showTitle") != "" {
							title = str(s, "showTitle") + " · " + title
						}
						mode := "direct"
						if v := str(s, "videoDecision"); v != "" && v != "directplay" && v != "copy" {
							mode = "transcoding"
						}
						row := Item{Title: title, Sub: joinSub(str(s, "username"), str(s, "state"), mode, clock(pos(s)/1000))}
						if dur, ok := num(s["durationMs"]); ok && dur > 0 {
							p := min(1, pos(s)/dur) * 100
							row.Progress = &p
						}
						items = append(items, row)
					}
					return items, nil
				}},
		},
		Guide: Guide{
			Needs:    "Tracearr's address and its public API key.",
			Steps:    []string{"In Tracearr open Settings → API and create the public API key."},
			ReadOnly: "Tracearr's public API only reads, and Rackward sends only GET requests (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401: the key is wrong or was regenerated.",
				"Not a JSON answer: the address points at another app or a login page in front of it."},
		},
	})
}
