// Widget "arcane", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/arcane/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	n := func(doc, key string) Field {
		return Field{From: []string{doc}, Format: FNumber, Value: numOr0(doc, "data."+key)}
	}
	f := func(key, label string, def bool, base Field) Field {
		base.Key, base.Label, base.Default = key, label, def
		return base
	}
	path := func(v1, v2 string) func(*Conf) string {
		return func(c *Conf) string {
			if c.In("version") == "2" {
				return "/api/agents/" + urlQuery(c.In("env")) + v2
			}
			return "/api/environments/" + urlQuery(c.In("env")) + v1
		}
	}
	register(&Def{
		Slug: "arcane", Name: "Arcane", Apps: []string{"arcane"}, Upstream: up("arcane"),
		Auth: apiKeyHeader,
		Inputs: []Input{keyInput("API key", "Settings → API Keys."),
			required(Input{Name: "env", Label: "Environment ID", Type: "text", Default: "0", Help: "0 is the local Docker."}),
			versionInput("1", "1", "2")},
		Adapter: byVersion(map[string]func(*Conf) string{
			"containers": path("/containers/counts", "/containers/counts"),
			"images":     path("/images/counts", "/images/counts"),
			"updates":    path("/image-updates/summary", "/images/updates/summary"),
		}),
		Fields: []Field{
			f("running", "Running", true, n("containers", "runningContainers")),
			f("stopped", "Stopped", true, n("containers", "stoppedContainers")),
			f("total", "Total", true, n("containers", "totalContainers")),
			f("images", "Images", false, n("images", "totalImages")),
			f("images_used", "Images used", false, n("images", "imagesInuse")),
			f("images_unused", "Images unused", false, n("images", "imagesUnused")),
			f("image_updates", "Updates", true, n("updates", "imagesWithUpdates")),
		},
		Borrow: []Borrow{{From: "source", Kind: "arcane", Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs:    "Arcane's address (port 3552), an API key and the environment ID.",
			Steps:    []string{"In Arcane open Settings → API Keys, create one, and copy it.", "The local environment is 0; others show their ID in Environments."},
			ReadOnly: "Arcane's keys act as their user, so Rackward only ever sends GET requests with it (httpx refuses the rest).",
			Failures: []string{"HTTP 401: wrong key.", "HTTP 404: wrong environment ID or API version."},
		},
	})
}
