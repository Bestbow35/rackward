// Widget "maintainerr", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/maintainerr/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"metrics"}
	register(&Def{
		Slug: "maintainerr", Name: "Maintainerr", Apps: []string{"maintainerr"}, Upstream: up("maintainerr"),
		Endpoints: []Endpoint{{Name: "metrics", Path: "/api/storage-metrics"}},
		Fields: []Field{
			{Key: "itemsHandled", Label: "Items handled", Format: FNumber, Default: true, From: from, Value: numOr0("metrics", "cleanupTotals.itemsHandled")},
			{Key: "episodesHandled", Label: "Episodes handled", Format: FNumber, Default: true, From: from, Value: numOr0("metrics", "cleanupTotals.episodesHandled")},
			{Key: "moviesHandled", Label: "Movies handled", Format: FNumber, Default: true, From: from, Value: numOr0("metrics", "cleanupTotals.moviesHandled")},
			{Key: "showsHandled", Label: "Shows handled", Format: FNumber, From: from, Value: numOr0("metrics", "cleanupTotals.showsHandled")},
			{Key: "seasonsHandled", Label: "Seasons handled", Format: FNumber, From: from, Value: numOr0("metrics", "cleanupTotals.seasonsHandled")},
			{Key: "reclaimable", Label: "Reclaimable", Format: FBytes, Default: true, From: from, Value: numOr0("metrics", "collectionSummary.activeSizeBytes")},
			{Key: "movieReclaimable", Label: "Movies reclaimable", Format: FBytes, From: from, Value: numOr0("metrics", "collectionSummary.movieSizeBytes")},
			{Key: "showReclaimable", Label: "Shows reclaimable", Format: FBytes, From: from, Value: numOr0("metrics", "collectionSummary.showSizeBytes")},
			{Key: "totalCapacity", Label: "Total capacity", Format: FBytes, From: from, Value: numOr0("metrics", "totals.totalSpace")},
		},
		Guide: Guide{
			Needs:    "Maintainerr's address. It needs no key.",
			Steps:    []string{"Nothing to set up: Maintainerr answers its storage metrics without a key."},
			ReadOnly: "Rackward sends only GET requests to Maintainerr (httpx refuses anything else before it leaves), so no rule runs.",
			Failures: []string{"HTTP 404: this Maintainerr is older than its storage metrics; update it.",
				"Not a JSON answer: the address points at another app or a login page in front of it."},
		},
	})
}
