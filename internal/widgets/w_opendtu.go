// Widget "opendtu", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/opendtu/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "math"

func init() {
	from := []string{"status"}
	limit := func(d Docs) (float64, error) {
		a, err := list(d, "status", "inverters")
		if err != nil {
			return 0, err
		}
		return sumOf(a, "limit_absolute"), nil
	}
	register(&Def{
		Slug: "opendtu", Name: "OpenDTU", Apps: []string{"opendtu"}, Upstream: up("opendtu"),
		Endpoints: []Endpoint{{Name: "status", Path: "/api/livedata/status"}},
		Fields: []Field{
			{Key: "yieldDay", Label: "Today (Wh)", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				f, err := getNum(d, "status", "total.YieldDay.v")
				return math.Round(f), err
			}},
			{Key: "relativePower", Label: "Of limit", Format: FPercent, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				p, err := getNum(d, "status", "total.Power.v")
				if err != nil {
					return nil, err
				}
				l, err := limit(d)
				if err != nil {
					return nil, err
				}
				return math.Round(pct(p, l)), nil
			}},
			{Key: "absolutePower", Label: "Power (W)", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				f, err := getNum(d, "status", "total.Power.v")
				return math.Round(f), err
			}},
			{Key: "limit", Label: "Limit (W)", Format: FNumber, Default: true, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				l, err := limit(d)
				return math.Round(l), err
			}},
		},
		Guide: Guide{
			Needs:    "OpenDTU's address. Its live data needs no password.",
			Steps:    []string{"Nothing to set up: Rackward reads /api/livedata/status, what OpenDTU's live view shows."},
			ReadOnly: "Rackward sends only GET /api/livedata/status; it never changes a power limit.",
			Failures: []string{"Not a JSON answer: the address isn't OpenDTU.",
				"Today in Wh: OpenDTU reports the day's yield in its own unit (YieldDay.u), Wh by default."},
		},
	})
}
