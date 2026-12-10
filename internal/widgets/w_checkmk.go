// Widget "checkmk", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/checkmk/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	q := "?columns=state&query=" + urlQuery(`{"op": "!=", "left": "state", "right": "0"}`)
	register(&Def{
		Slug: "checkmk", Name: "Checkmk", Apps: []string{"checkmk"}, Upstream: up("checkmk"),
		Auth: Auth{Kind: AuthHeader, Name: "Authorization", Prefix: "Bearer ", Join: []string{"username", " ", "password"}},
		Inputs: []Input{required(Input{Name: "site", Label: "Site", Type: "text", Help: "The Checkmk site name (the path after the host, like cmk)."}),
			required(Input{Name: "username", Label: "Automation user", Type: "text"}),
			required(Input{Name: "password", Label: "Automation secret", Type: "password", Secret: true})},
		Endpoints: []Endpoint{
			{Name: "services", Path: "/{site}/check_mk/api/1.0/domain-types/service/collections/all" + q},
			{Name: "hosts", Path: "/{site}/check_mk/api/1.0/domain-types/host/collections/all" + q},
		},
		Fields: []Field{
			{Key: "services", Label: "Service problems", Format: FNumber, Default: true, From: []string{"services"}, Value: lenOf("services", "value")},
			{Key: "hosts", Label: "Host problems", Format: FNumber, Default: true, From: []string{"hosts"}, Value: lenOf("hosts", "value")},
		},
		Guide: Guide{
			Needs: "Checkmk's address, the site name, and an automation user with its secret.",
			Steps: []string{"Setup → Users → Add user: make an automation user (rackward) with the Guest role, which can see but not change.",
				"Copy its automation secret. The address is the host, the site is the part of the path after it (http://host/<site>/)."},
			ReadOnly: "The Guest role can only look. Rackward sends only GET requests to the REST API.",
			Failures: []string{"HTTP 401: the user or secret is wrong, or the user isn't an automation user.",
				"HTTP 404: the site name is wrong."},
		},
	})
}
