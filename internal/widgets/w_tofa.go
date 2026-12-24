// Widget "tofa" (decision 0126): Rackward's own. Homepage v2.9.1 has none.

package widgets

func init() {
	register(&Def{
		Slug: "tofa", Name: "Tofa", Own: true, Apps: []string{"tofa"}, Upstream: "Rackward",
		Auth:   Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("API key", "Admin → Settings → API, with Access set to Read only.")},
		Endpoints: []Endpoint{
			{Name: "playing", Path: "/api/v1/system/activity/now-playing"},
			{Name: "info", Path: "/api/v1/system/info"},
			{Name: "requests", Path: "/api/v1/requests"},
		},
		Fields: []Field{
			{Key: "playing", Label: "Playing", Format: FNumber, Default: true, From: []string{"playing"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "playing", "sessions")
					return float64(len(a)), err
				}},
			{Key: "libraries", Label: "Libraries", Format: FNumber, Default: true, From: []string{"info"}, Path: "library_count"},
			{Key: "pending", Label: "Waiting for approval", Format: FNumber, From: []string{"requests"},
				Value: func(d Docs, _ *Conf) (any, error) {
					a, err := list(d, "requests", "requests")
					n := 0.0
					for _, x := range a {
						if m, ok := x.(map[string]any); ok && m["status"] == "pending_approval" {
							n++
						}
					}
					return n, err
				}},
		},
		Borrow: []Borrow{{From: "media", Kind: "tofa", Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs: "Tofa's own address (not its relay address) and an API key.",
			Steps: []string{"In Tofa open Admin → Settings → API and create an API key named Rackward.",
				"Set its Access to Read only (Tofa 0.13.2 or newer) and copy it: it is shown once.",
				"If Tofa is on the Media page already, pick Use the media app and type nothing."},
			ReadOnly: "The key itself is read-only, and Rackward sends only GET requests with it (httpx refuses anything else before it leaves).",
			Failures: []string{"HTTP 401: the key is wrong or was removed, or the admin who made it is no longer one.",
				"HTTP 403 for Playing: the key wasn't made by an admin.",
				"HTTP 403 for Waiting for approval: requests are off in Tofa, or this key may not see them."},
		},
	})
}
