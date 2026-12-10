// Widget "scrutiny", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/scrutiny/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"summary", "settings"}
	devices := func(d Docs) ([]float64, error) {
		m, ok := get(d, "summary", "data.summary").(map[string]any)
		if !ok {
			return nil, errorText("Scrutiny sent no summary")
		}
		var out []float64
		for _, v := range m {
			dev, _ := get(Docs{"v": v}, "v", "device").(map[string]any)
			if dev == nil || dev["archived"] == true {
				continue
			}
			s, _ := num(dev["device_status"])
			out = append(out, s)
		}
		return out, nil
	}
	failed := func(st, threshold float64) bool {
		return (st > 0 && st <= 3 && threshold == 3) || st == threshold || st == 3
	}
	tally := func(which string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			ds, err := devices(d)
			if err != nil {
				return nil, err
			}
			th, err := getNum(d, "settings", "settings.metrics.status_threshold")
			if err != nil {
				return nil, err
			}
			var f, u float64
			for _, s := range ds {
				if failed(s, th) {
					f++
				}
				if s < 0 || s > 3 {
					u++
				}
			}
			switch which {
			case "failed":
				return f, nil
			case "unknown":
				return u, nil
			}
			return float64(len(ds)) - f - u, nil
		}
	}
	register(&Def{
		Slug: "scrutiny", Name: "Scrutiny", Apps: []string{"scrutiny"}, Upstream: up("scrutiny"),
		Endpoints: []Endpoint{{Name: "summary", Path: "/api/summary"}, {Name: "settings", Path: "/api/settings"}},
		Fields: []Field{
			{Key: "passed", Label: "Passed", Format: FNumber, Default: true, From: from, Value: tally("passed")},
			{Key: "failed", Label: "Failed", Format: FNumber, Default: true, From: from, Value: tally("failed")},
			{Key: "unknown", Label: "Unknown", Format: FNumber, Default: true, From: from, Value: tally("unknown")},
		},
		Guide: Guide{
			Needs:    "Scrutiny's web address (port 8080). Its API needs no key.",
			Steps:    []string{"Nothing to set up: Rackward reads the same summary as Scrutiny's dashboard, and its failure threshold."},
			ReadOnly: "Rackward sends only GET /api/summary and /api/settings.",
			Failures: []string{"Not a JSON answer: the address is the collector's, not the web app's.",
				"Failed counts follow Scrutiny's own threshold setting (SMART, Scrutiny or both)."},
		},
	})
}
