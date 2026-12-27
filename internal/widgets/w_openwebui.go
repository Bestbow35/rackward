// Widget "openwebui" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

func init() {
	register(&Def{
		Slug: "openwebui", Name: "Open WebUI", Own: true, Apps: []string{"open-webui"}, Upstream: "Rackward",
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("API key", "Settings → Account → API Keys.")},
		Endpoints: []Endpoint{{Name: "models", Path: "/api/models"}, {Name: "version", Path: "/api/version"}},
		Fields: []Field{
			{Key: "models", Label: "Models", Format: FNumber, Default: true, From: []string{"models"}, Value: countOf("models", "data", nil)},
			{Key: "version", Label: "Version", Format: FText, Default: true, From: []string{"version"}, Path: "version"},
		},
		Guide: simpleGuide("Open WebUI", "Open WebUI's address and an API key of a normal user (not an admin).",
			[]string{"As an admin, allow API keys in Admin Panel → Settings → General.",
				"Sign in as a normal user, open Settings → Account → API Keys and create one."},
			"Fewer models than expected: the count is what this user may use."),
	})
}
