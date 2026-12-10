// Widget "portainer", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/portainer/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine; with the Portainer source borrowed, containers come from
// what Rackward holds (no call).

package widgets

func init() {
	from := []string{"containers"}
	count := func(state string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "containers", "")
			if err != nil {
				if m, ok := d["containers"].(map[string]any); ok && str(m, "message") != "" {
					return nil, errorText(str(m, "message"))
				}
				return nil, err
			}
			if state == "" {
				return float64(len(a)), nil
			}
			return countWhere(a, func(m map[string]any) bool { return str(m, "State") == state }), nil
		}
	}
	stored := func(running *bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, DocGuests, "")
			if err != nil {
				return nil, err
			}
			return countWhere(a, func(m map[string]any) bool {
				return str(m, "kind") == "container" && (running == nil || truthy(m["running"]) == *running)
			}), nil
		}
	}
	yes, no := true, false
	register(&Def{
		Slug: "portainer", Name: "Portainer", Apps: []string{"portainer"}, Upstream: up("portainer"),
		Auth: Auth{Kind: AuthHeader, Name: "X-API-Key"},
		Inputs: []Input{keyInput("Access token", "My account → Access tokens → Add access token."),
			{Name: "env", Label: "Environment ID", Type: "number", Required: true, Default: "1",
				Help: "The number in the environment's address (…/#!/1/docker/…)."}},
		Endpoints: []Endpoint{
			{Name: "containers", Path: "/api/endpoints/{env}/docker/containers/json?all=1"},
			{Name: "k8s/applications", Path: "/api/kubernetes/{env}/applications/count"},
			{Name: "k8s/services", Path: "/api/kubernetes/{env}/services/count"},
			{Name: "k8s/namespaces", Path: "/api/kubernetes/{env}/namespaces/count"},
		},
		Fields: []Field{
			{Key: "running", Label: "Running", Format: FNumber, Default: true, From: from, Value: count("running"),
				StoreFrom: []string{DocGuests}, StoreValue: stored(&yes)},
			{Key: "stopped", Label: "Stopped", Format: FNumber, Default: true, From: from, Value: count("exited"),
				StoreFrom: []string{DocGuests}, StoreValue: stored(&no)},
			{Key: "total", Label: "Total", Format: FNumber, Default: true, From: from, Value: count(""),
				StoreFrom: []string{DocGuests}, StoreValue: stored(nil)},
			{Key: "applications", Label: "Applications", Format: FNumber, From: []string{"k8s/applications"}, Value: pathNum("k8s/applications", "")},
			{Key: "services", Label: "Services", Format: FNumber, From: []string{"k8s/services"}, Value: pathNum("k8s/services", "")},
			{Key: "namespaces", Label: "Namespaces", Format: FNumber, From: []string{"k8s/namespaces"}, Value: pathNum("k8s/namespaces", "")},
		},
		Borrow: []Borrow{{From: "source", Kind: "portainer", Store: true, Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs: "Portainer's address and an access token. If Portainer is a source already, pick *Use the Portainer source*: " +
				"container counts then come from what Rackward holds.",
			Steps: []string{"Portainer CE has no read-only role: make a standard user (rackward) and give it access to the environment.",
				"Sign in as that user: My account → Access tokens → Add access token. Copy it.",
				"Kubernetes environments: tick Applications, Services or Namespaces instead of the container counts."},
			ReadOnly: "Rackward only sends GET with the token; starting or removing containers is refused before it leaves.",
			Failures: []string{"HTTP 401: the token was removed.",
				"HTTP 404: the environment ID is wrong (see the number in Portainer's address)."},
		},
	})
}
