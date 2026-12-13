// Widget "netalertx", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/netalertx/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "math"

func init() {
	from := []string{"totals"}
	at := func(i int) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			a, err := list(d, "totals", "")
			if err != nil {
				return nil, err
			}
			if i >= len(a) {
				return nil, errorText("NetAlertX sent fewer totals than expected")
			}
			f, _ := num(a[i])
			return math.Trunc(f), nil
		}
	}
	register(&Def{
		Slug: "netalertx", Name: "NetAlertX", Apps: []string{"netalertx"}, Upstream: up("netalertx"),
		Auth: Auth{Kind: AuthBearer, Optional: true},
		Inputs: []Input{{Name: "key", Label: "API token", Type: "password", Secret: true, Help: "Settings → System → API token (version 2)."},
			versionInput("2", "1", "2")},
		Adapter: byVersion(map[string]func(*Conf) string{"totals": func(c *Conf) string {
			if c.In("version") == "1" {
				return "/php/server/devices.php?action=getDevicesTotals"
			}
			return "/devices/totals"
		}}),
		Fields: []Field{
			{Key: "total", Label: "Total", Format: FNumber, Default: true, From: from, Value: at(0)},
			{Key: "connected", Label: "Connected", Format: FNumber, Default: true, From: from, Value: at(1)},
			{Key: "new_devices", Label: "New", Format: FNumber, Default: true, From: from, Value: at(3)},
			{Key: "down_alerts", Label: "Down alerts", Format: FNumber, Default: true, From: from, Value: at(4)},
		},
		Guide: Guide{
			Needs: "NetAlertX's address: for version 2 its API (GraphQL server, port 20212), for version 1 the web UI, and the API token.",
			Steps: []string{"In NetAlertX open Settings → System and copy the API token (API_TOKEN).",
				"Pick version 1 only for old Pi.Alert-era releases that still have /php/server/devices.php."},
			ReadOnly: "Rackward sends only GET requests for the device totals.",
			Failures: []string{"HTTP 403: the API token is missing or wrong.",
				"HTTP 404: the version doesn't match, or version 2 is pointed at the web UI port instead of the API port."},
		},
	})
}
