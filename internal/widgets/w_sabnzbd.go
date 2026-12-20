// Widget "sabnzbd", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/sabnzbd/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine, with the queue as a list.

package widgets

import (
	"slices"
	"strconv"
	"strings"
)

// sabUnits reads SABnzbd's "1.2 M" (bytes per second) as bytes.
func sabUnits(s string) float64 {
	parts := strings.Fields(s)
	if len(parts) == 0 {
		return 0
	}
	f, err := strconv.ParseFloat(parts[0], 64)
	if err != nil {
		return 0
	}
	unit := ""
	if len(parts) > 1 {
		unit = parts[1]
	}
	i := slices.Index([]string{"B", "K", "M", "G", "T", "P"}, unit)
	if i < 0 {
		if unit == "" {
			return f
		}
		return 0
	}
	for ; i > 0; i-- {
		f *= 1024
	}
	return f
}

func init() {
	from := []string{"queue"}
	register(&Def{
		Slug: "sabnzbd", Name: "SABnzbd", Apps: []string{"sabnzbd"}, Upstream: up("sabnzbd"),
		Auth:      Auth{Kind: AuthQuery, Name: "apikey"},
		Inputs:    []Input{keyInput("API key", "Config → General → Security → API Key.")},
		Borrow:    []Borrow{{From: "media", Kind: "sabnzbd", Inputs: map[string]string{"key": "api_key"}}},
		Endpoints: []Endpoint{{Name: "queue", Path: "/api?output=json&mode=queue"}},
		Fields: []Field{
			{Key: "rate", Label: "Rate", Format: FBitRate, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					s, ok := get(d, "queue", "queue.speed").(string)
					if !ok {
						return nil, errorText("SABnzbd sent no queue (is the key the API key?)")
					}
					return sabUnits(s) * 8, nil
				}},
			{Key: "queue", Label: "Queue", Format: FNumber, Default: true, From: from, Path: "queue.noofslots"},
			{Key: "timeleft", Label: "Time left", Format: FText, Default: true, From: from, Path: "queue.timeleft"},
			{Key: "queueList", Label: "Queue", Format: FList, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "queue", "queue.slots")
					if err != nil {
						return nil, err
					}
					items := []Item{}
					for _, m := range objs(a) {
						it := Item{Title: str(m, "filename"), Sub: joinSub(str(m, "status"), str(m, "timeleft"))}
						if p, ok := num(m["percentage"]); ok {
							it.Progress = &p
						}
						items = append(items, it)
					}
					return items, nil
				}},
		},
		Guide: Guide{
			Needs: "SABnzbd's address and its API key.",
			Steps: []string{"In SABnzbd open Config → General → Security and copy the API Key (not the NZB Key).",
				"SABnzbd has one full API key: Rackward only ever asks it for the queue."},
			ReadOnly: "Rackward sends only GET requests to SABnzbd, and only mode=queue (httpx refuses anything else before it leaves).",
			Failures: []string{"SABnzbd sent no queue: the key is the NZB key or wrong; use the API Key.",
				"HTTP 403: SABnzbd's host whitelist or *External internet access* refuses Rackward's address."},
		},
	})
}
