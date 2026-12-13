// Widget "develancacheui", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/develancacheui/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"stats"}
	register(&Def{
		Slug: "develancacheui", Name: "DeveLanCacheUI", Apps: []string{"develancacheui"}, Upstream: up("develancacheui"),
		Endpoints: []Endpoint{{Name: "stats", Path: "/DownloadStats/GetTotalDownloadStats"}},
		URLHelp:   "The address of DeveLanCacheUI's backend (its API), not the LanCache itself.",
		Fields: []Field{
			{Key: "cachehitbytes", Label: "Cache hits", Format: FBytes, Default: true, From: from, Path: "totalCacheHitBytes"},
			{Key: "cachemissbytes", Label: "Cache misses", Format: FBytes, Default: true, From: from, Path: "totalCacheMissBytes"},
		},
		Guide: Guide{
			Needs:    "The address of DeveLanCacheUI's backend. It needs no key.",
			Steps:    []string{"Use the backend's address (the API container), not the web front end's."},
			ReadOnly: "Rackward sends only GET requests to DeveLanCacheUI (httpx refuses anything else before it leaves).",
			Failures: []string{"Not a JSON answer: the address is the front end; use the backend's."},
		},
	})
}
