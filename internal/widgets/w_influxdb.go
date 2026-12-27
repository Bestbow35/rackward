// Widget "influxdb" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import "strings"

func init() {
	health := []string{"health"}
	register(&Def{
		Slug: "influxdb", Name: "InfluxDB", Own: true, Apps: []string{"influxdb"}, Upstream: "Rackward",
		Auth:      Auth{Kind: AuthHeader, Name: "Authorization", Prefix: "Token "},
		Inputs:    []Input{keyInput("API token", "Load Data → API Tokens → Custom API Token, with Read on the buckets.")},
		Endpoints: []Endpoint{{Name: "health", Path: "/health"}, {Name: "buckets", Path: "/api/v2/buckets?limit=100"}},
		Fields: []Field{
			{Key: "status", Label: "Status", Format: FText, Default: true, From: health, Value: func(d Docs, _ *Conf) (any, error) {
				switch s, _ := get(d, "health", "status").(string); s {
				case "pass":
					return "Healthy", nil
				case "fail":
					return "Failing", nil
				}
				return nil, errorText("the answer isn't InfluxDB's")
			}},
			{Key: "buckets", Label: "Buckets", Format: FNumber, Default: true, From: []string{"buckets"},
				Value: countOf("buckets", "buckets", func(m map[string]any) bool { return str(m, "type") != "system" })},
			{Key: "version", Label: "Version", Format: FText, Default: true, From: health, Value: func(d Docs, _ *Conf) (any, error) {
				v, _ := get(d, "health", "version").(string)
				return strings.TrimPrefix(v, "v"), nil
			}},
		},
		Guide: simpleGuide("InfluxDB", "InfluxDB 2's address (port 8086) and an API token that can only read.",
			[]string{"In InfluxDB open Load Data → API Tokens → Generate API Token → Custom API Token.",
				"Tick Read for the buckets to count, and nothing under Write."},
			"Fewer buckets than expected: the count is what the token may read.",
			"HTTP 404 for Buckets: InfluxDB 1 and 3 have no such list; only version 2 is read."),
	})
}
