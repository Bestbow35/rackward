// Widget "esphome", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/esphome/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	states := func(want func(v any) bool) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			m, ok := d["ping"].(map[string]any)
			if !ok {
				return nil, errorText("ESPHome sent no device list")
			}
			n := 0
			for _, v := range m {
				if want(v) {
					n++
				}
			}
			return float64(n), nil
		}
	}
	from := []string{"ping"}
	register(&Def{
		Slug: "esphome", Name: "ESPHome", Apps: []string{"esphome"}, Upstream: up("esphome"),
		Auth:      Auth{Kind: AuthBasic},
		Inputs:    []Input{userInput, passInput},
		Endpoints: []Endpoint{{Name: "ping", Path: "/ping"}},
		Fields: []Field{
			{Key: "online", Label: "Online", Format: FNumber, Default: true, From: from, Value: states(func(v any) bool { return v == true })},
			{Key: "offline", Label: "Offline", Format: FNumber, Default: true, From: from, Value: states(func(v any) bool { return v == false })},
			{Key: "offline_alt", Label: "Not online", Format: FNumber, Default: true, From: from, Value: states(func(v any) bool { return v != true })},
			{Key: "unknown", Label: "Unknown", Format: FNumber, From: from, Value: states(func(v any) bool { return v == nil })},
			{Key: "total", Label: "Total", Format: FNumber, Default: true, From: from, Value: states(func(any) bool { return true })},
		},
		Guide: Guide{
			Needs: "The ESPHome dashboard's address (port 6052), and its username and password if it has them.",
			Steps: []string{"If the dashboard runs with --username and --password, enter those; otherwise leave both empty.",
				"Rackward reads /ping, the device list the dashboard itself shows."},
			ReadOnly: "Rackward sends only GET /ping; it never compiles, uploads or changes a device.",
			Failures: []string{"HTTP 401: wrong username or password.",
				"Not a JSON answer: the address points at Home Assistant's ESPHome add-on page; use the add-on's own port."},
		},
	})
}
