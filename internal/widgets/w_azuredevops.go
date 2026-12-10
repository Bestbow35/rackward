// Widget "azuredevops", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/azuredevops/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import (
	"context"
	"net/url"
	"strings"
)

func init() {
	results := map[string]string{"succeeded": "Succeeded", "partiallySucceeded": "Partly succeeded", "failed": "Failed",
		"canceled": "Cancelled", "inProgress": "In progress", "notStarted": "Not started", "completed": "Completed",
		"cancelling": "Cancelling", "postponed": "Postponed", "none": "None"}
	base := func(c *Conf) string {
		return "https://dev.azure.com/" + url.PathEscape(c.In("organization")) + "/" + url.PathEscape(c.In("project")) + "/_apis/"
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		h := map[string]string{"Authorization": basicAuth("", conf.In("key"))}
		docs := Docs{}
		for _, n := range need {
			var p string
			switch n {
			case "pipeline":
				q := url.Values{"definitions": {conf.In("definition_id")}, "$top": {"1"}}
				if b := conf.In("branch"); b != "" {
					q.Set("branchName", b)
				}
				p = base(conf) + "build/builds?" + q.Encode()
			case "pr":
				if conf.In("repository_id") == "" || conf.In("user_email") == "" {
					continue // pull requests not asked for
				}
				p = base(conf) + "git/repositories/" + url.PathEscape(conf.In("repository_id")) + "/pullrequests"
			}
			v, err := c.GetJSON(ctx, p, h)
			if err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
	mine := func(d Docs, c *Conf) ([]map[string]any, error) {
		if d["pr"] == nil {
			return nil, errAbsent
		}
		a, err := list(d, "pr", "value")
		if err != nil {
			return nil, err
		}
		var out []map[string]any
		for _, m := range objs(a) {
			if strings.EqualFold(toString(get(Docs{"p": m}, "p", "createdBy.uniqueName")), c.In("user_email")) {
				out = append(out, m)
			}
		}
		return out, nil
	}
	register(&Def{
		Slug: "azuredevops", Name: "Azure DevOps", Upstream: up("azuredevops"),
		Internet: true, Calls: []string{"dev.azure.com"}, NoURL: true,
		Inputs: []Input{keyInput("Personal access token", "User settings → Personal access tokens, scopes Build (Read) and Code (Read)."),
			required(Input{Name: "organization", Label: "Organisation", Type: "text"}),
			required(Input{Name: "project", Label: "Project", Type: "text"}),
			required(Input{Name: "definition_id", Label: "Pipeline definition ID", Type: "text", Help: "The definitionId in the pipeline's address."}),
			{Name: "branch", Label: "Branch", Type: "text", Help: "Optional, e.g. refs/heads/main."},
			{Name: "user_email", Label: "Your e-mail", Type: "text", Help: "With a repository ID: counts your pull requests."},
			{Name: "repository_id", Label: "Repository ID", Type: "text", Help: "Optional: shows pull requests."}},
		Adapter: adapter,
		Fields: []Field{
			{Key: "result", Label: "Pipeline", Format: FText, Default: true, From: []string{"pipeline"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, err := list(d, "pipeline", "value")
				if err != nil {
					return nil, err
				}
				if len(a) == 0 {
					return nil, errorText("the pipeline has no runs")
				}
				r := toString(get(Docs{"b": a[0]}, "b", "result"))
				if get(Docs{"b": a[0]}, "b", "result") == nil {
					r = toString(get(Docs{"b": a[0]}, "b", "status"))
				}
				if t, ok := results[r]; ok {
					return t, nil
				}
				return r, nil
			}},
			{Key: "totalPrs", Label: "Pull requests", Format: FNumber, Default: true, From: []string{"pr"}, Value: func(d Docs, _ *Conf) (any, error) {
				if d["pr"] == nil {
					return nil, errAbsent
				}
				return getNum(d, "pr", "count")
			}},
			{Key: "myPrs", Label: "Mine", Format: FNumber, Default: true, From: []string{"pr"}, Value: func(d Docs, c *Conf) (any, error) {
				m, err := mine(d, c)
				return float64(len(m)), err
			}},
			{Key: "approved", Label: "Approved", Format: FNumber, Default: true, From: []string{"pr"}, Value: func(d Docs, c *Conf) (any, error) {
				m, err := mine(d, c)
				if err != nil {
					return nil, err
				}
				n := 0.0
				for _, p := range m {
					rs, _ := p["reviewers"].([]any)
					for _, r := range objs(rs) {
						if v, _ := num(r["vote"]); v == 5 || v == 10 {
							n++
							break
						}
					}
				}
				return n, nil
			}},
		},
		Guide: Guide{
			Needs: "Widgets that call internet services switched on (Settings → Home), and a personal access token with read scopes.",
			Steps: []string{"In Azure DevOps open User settings → Personal access tokens → New token.",
				"Scopes: Build → Read, and Code → Read for pull requests. Nothing else.",
				"The organisation and project are in the project's address (dev.azure.com/<organisation>/<project>)."},
			ReadOnly: "The token's scopes are reads; Rackward sends only GET requests to dev.azure.com.",
			Failures: []string{"HTTP 401 or 203: the token is wrong or expired.",
				"\"Widgets that call internet services are off\": turn them on in Settings → Home."},
		},
	})
}
