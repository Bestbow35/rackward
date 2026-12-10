// Widget "traefik", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/traefik/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine.

package widgets

func init() {
	from := []string{"overview"}
	register(&Def{
		Slug: "traefik", Name: "Traefik", Apps: []string{"traefik"}, Upstream: up("traefik"),
		Auth:      Auth{Kind: AuthBasic, Optional: true},
		Inputs:    []Input{userInput, passInput},
		Endpoints: []Endpoint{{Name: "overview", Path: "/api/overview"}},
		Fields: []Field{
			{Key: "routers", Label: "Routers", Format: FNumber, Default: true, From: from, Path: "http.routers.total"},
			{Key: "services", Label: "Services", Format: FNumber, Default: true, From: from, Path: "http.services.total"},
			{Key: "middleware", Label: "Middleware", Format: FNumber, Default: true, From: from, Path: "http.middlewares.total"},
		},
		Borrow: []Borrow{{From: "source", Kind: "traefik", Inputs: map[string]string{"username": "username", "password": "password"}}},
		Guide: Guide{
			Needs: "Traefik's API address (the dashboard's entry point, :8080 by default). If Traefik is a source already, " +
				"pick *Use the Traefik source*.",
			Steps: []string{"Turn the API on (`api: {}`), and put it behind basic auth if it's reachable beyond the host.",
				"Type the basic-auth user and password here, or leave them empty."},
			ReadOnly: "Traefik's API is read-only: it has no endpoint that changes anything. Rackward sends only GET.",
			Failures: []string{"HTTP 404: the API isn't on, or this is a router's entry point, not the API's."},
		},
	})
}
