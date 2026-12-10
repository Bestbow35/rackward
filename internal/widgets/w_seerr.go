// Widget "seerr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/seerr/widget.js and component.jsx. Homepage is licensed under the
// GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine.

package widgets

import "fmt"

func init() {
	from := []string{"request/count"}
	register(&Def{
		Slug: "seerr", Name: "Seerr / Jellyseerr", Apps: []string{"seerr", "jellyseerr"}, Upstream: up("seerr"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-Api-Key"},
		Inputs: []Input{keyInput("API key", "Settings → General → API Key.")},
		Endpoints: []Endpoint{
			{Name: "request/count", Path: "/api/v1/request/count"},
			{Name: "issue/count", Path: "/api/v1/issue/count"},
		},
		Fields: []Field{
			{Key: "pending", Label: "Pending", Format: FNumber, Default: true, From: from, Path: "pending"},
			{Key: "approved", Label: "Approved", Format: FNumber, Default: true, From: from, Path: "approved"},
			// Older versions have "available" instead of "completed" (Homepage falls back the same way).
			{Key: "completed", Label: "Completed", Format: FNumber, Default: true, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					if v := get(d, "request/count", "completed"); v != nil {
						return v, nil
					}
					return getNum(d, "request/count", "available")
				}},
			{Key: "processing", Label: "Processing", Format: FNumber, From: from, Path: "processing"},
			{Key: "available", Label: "Available", Format: FNumber, From: from, Path: "available"},
			{Key: "issues", Label: "Issues", Format: FText, From: []string{"issue/count"},
				Value: func(d Docs, _ *Conf) (any, error) {
					o, err := getNum(d, "issue/count", "open")
					if err != nil {
						return nil, err
					}
					t, err := getNum(d, "issue/count", "total")
					if err != nil {
						return nil, err
					}
					return fmt.Sprintf("%.0f / %.0f", o, t), nil
				}},
		},
		Borrow: []Borrow{{From: "media", Kind: "seerr", Inputs: map[string]string{"key": "api_key"}}},
		Guide: mediaGuide("Seerr", []string{"In Seerr open Settings → General and copy the API Key.",
			"Seerr has one key with full access: Rackward only ever sends GET with it."}),
	})
}
