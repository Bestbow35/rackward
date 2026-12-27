// Widget "duplicati", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/duplicati/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the token is kept between reads.

package widgets

import (
	"context"
	"time"
)

func init() {
	from := []string{"backups"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		paths := map[string]string{"backups": "/api/v1/backups"}
		for _, n := range need {
			switch n {
			case "state":
				paths["state"] = "/api/v1/serverstate"
			case "notifications":
				paths["notifications"] = "/api/v1/notifications"
			}
		}
		return bearerSession(ctx, c, func() (string, error) {
			return loginToken(ctx, c, "/api/v1/auth/login", map[string]any{"Password": conf.In("password"), "RememberMe": true}, "AccessToken")
		}, paths)
	})
	backups := func(d Docs) []map[string]any { a, _ := d["backups"].([]any); return objs(a) }
	notes := func(typ string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, _ := d["notifications"].([]any)
			return countWhere(a, func(m map[string]any) bool { return truthy(m["BackupID"]) && str(m, "Type") == typ }), nil
		}
	}
	register(&Def{
		Slug: "duplicati", Name: "Duplicati", Apps: []string{"duplicati"}, Upstream: up("duplicati", "widget.js", "proxy.js", "component.jsx"),
		Auth:       Auth{Kind: AuthSession},
		Inputs:     []Input{required(Input{Name: "password", Label: "UI password", Type: "password", Secret: true})},
		Adapter:    adapter,
		Borrow:     []Borrow{{From: "source", Kind: "duplicati", Inputs: map[string]string{"password": "password"}}},
		AllowWrite: []string{"POST /api/v1/auth/login"},
		Fields: []Field{
			{Key: "jobs", Label: "Jobs", Format: FNumber, Default: true, From: from, Value: lenOf("backups", "")},
			{Key: "stored", Label: "Stored", Format: FBytes, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				var s float64
				for _, b := range backups(d) {
					f, _ := num(get(Docs{"b": b}, "b", "Backup.Metadata.TargetFilesSize"))
					s += f
				}
				return s, nil
			}},
			{Key: "lastBackup", Label: "Last backup", Format: FDate, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				var last time.Time
				for _, b := range backups(d) {
					t, err := time.Parse("20060102T150405Z", toString(get(Docs{"b": b}, "b", "Backup.Metadata.LastBackupFinished")))
					if err == nil && t.After(last) {
						last = t
					}
				}
				if last.IsZero() {
					return nil, nil
				}
				return last.UTC().Format(time.RFC3339), nil
			}},
			{Key: "nextRun", Label: "Next run", Format: FDate, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				var next time.Time
				for _, b := range backups(d) {
					t, err := time.Parse(time.RFC3339, toString(get(Docs{"b": b}, "b", "Schedule.Time")))
					if err == nil && (next.IsZero() || t.Before(next)) {
						next = t
					}
				}
				if next.IsZero() {
					return nil, nil
				}
				return next.UTC().Format(time.RFC3339), nil
			}},
			{Key: "running", Label: "Running", Format: FNumber, From: []string{"state"}, Value: func(d Docs, _ *Conf) (any, error) {
				if truthy(get(d, "state", "ActiveTask")) {
					return 1.0, nil
				}
				return 0.0, nil
			}},
			{Key: "warnings", Label: "Warnings", Format: FNumber, From: []string{"notifications"}, Value: notes("Warning")},
			{Key: "errors", Label: "Errors", Format: FNumber, Default: true, From: []string{"notifications"}, Value: notes("Error")},
		},
		Guide: Guide{
			Needs:    "Duplicati's address (port 8200) and its UI password (Duplicati 2.1 and newer).",
			Steps:    []string{"Use the password set in Settings → Access (or with --webservice-password)."},
			ReadOnly: sessionReadOnly("Duplicati", "the login"),
			Failures: []string{"The login was refused: wrong password.", "HTTP 404 at login: Duplicati before 2.1 has no token login."},
		},
	})
}
