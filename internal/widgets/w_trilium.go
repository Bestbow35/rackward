// Widget "trilium", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/trilium/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"metrics"}
	register(&Def{
		Slug: "trilium", Name: "Trilium", Apps: []string{"trilium"}, Upstream: up("trilium"),
		Auth:      Auth{Kind: AuthHeader, Name: "Authorization"},
		Inputs:    []Input{keyInput("ETAPI token", "Options → ETAPI → Create new token.")},
		Endpoints: []Endpoint{{Name: "metrics", Path: "/etapi/metrics?format=json"}},
		Fields: []Field{
			{Key: "version", Label: "Version", Format: FText, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				v := get(d, "metrics", "version.app")
				if v == nil {
					return "unknown", nil
				}
				return "v" + toString(v), nil
			}},
			{Key: "notesCount", Label: "Notes", Format: FNumber, Default: true, From: from, Value: numOr0("metrics", "database.activeNotes")},
			{Key: "dbSize", Label: "Database", Format: FBytes, Default: true, From: from, Value: numOr0("metrics", "statistics.databaseSizeBytes")},
		},
		Guide: simpleGuide("Trilium", "Trilium (or TriliumNext) with ETAPI, and an ETAPI token.",
			[]string{"In Trilium open Options → ETAPI → Create new ETAPI token, and copy it.",
				"ETAPI tokens can write notes; Rackward only reads /etapi/metrics with GET."},
			"HTTP 404: this Trilium has no metrics endpoint (it came in TriliumNext 0.95)."),
	})
}
