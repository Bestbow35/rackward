// Widget "sparkyfitness", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/sparkyfitness/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"stats"}
	register(&Def{
		Slug: "sparkyfitness", Name: "SparkyFitness", Apps: []string{"sparky-fitness"}, Upstream: up("sparkyfitness"),
		Auth:      apiKeyHeader,
		Inputs:    []Input{keyInput("API key", "Settings → API keys.")},
		Endpoints: []Endpoint{{Name: "stats", Path: "/api/dashboard/stats"}},
		Fields: []Field{
			{Key: "eaten", Label: "Eaten", Format: FNumber, Default: true, From: from, Path: "eaten"},
			{Key: "burned", Label: "Burned", Format: FNumber, Default: true, From: from, Path: "burned"},
			{Key: "remaining", Label: "Remaining", Format: FNumber, Default: true, From: from, Path: "remaining"},
			{Key: "steps", Label: "Steps", Format: FNumber, Default: true, From: from, Path: "steps"},
		},
		Guide: simpleGuide("SparkyFitness", "SparkyFitness's address and an API key.",
			[]string{"In SparkyFitness open Settings → API keys, make a key and copy it."},
			"Calories are today's, for the key's user."),
	})
}
