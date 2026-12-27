// Widget "victoriametrics" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

func init() {
	from := []string{"tsdb"}
	register(&Def{
		Slug: "victoriametrics", Name: "VictoriaMetrics", Own: true, Apps: []string{"victoriametrics"}, Upstream: "Rackward",
		Auth:      Auth{Kind: AuthBasic, Optional: true},
		Inputs:    []Input{userInput, passInput},
		URLHelp:   "http://<server>:8428, or for a cluster vmselect with its path: http://<server>:8481/select/0/prometheus.",
		Endpoints: []Endpoint{{Name: "tsdb", Path: "/api/v1/status/tsdb?topN=1"}},
		Fields: []Field{
			{Key: "series", Label: "Series today", Format: FNumber, Default: true, From: from, Path: "data.totalSeries"},
			{Key: "labels", Label: "Label pairs", Format: FNumber, Default: true, From: from, Path: "data.totalLabelValuePairs"},
			{Key: "biggest", Label: "Biggest metric", Format: FText, From: from, Path: "data.seriesCountByMetricName.0.name"},
			{Key: "biggestSeries", Label: "Its series", Format: FNumber, From: from, Path: "data.seriesCountByMetricName.0.value"},
		},
		Guide: Guide{
			Needs:    "VictoriaMetrics' address (port 8428). A user name and password only when it was started with -httpAuth.username.",
			Steps:    []string{"Enter the address. For a cluster use vmselect's, with /select/<tenant>/prometheus behind it."},
			ReadOnly: "Rackward sends only GET /api/v1/status/tsdb.",
			Failures: []string{"HTTP 400 for a cluster: the address lacks /select/0/prometheus.", "Series today counts since midnight UTC, so it starts low each day."},
		},
	})
}
