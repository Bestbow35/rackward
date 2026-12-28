// Widget "arcane", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/arcane/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

func init() {
	n := func(doc, key string) Field {
		return Field{From: []string{doc}, Format: FNumber, Value: numOr0(doc, "data."+key)}
	}
	f := func(key, label string, def bool, base Field) Field {
		base.Key, base.Label, base.Default = key, label, def
		return base
	}
	// Arcane 3 calls environments agents. Which one runs shows by itself: the other path is not found.
	paths := map[string][2]string{
		"containers": {"/containers/counts", "/containers/counts"},
		"images":     {"/images/counts", "/images/counts"},
		"updates":    {"/image-updates/summary", "/images/updates/summary"},
	}
	read := func(ctx context.Context, c *Client, conf *Conf, doc string) (any, error) {
		env := urlQuery(conf.In("env"))
		try := []string{"/api/environments/" + env + paths[doc][0], "/api/agents/" + env + paths[doc][1]}
		if conf.In("version") == "2" {
			slices.Reverse(try)
		}
		v, err := c.GetJSON(ctx, try[0], nil)
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound {
			if v2, err2 := c.GetJSON(ctx, try[1], nil); !errors.As(err2, &se) || se.Code != http.StatusNotFound {
				return v2, err2
			}
		}
		return v, err
	}
	register(&Def{
		Slug: "arcane", Name: "Arcane", Apps: []string{"arcane"}, Upstream: up("arcane"),
		Auth: apiKeyHeader,
		Inputs: []Input{keyInput("API key", "System → API Keys."),
			required(Input{Name: "env", Label: "Environment ID", Type: "text", Default: "0", Help: "0 is the local Docker."}),
			versionInput("1", "1", "2")},
		Adapter: allowed(read, map[string]string{"images": "images:list", "updates": "image-updates:list"}),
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
			Steps:    []string{"In Arcane open System → API Keys (before 3: Settings → API Keys), create one, and copy it. In Arcane 3 tick containers:list, images:list and image-updates:list.", "The local environment is 0; others show their ID in Environments."},
			ReadOnly: "Arcane's keys act as their user, so Rackward only ever sends GET requests with it (httpx refuses the rest).",
			Failures: []string{"HTTP 401: wrong key.", "HTTP 404: wrong environment ID."},
		},
	})
}
