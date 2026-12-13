// Widget "mastodon", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/mastodon/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"instance"}
	register(&Def{
		Slug: "mastodon", Name: "Mastodon", Apps: []string{"mastodon"}, Upstream: up("mastodon"),
		Endpoints: []Endpoint{{Name: "instance", Path: "/api/v1/instance"}},
		Fields: []Field{
			{Key: "user_count", Label: "Users", Format: FNumber, Default: true, From: from, Path: "stats.user_count"},
			{Key: "status_count", Label: "Posts", Format: FNumber, Default: true, From: from, Path: "stats.status_count"},
			{Key: "domain_count", Label: "Domains", Format: FNumber, Default: true, From: from, Path: "stats.domain_count"},
		},
		Guide: Guide{
			Needs:    "The instance's address. Its statistics are public.",
			Steps:    []string{"Nothing to set up: Rackward reads /api/v1/instance."},
			ReadOnly: "Rackward sends only GET requests, without credentials.",
			Failures: []string{"Not a JSON answer: the address isn't a Mastodon instance.",
				"HTTP 401: the instance runs in limited federation mode and hides its statistics."},
		},
	})
}
