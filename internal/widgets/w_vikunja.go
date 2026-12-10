// Widget "vikunja", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/vikunja/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "time"

func init() {
	tasks := func(d Docs) ([]map[string]any, error) {
		a, err := list(d, "tasks", "")
		if err != nil {
			return nil, err
		}
		return objs(a), nil
	}
	due := func(t map[string]any) (time.Time, bool) {
		s := str(t, "due_date")
		if s == "" || s == "0001-01-01T00:00:00Z" {
			return time.Time{}, false
		}
		ts, err := time.Parse(time.RFC3339, s)
		return ts, err == nil
	}
	countTasks := func(ok func(map[string]any) bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			ts, err := tasks(d)
			if err != nil {
				return nil, err
			}
			n := 0.0
			for _, t := range ts {
				if ok(t) {
					n++
				}
			}
			return n, nil
		}
	}
	register(&Def{
		Slug: "vikunja", Name: "Vikunja", Apps: []string{"vikunja"}, Upstream: up("vikunja"),
		Auth: Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("API token", "Settings → API tokens, with read permissions for projects and tasks."),
			{Name: "version", Label: "API version", Type: "select", Options: []string{"2", "1"}, Default: "2",
				Help: "2 for Vikunja 1.0 and later, 1 before."}},
		Adapter: gets(map[string]func(*Conf) string{
			"projects": fixed("/api/v1/projects"),
			"tasks": func(c *Conf) string {
				if c.In("version") == "1" {
					return "/api/v1/tasks/all?filter=done%3Dfalse&sort_by=due_date"
				}
				return "/api/v1/tasks?filter=done%3Dfalse&sort_by=due_date"
			}}, nil),
		Fields: []Field{
			{Key: "projects", Label: "Projects", Format: FNumber, Default: true, From: []string{"projects"},
				Value: count("projects", "", func(m map[string]any) bool { f, _ := num(m["id"]); return f > 0 })},
			{Key: "tasks7d", Label: "Due in 7 days", Format: FNumber, Default: true, From: []string{"tasks"}, Value: countTasks(func(t map[string]any) bool {
				d, ok := due(t)
				return ok && !d.After(nowFunc().Add(7*24*time.Hour))
			})},
			{Key: "tasksOverdue", Label: "Overdue", Format: FNumber, Default: true, From: []string{"tasks"}, Value: countTasks(func(t map[string]any) bool {
				d, ok := due(t)
				return ok && !d.After(nowFunc())
			})},
			{Key: "tasksInProgress", Label: "In progress", Format: FNumber, Default: true, From: []string{"tasks"}, Value: countTasks(func(t map[string]any) bool {
				p, _ := num(t["percent_done"])
				return p > 0 && p < 1
			})},
			{Key: "tasks", Label: "Tasks", Format: FList, From: []string{"tasks"}, Value: func(d Docs, _ *Conf) (any, error) {
				ts, err := tasks(d)
				if err != nil {
					return nil, err
				}
				out := []Item{}
				for _, t := range ts {
					it := Item{Title: str(t, "title")}
					if dd, ok := due(t); ok {
						it.Date = dd.Format(time.RFC3339)
					}
					out = append(out, it)
				}
				return out, nil
			}},
		},
		Guide: Guide{
			Needs: "Vikunja's address and an API token.",
			Steps: []string{"In Vikunja open Settings → API tokens → Create a token.",
				"Tick only the read_all permissions of Projects and Tasks, and copy the token."},
			ReadOnly: "The token's permissions are reads only; Rackward also sends only GET requests.",
			Failures: []string{"HTTP 401: the token expired or lacks a permission.",
				"HTTP 404 on tasks: pick API version 1 for Vikunja before 1.0."},
		},
	})
}
