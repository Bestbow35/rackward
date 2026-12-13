// Widget "slskd", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/slskd/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	app := []string{"application"}
	register(&Def{
		Slug: "slskd", Name: "slskd", Apps: []string{"slskd"}, Upstream: up("slskd"),
		Auth:   Auth{Kind: AuthHeader, Name: "X-API-Key"},
		Inputs: []Input{keyInput("API key", "slskd.yml → web.authentication.api_keys, with role readonly.")},
		Endpoints: []Endpoint{
			{Name: "application", Path: "/api/v0/application"},
			{Name: "downloads", Path: "/api/v0/transfers/downloads"},
			{Name: "uploads", Path: "/api/v0/transfers/uploads"},
		},
		Fields: []Field{
			{Key: "slskStatus", Label: "Network", Format: FText, Default: true, From: app,
				Value: func(d Docs, _ *Conf) (any, error) {
					if truthy(get(d, "application", "server.isConnected")) {
						return "Connected", nil
					}
					return "Disconnected", nil
				}},
			{Key: "updateStatus", Label: "Update", Format: FText, From: app,
				Value: func(d Docs, _ *Conf) (any, error) {
					if truthy(get(d, "application", "version.isUpdateAvailable")) {
						return "Available", nil
					}
					return "Up to date", nil
				}},
			{Key: "downloads", Label: "Downloads", Format: FNumber, Default: true, From: []string{"downloads"}, Value: lenOf("downloads", "")},
			{Key: "uploads", Label: "Uploads", Format: FNumber, Default: true, From: []string{"uploads"}, Value: lenOf("uploads", "")},
			{Key: "sharedFiles", Label: "Files", Format: FNumber, Default: true, From: app, Value: numOr0("application", "shares.files")},
		},
		Guide: Guide{
			Needs: "slskd's address and an API key with the readonly role.",
			Steps: []string{"In slskd.yml add a key under web → authentication → api_keys, e.g. `rackward: { key: <32+ random characters>, role: readonly }`, and restart slskd.",
				"Type that key here."},
			ReadOnly: "The key has slskd's readonly role, and Rackward sends only GET requests (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401: the key isn't in slskd.yml, or slskd wasn't restarted.",
				"Not a JSON answer: the address points at another app or a login page in front of it."},
		},
	})
}
