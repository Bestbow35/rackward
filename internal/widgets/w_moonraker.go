// Widget "moonraker", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/moonraker/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (one query for the three objects).

package widgets

func init() {
	from := []string{"objects"}
	st := func(d Docs, path string) any { return get(d, "objects", "result.status."+path) }
	standby := func(d Docs) bool { return toString(st(d, "print_stats.state")) == "standby" }
	register(&Def{
		Slug: "moonraker", Name: "Moonraker (Klipper)", Apps: []string{"mainsail", "fluidd"}, Upstream: up("moonraker"),
		Auth:      Auth{Kind: AuthHeader, Name: "X-API-Key", Optional: true},
		Inputs:    []Input{{Name: "key", Label: "API key", Type: "password", Secret: true, Help: "Only if Moonraker asks for one (trusted clients need none)."}},
		Endpoints: []Endpoint{{Name: "objects", Path: "/printer/objects/query?print_stats&display_status&webhooks"}},
		Fields: []Field{
			{Key: "printer_state", Label: "Printer", Format: FText, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				return capitalise(toString(st(d, "webhooks.state"))), nil
			}},
			{Key: "layers", Label: "Layers", Format: FText, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				if standby(d) {
					return "- / -", nil
				}
				cur, total := "-", "-"
				if v := st(d, "print_stats.info.current_layer"); v != nil {
					cur = toString(v)
				}
				if v := st(d, "print_stats.info.total_layer"); v != nil {
					total = toString(v)
				}
				return cur + " / " + total, nil
			}},
			{Key: "print_progress", Label: "Progress", Format: FPercent, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				if standby(d) {
					return nil, nil
				}
				p, err := getNum(d, "objects", "result.status.display_status.progress")
				return p * 100, err
			}},
			{Key: "print_status", Label: "Status", Format: FText, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				if toString(st(d, "webhooks.state")) == "shutdown" {
					return "Shutdown", nil
				}
				return capitalise(toString(st(d, "print_stats.state"))), nil
			}},
		},
		Guide: Guide{
			Needs:    "Moonraker's address (the one Mainsail or Fluidd talks to, port 7125 or the web UI's).",
			Steps:    []string{"Moonraker trusts the addresses in [authorization] trusted_clients; add Rackward's there, or make an API key in Mainsail (Settings → Interface → API key) and enter it."},
			ReadOnly: "Rackward sends only GET /printer/objects/query; it never sends G-code, starts or stops a print.",
			Failures: []string{"HTTP 401 or 403: Rackward's address isn't trusted and no key was given.",
				"Printer \"Shutdown\": Klipper is in shutdown; restart it from Mainsail or Fluidd."},
		},
	})
}
