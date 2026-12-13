// Widget "peanut", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/peanut/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"device"}
	val := func(dotted, under string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			m, ok := d["device"].(map[string]any)
			if !ok {
				return nil, errorText("PeaNUT sent no device")
			}
			if v, ok := m[dotted]; ok {
				return v, nil
			}
			return m[under], nil
		}
	}
	register(&Def{
		Slug: "peanut", Name: "PeaNUT", Apps: []string{"peanut"}, Upstream: up("peanut"),
		Auth:      Auth{Kind: AuthBasic, Optional: true},
		Inputs:    []Input{required(Input{Name: "ups", Label: "UPS name", Type: "text", Help: "The UPS's name in NUT (ups.conf), like ups."}), userInput, passInput},
		Endpoints: []Endpoint{{Name: "device", Path: "/api/v1/devices/{ups}"}},
		Fields: []Field{
			{Key: "battery_charge", Label: "Battery", Format: FPercent, Default: true, From: from, Value: val("battery.charge", "battery_charge")},
			{Key: "ups_load", Label: "Load", Format: FPercent, Default: true, From: from, Value: val("ups.load", "ups_load")},
			{Key: "ups_status", Label: "Status", Format: FText, Default: true, From: from, Value: func(d Docs, c *Conf) (any, error) {
				v, _ := val("ups.status", "ups_status")(d, c)
				s, _ := v.(string)
				switch s {
				case "OL":
					return "Online", nil
				case "OB":
					return "On battery", nil
				case "LB":
					return "Low battery", nil
				case "":
					return "-", nil
				}
				return s, nil
			}},
		},
		Guide: Guide{
			Needs:    "PeaNUT's address and the UPS's name in NUT. Rackward's own NUT source reads the UPS directly; this widget is for PeaNUT.",
			Steps:    []string{"Use the UPS name PeaNUT lists. If PeaNUT has a login (WEB_USERNAME / WEB_PASSWORD), enter it."},
			ReadOnly: "Rackward sends only GET /api/v1/devices/<ups>; PeaNUT's commands are never called.",
			Failures: []string{"HTTP 404: the UPS name is wrong.", "HTTP 401: PeaNUT has a login and it's missing or wrong."},
		},
	})
}
