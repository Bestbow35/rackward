// Widget "ghostfolio", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/ghostfolio/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "math"

func init() {
	perf := func(doc string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			for _, p := range []string{"performance.netPerformancePercentageWithCurrencyEffect",
				"performance.grossPerformancePercentage", "performance.currentGrossPerformancePercent"} {
				if f, ok := num(get(d, doc, p)); ok && get(d, doc, p) != nil {
					return math.Round(f*10000) / 100, nil
				}
			}
			return nil, errorText(doc + ": no performance in the answer")
		}
	}
	register(&Def{
		Slug: "ghostfolio", Name: "Ghostfolio", Apps: []string{"ghostfolio"}, Upstream: up("ghostfolio"),
		Auth:   Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("Auth token", "The bearer token Ghostfolio's API takes (POST /api/v1/auth/anonymous with your security token).")},
		Endpoints: []Endpoint{{Name: "today", Path: "/api/v2/portfolio/performance?range=1d"},
			{Name: "year", Path: "/api/v2/portfolio/performance?range=1y"},
			{Name: "max", Path: "/api/v2/portfolio/performance?range=max"},
			{Name: "user", Path: "/api/v1/user"}},
		Fields: []Field{
			{Key: "gross_percent_today", Label: "Today", Format: FPercent, Default: true, From: []string{"today"}, Value: perf("today")},
			{Key: "gross_percent_1y", Label: "One year", Format: FPercent, Default: true, From: []string{"year"}, Value: perf("year")},
			{Key: "gross_percent_max", Label: "All time", Format: FPercent, Default: true, From: []string{"max"}, Value: perf("max")},
			{Key: "net_worth", Label: "Net worth", Format: FText, From: []string{"today", "user"}, Value: func(d Docs, _ *Conf) (any, error) {
				w, err := getNum(d, "today", "performance.currentNetWorth")
				if err != nil {
					return nil, err
				}
				cur := toString(get(d, "user", "settings.baseCurrency"))
				if get(d, "user", "settings.baseCurrency") == nil {
					cur, _ = get(d, "user", "settings.currency").(string)
				}
				return money(w, cur), nil
			}},
		},
		Guide: simpleGuide("Ghostfolio", "Ghostfolio's address and a bearer token for its API.",
			[]string{"In Ghostfolio open My Ghostfolio → Account and copy the security token.",
				"Exchange it once: POST /api/v1/auth/anonymous with {\"accessToken\": \"<security token>\"}; paste the authToken it returns.",
				"The token expires after Ghostfolio's session lifetime (180 days by default); make a new one then."},
			"HTTP 401: the token expired."),
	})
}
