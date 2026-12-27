// Widget "dokploy" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"context"
	"errors"
	"net/http"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// dokployCount works the totals out of the project list, for a Dokploy without
// the totals of its own start page (they came in December 2026). Projects have
// environments, or in older versions the apps themselves.
func dokployCount(v any) map[string]any {
	var projects, apps, compose, dbs float64
	status := map[string]float64{}
	add := func(e map[string]any, key, state string) float64 {
		a, _ := e[key].([]any)
		for _, m := range objs(a) {
			switch str(m, state) {
			case "done":
				status["running"]++
			case "error":
				status["error"]++
			default:
				status["idle"]++
			}
		}
		return float64(len(a))
	}
	list, _ := v.([]any)
	for _, p := range objs(list) {
		projects++
		envs := []map[string]any{p}
		if a, ok := p["environments"].([]any); ok {
			envs = objs(a)
		}
		for _, e := range envs {
			apps += add(e, "applications", "applicationStatus")
			compose += add(e, "compose", "composeStatus")
			for _, k := range []string{"libsql", "mariadb", "mongo", "mysql", "postgres", "redis"} {
				dbs += add(e, k, "applicationStatus")
			}
		}
	}
	return map[string]any{"projects": projects, "applications": apps, "compose": compose, "databases": dbs, "services": apps + compose + dbs,
		"status": map[string]any{"running": status["running"], "error": status["error"], "idle": status["idle"]}}
}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, _ *Conf, _ []string) (Docs, error) {
		v, err := c.GetJSON(ctx, "/api/project.homeStats", nil)
		var se *httpx.StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound {
			if v, err = c.GetJSON(ctx, "/api/project.all", nil); err == nil {
				v = dokployCount(v)
			}
		}
		return Docs{"stats": v}, err
	})
	from := []string{"stats"}
	f := func(key, label, path string, def bool) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: def, From: from, Path: path}
	}
	register(&Def{
		Slug: "dokploy", Name: "Dokploy", Own: true, Apps: []string{"dokploy"}, Upstream: "Rackward",
		Auth:    Auth{Kind: AuthHeader, Name: "x-api-key"},
		Inputs:  []Input{keyInput("API key", "Settings → Profile → API/CLI Keys.")},
		Adapter: adapter,
		Fields: []Field{f("projects", "Projects", "projects", true), f("services", "Services", "services", true), f("running", "Running", "status.running", true),
			f("error", "Failed", "status.error", true), f("applications", "Apps", "applications", false), f("compose", "Compose", "compose", false),
			f("databases", "Databases", "databases", false)},
		Guide: simpleGuide("Dokploy", "Dokploy's address (port 3000) and an API key.",
			[]string{"In Dokploy open Settings → Users and add a member who may see the projects to count, with no other permission.",
				"Sign in as that member, open Settings → Profile → API/CLI Keys and create one."},
			"Running counts what was deployed without an error; Dokploy doesn't say here whether a container has stopped since."),
	})
}
