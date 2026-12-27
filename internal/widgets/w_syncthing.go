// Widget "syncthing", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/syncthing/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	register(&Def{
		Slug: "syncthing", Name: "Syncthing", Apps: []string{"syncthing"}, Upstream: up("syncthing"),
		Auth:    Auth{Kind: AuthHeader, Name: "X-API-Key"},
		Version: versionAt("/rest/system/version"),
		Inputs:  []Input{keyInput("API key", "Actions → Settings → General → API Key.")},
		Endpoints: []Endpoint{{Name: "connections", Path: "/rest/system/connections"}, {Name: "completion", Path: "/rest/db/completion"},
			{Name: "errors", Path: "/rest/system/error"}},
		Fields: []Field{
			{Key: "connected", Label: "Connected", Format: FText, Default: true, From: []string{"connections"}, Value: func(d Docs, _ *Conf) (any, error) {
				m, ok := get(d, "connections", "connections").(map[string]any)
				if !ok {
					return nil, errorText("Syncthing sent no connections")
				}
				var on float64
				for _, v := range m {
					if c, _ := v.(map[string]any); c["connected"] == true {
						on++
					}
				}
				return ofTotal(on, float64(len(m))), nil
			}},
			{Key: "synced", Label: "Synced", Format: FPercent, Default: true, From: []string{"completion"}, Path: "completion"},
			{Key: "errors", Label: "Errors", Format: FNumber, Default: true, From: []string{"errors"}, Value: func(d Docs, _ *Conf) (any, error) {
				a, _ := get(d, "errors", "errors").([]any)
				return float64(len(a)), nil
			}},
			{Key: "storage", Label: "Storage", Format: FBytes, Default: true, From: []string{"completion"}, Path: "globalBytes"},
		},
		Guide: Guide{
			Needs:    "Syncthing's GUI address (port 8384) and its API key.",
			Steps:    []string{"In Syncthing open Actions → Settings → General and copy the API Key."},
			ReadOnly: "Syncthing's key can do anything the GUI can, so Rackward only sends GET requests with it (httpx refuses the rest before it leaves).",
			Failures: []string{"HTTP 403: wrong key, or Rackward's address isn't allowed by the GUI's listen address.",
				"Host check errors: add Rackward's host name to the GUI, or use the address Syncthing listens on."},
		},
	})
}
