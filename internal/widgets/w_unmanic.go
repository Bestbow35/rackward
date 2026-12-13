// Widget "unmanic", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/unmanic/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine.

package widgets

func init() {
	workers := []string{"workers"}
	register(&Def{
		Slug: "unmanic", Name: "Unmanic", Apps: []string{"unmanic"}, Upstream: up("unmanic"),
		Endpoints: []Endpoint{
			{Name: "workers", Path: "/unmanic/api/v2/workers/status"},
			{Name: "pending", Path: "/unmanic/api/v2/pending/tasks", Method: "POST", Body: "{}"},
		},
		AllowBody: []string{"POST /unmanic/api/v2/pending/tasks {}"},
		Fields: []Field{
			{Key: "active_workers", Label: "Active workers", Format: FNumber, Default: true, From: workers,
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "workers", "workers_status")
					if err != nil {
						return nil, err
					}
					return countWhere(a, func(m map[string]any) bool { return !truthy(m["idle"]) }), nil
				}},
			{Key: "total_workers", Label: "Total workers", Format: FNumber, Default: true, From: workers, Value: lenOf("workers", "workers_status")},
			{Key: "records_total", Label: "Queue length", Format: FNumber, Default: true, From: []string{"pending"}, Path: "recordsTotal"},
		},
		Guide: Guide{
			Needs:    "Unmanic's address (port 8888). It needs no key.",
			Steps:    []string{"Nothing to set up: Unmanic answers its worker and queue status without a key."},
			ReadOnly: "Rackward sends a GET for the workers and one POST with an empty filter ({}) that lists the pending tasks. Any other request is refused before it leaves.",
			Failures: []string{"Not a JSON answer: the address points at another app or a proxy's login page."},
		},
	})
}
