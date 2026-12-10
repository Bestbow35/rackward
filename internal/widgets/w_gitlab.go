// Widget "gitlab", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/gitlab/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"counts"}
	register(&Def{
		Slug: "gitlab", Name: "GitLab", Apps: []string{"gitlab"}, Upstream: up("gitlab"),
		Auth: Auth{Kind: AuthHeader, Name: "PRIVATE-TOKEN"},
		Inputs: []Input{keyInput("Access token", "A personal access token with the read_api scope."),
			required(Input{Name: "user_id", Label: "User ID", Type: "text", Help: "Your numeric user ID (your profile page shows it)."})},
		Endpoints: []Endpoint{{Name: "counts", Path: "/api/v4/users/{user_id}/associations_count"}},
		Fields: []Field{
			{Key: "groups", Label: "Groups", Format: FNumber, Default: true, From: from, Path: "groups_count"},
			{Key: "issues", Label: "Issues", Format: FNumber, Default: true, From: from, Path: "issues_count"},
			{Key: "merges", Label: "Merge requests", Format: FNumber, Default: true, From: from, Path: "merge_requests_count"},
			{Key: "projects", Label: "Projects", Format: FNumber, Default: true, From: from, Path: "projects_count"},
		},
		Guide: simpleGuide("GitLab", "GitLab's address, your user ID and a personal access token with read_api only.",
			[]string{"In GitLab open Preferences → Access tokens → Add new token.",
				"Tick read_api only, and copy the token.",
				"Your user ID is on your profile page (or GET /api/v4/user)."},
			"HTTP 404: the user ID is wrong."),
	})
}
