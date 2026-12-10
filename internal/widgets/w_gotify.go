// Widget "gotify", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/gotify/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	register(&Def{
		Slug: "gotify", Name: "Gotify", Apps: []string{"gotify"}, Upstream: up("gotify"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-Gotify-Key"},
		Inputs: []Input{keyInput("Client token", "Clients → Create client; an app token can't read.")},
		Endpoints: []Endpoint{{Name: "apps", Path: "/application"}, {Name: "clients", Path: "/client"},
			{Name: "messages", Path: "/message"}},
		Fields: []Field{
			{Key: "apps", Label: "Apps", Format: FNumber, Default: true, From: []string{"apps"}, Value: lenOf("apps", "")},
			{Key: "clients", Label: "Clients", Format: FNumber, Default: true, From: []string{"clients"}, Value: lenOf("clients", "")},
			{Key: "messages", Label: "Messages", Format: FNumber, Default: true, From: []string{"messages"}, Value: lenOf("messages", "messages")},
		},
		Guide: simpleGuide("Gotify", "Gotify's address and a client token.",
			[]string{"In Gotify open Clients → Create client, name it Rackward, and copy its token.",
				"Gotify has no read-only tokens: a client token could delete messages, so Rackward only sends GET with it."},
			"Messages counts the last 100 (Gotify's page size)."),
	})
}
