// Widget "evcc", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/evcc/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (powers in kW).

package widgets

import "math"

func init() {
	from := []string{"state"}
	data := func(d Docs) map[string]any {
		m, _ := d["state"].(map[string]any)
		if r, ok := m["result"].(map[string]any); ok {
			return r // before evcc 0.207 the answer was under "result"
		}
		return m
	}
	kw := func(f func(m map[string]any) float64) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			m := data(d)
			if m == nil {
				return nil, errorText("evcc sent no state")
			}
			v := f(m)
			if v <= 0 {
				return 0.0, nil
			}
			return math.Round(v/100) / 10, nil
		}
	}
	key := func(k string) func(map[string]any) float64 {
		return func(m map[string]any) float64 { f, _ := num(m[k]); return f }
	}
	register(&Def{
		Slug: "evcc", Name: "evcc", Apps: []string{"evcc"}, Upstream: up("evcc"),
		Endpoints: []Endpoint{{Name: "state", Path: "/api/state"}},
		Fields: []Field{
			{Key: "pv_power", Label: "PV (kW)", Format: FNumber, Default: true, From: from, Value: kw(key("pvPower"))},
			{Key: "grid_power", Label: "Grid (kW)", Format: FNumber, Default: true, From: from, Value: kw(func(m map[string]any) float64 {
				if f, ok := num(m["gridPower"]); ok {
					return f
				}
				f, _ := num(get(Docs{"m": m}, "m", "grid.power"))
				return f
			})},
			{Key: "home_power", Label: "Home (kW)", Format: FNumber, Default: true, From: from, Value: kw(key("homePower"))},
			{Key: "charge_power", Label: "Charging (kW)", Format: FNumber, Default: true, From: from, Value: kw(func(m map[string]any) float64 {
				lps, _ := m["loadpoints"].([]any)
				return sumOf(lps, "chargePower")
			})},
		},
		Guide: Guide{
			Needs:    "evcc's address (port 7070). evcc's API needs no key.",
			Steps:    []string{"Nothing to set up: Rackward reads /api/state, the numbers evcc's own page shows."},
			ReadOnly: "Rackward sends only GET /api/state; it never starts or stops charging.",
			Failures: []string{"Not a JSON answer: the address isn't evcc's web interface.",
				"Zeros at night: no PV power is the right answer then."},
		},
	})
}
