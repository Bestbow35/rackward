// Widget "myspeed", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/myspeed/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"info"}
	latest := func(d Docs) (map[string]any, error) {
		if msg, _ := get(d, "info", "message").(string); msg != "" {
			return nil, errorText("MySpeed: " + msg)
		}
		a, _ := d["info"].([]any)
		rows := objs(a)
		if len(rows) == 0 {
			return nil, errorText("MySpeed has no test results yet")
		}
		if e := str(rows[0], "error"); e != "" {
			return nil, errorText("the last test failed: " + e)
		}
		return rows[0], nil
	}
	mbit := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			r, err := latest(d)
			if err != nil {
				return nil, err
			}
			f, _ := num(r[key])
			return f * 1e6, nil
		}
	}
	register(&Def{
		Slug: "myspeed", Name: "MySpeed", Apps: []string{"myspeed"}, Upstream: up("myspeed"),
		Auth:      Auth{Kind: AuthHeader, Name: "Password", Key: "password", Optional: true},
		Inputs:    []Input{{Name: "password", Label: "Password", Type: "password", Secret: true, Help: "Only if MySpeed has a password."}},
		Endpoints: []Endpoint{{Name: "info", Path: "/api/speedtests?limit=1"}},
		Fields: []Field{
			{Key: "download", Label: "Download", Format: FBitRate, Default: true, From: from, Value: mbit("download")},
			{Key: "upload", Label: "Upload", Format: FBitRate, Default: true, From: from, Value: mbit("upload")},
			{Key: "ping", Label: "Ping (ms)", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				r, err := latest(d)
				if err != nil {
					return nil, err
				}
				f, _ := num(r["ping"])
				return f, nil
			}},
		},
		Guide: Guide{
			Needs:    "MySpeed's address (port 5216) and its password, if it has one.",
			Steps:    []string{"Nothing to set up: Rackward reads the latest result MySpeed already has."},
			ReadOnly: "Rackward only reads past results with GET /api/speedtests; it never starts a test.",
			Failures: []string{"HTTP 401: MySpeed has a password and it's missing or wrong.",
				"\"The last test failed\": MySpeed's own last test had an error; it shows on its page too."},
		},
	})
}
