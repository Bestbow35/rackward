// Widget "plantit", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/plantit/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"stats"}
	register(&Def{
		Slug: "plantit", Name: "Plant-it", Apps: []string{"plant-it"}, Upstream: up("plantit"),
		Auth:      Auth{Kind: AuthHeader, Name: "Key"},
		Inputs:    []Input{keyInput("API key", "Settings → API keys.")},
		Endpoints: []Endpoint{{Name: "stats", Path: "/api/stats"}},
		Fields: []Field{
			{Key: "events", Label: "Events", Format: FNumber, Default: true, From: from, Path: "diaryEntryCount"},
			{Key: "plants", Label: "Plants", Format: FNumber, Default: true, From: from, Path: "plantCount"},
			{Key: "photos", Label: "Photos", Format: FNumber, Default: true, From: from, Path: "imageCount"},
			{Key: "species", Label: "Species", Format: FNumber, Default: true, From: from, Path: "botanicalInfoCount"},
		},
		Guide: simpleGuide("Plant-it", "Plant-it's server address (its API, often port 8080) and an API key.",
			[]string{"In the Plant-it app open Settings → API keys → New, and copy the key."},
			"Not a JSON answer: use the server's address, not the web app's."),
	})
}
