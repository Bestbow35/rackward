// Widget "romm", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/romm/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"stats"}
	register(&Def{
		Slug: "romm", Name: "RomM", Apps: []string{"romm"}, Upstream: up("romm"),
		Auth:      Auth{Kind: AuthBasic},
		Inputs:    []Input{userInput, passInput},
		Endpoints: []Endpoint{{Name: "stats", Path: "/api/stats"}},
		Fields: []Field{
			{Key: "platforms", Label: "Platforms", Format: FNumber, Default: true, From: from, Path: "PLATFORMS"},
			{Key: "totalRoms", Label: "Games", Format: FNumber, Default: true, From: from, Path: "ROMS"},
			{Key: "saves", Label: "Saves", Format: FNumber, Default: true, From: from, Path: "SAVES"},
			{Key: "states", Label: "States", Format: FNumber, Default: true, From: from, Path: "STATES"},
			{Key: "screenshots", Label: "Screenshots", Format: FNumber, From: from, Path: "SCREENSHOTS"},
			{Key: "totalfilesize", Label: "Total size", Format: FBytes, From: from,
				Value: func(d Docs, _ *Conf) (any, error) {
					if f, ok := num(get(d, "stats", "FILESIZE")); ok {
						return f, nil
					}
					return getNum(d, "stats", "TOTAL_FILESIZE_BYTES")
				}},
		},
		Guide: Guide{
			Needs:    "RomM's address and a user's name and password.",
			Steps:    []string{"In RomM make a user with the Viewer role and type its name and password here."},
			ReadOnly: "Rackward sends only GET requests to RomM (httpx refuses anything else before it leaves); a Viewer can't change anything anyway.",
			Failures: []string{"HTTP 401 or 403: the username or password is wrong.",
				"Not a JSON answer: the address points at another app or a login page in front of it."},
		},
	})
}
