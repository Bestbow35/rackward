// Widget "speedtest", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/speedtest/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"latest"}
	rate := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			if e := get(d, "latest", "error"); truthy(e) {
				return nil, errorText("Speedtest Tracker: " + toString(e))
			}
			f, err := getNum(d, "latest", "data."+key)
			if err != nil {
				return nil, err
			}
			if c.In("version") == "2" {
				return f * 8, nil // bytes/s
			}
			return f * 1e6, nil // Mbit/s
		}
	}
	register(&Def{
		Slug: "speedtest", Name: "Speedtest Tracker", Apps: []string{"speedtest-tracker"}, Upstream: up("speedtest"),
		Auth: Auth{Kind: AuthBearer, Optional: true},
		Inputs: []Input{{Name: "key", Label: "API token", Type: "password", Secret: true,
			Help: "Version 2 only: an API token with the results:read ability."}, versionInput("2", "1", "2")},
		Adapter: byVersion(map[string]func(*Conf) string{"latest": func(c *Conf) string {
			if c.In("version") == "1" {
				return "/api/speedtest/latest"
			}
			return "/api/v1/results/latest"
		}}),
		Fields: []Field{
			{Key: "download", Label: "Download", Format: FBitRate, Default: true, From: from, Value: rate("download")},
			{Key: "upload", Label: "Upload", Format: FBitRate, Default: true, From: from, Value: rate("upload")},
			{Key: "ping", Label: "Ping (ms)", Format: FNumber, Default: true, From: from, Path: "data.ping"},
		},
		Guide: Guide{
			Needs: "Speedtest Tracker's address, and for version 1.x (API version 2) an API token.",
			Steps: []string{"In Speedtest Tracker open API Tokens → Create, tick only results:read, and copy the token.",
				"Pick API version 1 for the old 0.x releases (no token)."},
			ReadOnly: "The token can only read results, and Rackward only reads the latest one: it never starts a test.",
			Failures: []string{"HTTP 401 or 403: the token is wrong or lacks results:read.",
				"HTTP 404: the API version doesn't match the installed release."},
		},
	})
}
