// Widget "dawarich" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

func init() {
	from := []string{"stats"}
	km := func(path string) func(Docs, *Conf) (any, error) {
		return func(d Docs, _ *Conf) (any, error) {
			n, err := getNum(d, "stats", path)
			return fmtNum(float64(int(n))) + " km", err
		}
	}
	register(&Def{
		Slug: "dawarich", Name: "Dawarich", Own: true, Apps: []string{"dawarich"}, Upstream: "Rackward",
		Auth:      Auth{Kind: AuthBearer},
		Inputs:    []Input{keyInput("API key", "Your account (top right) → Account.")},
		Endpoints: []Endpoint{{Name: "stats", Path: "/api/v1/stats"}},
		Fields: []Field{
			{Key: "distance", Label: "Distance", Format: FText, Default: true, From: from, Value: km("totalDistanceKm")},
			{Key: "year", Label: "This year", Format: FText, From: from, Value: func(d Docs, c *Conf) (any, error) {
				a, err := listOrNone(d, "stats", "yearlyStats")
				for _, m := range objs(a) {
					if y, _ := num(m["year"]); int(y) == nowFunc().Year() {
						n, _ := num(m["totalDistanceKm"])
						return fmtNum(float64(int(n))) + " km", nil
					}
				}
				return "0 km", err
			}},
			{Key: "countries", Label: "Countries", Format: FNumber, Default: true, From: from, Path: "totalCountriesVisited"},
			{Key: "cities", Label: "Cities", Format: FNumber, Default: true, From: from, Path: "totalCitiesVisited"},
			{Key: "points", Label: "Points", Format: FNumber, From: from, Path: "totalPointsTracked"},
		},
		Guide: simpleGuide("Dawarich", "Dawarich's address (port 3000) and your API key.",
			[]string{"In Dawarich open your account and copy the API key.",
				"The key can also add places: Rackward only ever sends GET with it, and reads totals, never where you were."},
			"Countries and cities are 0: Dawarich has no place lookup (reverse geocoding) set up."),
	})
}
