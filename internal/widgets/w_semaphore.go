// Widget "semaphore" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"cmp"
	"context"
	"slices"
	"time"
)

// semaphoreProjects caps how many projects' runs are read.
const semaphoreProjects = 15

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, _ *Conf, need []string) (Docs, error) {
		v, err := c.GetJSON(ctx, "/api/projects", nil)
		if err != nil {
			return nil, err
		}
		docs := Docs{"projects": v}
		if !slices.Contains(need, "tasks") {
			return docs, nil
		}
		a, err := listOrNone(docs, "projects", "")
		if err != nil {
			return nil, err
		}
		var tasks []any
		for i, p := range objs(a) {
			id, ok := num(p["id"])
			if !ok || i == semaphoreProjects {
				break
			}
			v, err := c.GetJSON(ctx, "/api/project/"+itoa(int(id))+"/tasks/last", nil)
			if err != nil {
				return nil, err
			}
			t, err := listOrNone(Docs{"t": v}, "t", "")
			if err != nil {
				return nil, err
			}
			tasks = append(tasks, t...)
		}
		docs["tasks"] = tasks
		return docs, nil
	})
	from := []string{"tasks"}
	register(&Def{
		Slug: "semaphore", Name: "Semaphore", Own: true, Apps: []string{"semaphore"}, Upstream: "Rackward",
		Auth:    Auth{Kind: AuthBearer},
		Inputs:  []Input{keyInput("API token", "Your user (bottom left) → API Tokens.")},
		Adapter: adapter,
		Fields: []Field{
			{Key: "projects", Label: "Projects", Format: FNumber, Default: true, From: []string{"projects"}, Value: countOf("projects", "", nil)},
			{Key: "running", Label: "Running", Format: FNumber, Default: true, From: from,
				Value: countOf("tasks", "", func(m map[string]any) bool { return str(m, "status") == "running" })},
			{Key: "failed", Label: "Failed today", Format: FNumber, Default: true, From: from, Value: countOf("tasks", "", func(m map[string]any) bool {
				return str(m, "status") == "error" && within(str(m, "created"), 24*time.Hour)
			})},
			{Key: "latest", Label: "Latest runs", Format: FList, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := listOrNone(d, "tasks", "")
				var out []Item
				for _, m := range objs(a) {
					out = append(out, Item{Title: cmp.Or(str(m, "tpl_alias"), str(m, "tpl_playbook")), Sub: capitalise(str(m, "status")), Date: str(m, "created")})
				}
				slices.SortStableFunc(out, func(a, b Item) int { return whenOf(b.Date).Compare(whenOf(a.Date)) })
				return out, err
			}},
		},
		Guide: simpleGuide("Semaphore", "Semaphore's address and an API token.",
			[]string{"In Semaphore make a user and add it to each project's team with the role Guest, which can only look.",
				"Sign in as that user, open the user menu → API Tokens and create one."},
			"A project is missing: the token's user isn't in its team."),
	})
}
