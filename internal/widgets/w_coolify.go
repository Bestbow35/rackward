// Widget "coolify" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"strings"
)

func init() {
	running := func(m map[string]any) bool { return strings.HasPrefix(str(m, "status"), "running") } // "running:healthy"
	register(&Def{
		Slug: "coolify", Name: "Coolify", Own: true, Apps: []string{"coolify"}, Upstream: "Rackward",
		Auth:   Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("API token", "Keys & Tokens → API tokens, with only read ticked.")},
		Endpoints: []Endpoint{{Name: "apps", Path: "/api/v1/applications"}, {Name: "services", Path: "/api/v1/services"},
			{Name: "servers", Path: "/api/v1/servers"}, {Name: "deployments", Path: "/api/v1/deployments"}},
		Fields: []Field{
			{Key: "apps", Label: "Apps running", Format: FText, Default: true, From: []string{"apps"}, Value: ofAll("apps", "", running)},
			{Key: "services", Label: "Services", Format: FNumber, Default: true, From: []string{"services"}, Value: countOf("services", "", nil)},
			{Key: "servers", Label: "Servers reachable", Format: FText, From: []string{"servers"},
				Value: ofAll("servers", "", func(m map[string]any) bool { return truthy(get(Docs{"s": m}, "s", "settings.is_reachable")) })},
			{Key: "deploying", Label: "Deploying", Format: FNumber, Default: true, From: []string{"deployments"}, Value: countOf("deployments", "", nil)},
		},
		Guide: simpleGuide("Coolify", "Coolify's address (port 8000) and an API token that can only read.",
			[]string{"In Coolify open Settings → Advanced and turn API Access on.",
				"Open Keys & Tokens → API tokens, tick only read, and create one."},
			"HTTP 403 with a good token: API Access is off, or only certain addresses are allowed there."),
	})
}
