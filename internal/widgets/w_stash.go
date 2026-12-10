// Widget "stash", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/stash/widget.js and component.jsx. Homepage is licensed under the
// GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine, the key sent as a header rather than in the URL.

package widgets

import "encoding/json"

// stashQuery is the one GraphQL read (a query, never a mutation).
const stashQuery = `{ stats { scene_count scenes_size scenes_duration image_count images_size gallery_count
 performer_count studio_count movie_count tag_count total_o_count total_play_duration total_play_count scenes_played } }`

func init() {
	body, _ := json.Marshal(map[string]string{"query": stashQuery})
	from := []string{"stats"}
	f := func(key, label, path string, format Format, def bool) Field {
		return Field{Key: key, Label: label, Format: format, Default: def, From: from, Path: "data.stats." + path}
	}
	register(&Def{
		Slug: "stash", Name: "Stash", Apps: []string{"stash"}, Upstream: up("stash"),
		Auth:      Auth{Kind: AuthHeader, Name: "ApiKey", Optional: true},
		Inputs:    []Input{{Name: "key", Label: "API key", Type: "password", Secret: true, Help: "Settings → Security → API Key; empty when Stash has no login."}},
		Endpoints: []Endpoint{{Name: "stats", Path: "/graphql", Method: "POST", Body: string(body)}},
		AllowRPC:  []string{"POST /graphql query"},
		Fields: []Field{
			f("scenes", "Scenes", "scene_count", FNumber, true),
			f("scenesPlayed", "Scenes played", "scenes_played", FNumber, false),
			f("playCount", "Total plays", "total_play_count", FNumber, false),
			f("playDuration", "Time watched", "total_play_duration", FDuration, false),
			f("sceneSize", "Scenes size", "scenes_size", FBytes, false),
			f("sceneDuration", "Scenes duration", "scenes_duration", FDuration, false),
			f("images", "Images", "image_count", FNumber, true),
			f("imageSize", "Images size", "images_size", FBytes, false),
			f("galleries", "Galleries", "gallery_count", FNumber, false),
			f("performers", "Performers", "performer_count", FNumber, false),
			f("studios", "Studios", "studio_count", FNumber, false),
			f("movies", "Movies", "movie_count", FNumber, false),
			f("tags", "Tags", "tag_count", FNumber, false),
			f("oCount", "O count", "total_o_count", FNumber, false),
		},
		Guide: Guide{
			Needs:    "Stash's address, and its API key if Stash has a login.",
			Steps:    []string{"In Stash open Settings → Security and generate the API key (only when a username is set)."},
			ReadOnly: "Rackward sends one GraphQL query only (the library statistics); httpx refuses any request with a mutation before it leaves.",
			Failures: []string{"HTTP 401: the API key is missing or was regenerated.",
				"Not a JSON answer: the address points at another app or a proxy's login page."},
		},
	})
}
