// Widget "librenms" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

func init() {
	// Devices switched off for monitoring aren't counted.
	watched := func(m map[string]any) bool { return !truthy(m["disabled"]) && !truthy(m["ignore"]) }
	is := func(up bool) func(map[string]any) bool {
		return func(m map[string]any) bool { return watched(m) && truthy(m["status"]) == up }
	}
	dev := []string{"devices"}
	register(&Def{
		Slug: "librenms", Name: "LibreNMS", Own: true, Apps: []string{"librenms"}, Upstream: "Rackward",
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("API token", "Settings (gear) → API → API Settings.")},
		Endpoints: []Endpoint{{Name: "devices", Path: "/api/v0/devices"}, {Name: "alerts", Path: "/api/v0/alerts?state=1"}},
		Fields: []Field{
			{Key: "devices", Label: "Devices", Format: FNumber, Default: true, From: dev, Value: countOf("devices", "devices", watched)},
			{Key: "up", Label: "Up", Format: FNumber, From: dev, Value: countOf("devices", "devices", is(true))},
			{Key: "down", Label: "Down", Format: FNumber, Default: true, From: dev, Value: countOf("devices", "devices", is(false))},
			{Key: "alerts", Label: "Alerts", Format: FNumber, Default: true, From: []string{"alerts"}, Value: countOf("alerts", "alerts", nil)},
		},
		Guide: simpleGuide("LibreNMS", "LibreNMS's address and an API token.",
			[]string{"In LibreNMS make a user with the role global-read.",
				"Open the gear → API → API Settings → Create API access token and pick that user."},
			"Disabled and ignored devices aren't counted."),
	})
}
