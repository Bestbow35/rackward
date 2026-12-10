// Widget "prometheusmetric", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/prometheusmetric/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; the queries, labels and formats are set in the UI.

package widgets

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// promFormats are the formats a PromQL row may pick.
var promFormats = []string{"number", "percent", "bytes", "bitrate", "byterate", "temperature", "duration", "text"}

func init() {
	const rows = 8
	from := []string{"queries"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		out := []any{}
		for _, r := range Rows(conf.In("metrics")) {
			if r["query"] == "" {
				out = append(out, nil)
				continue
			}
			v, err := c.GetJSON(ctx, "/api/v1/query?query="+url.QueryEscape(r["query"]), nil)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", defaultStr(r["label"], r["query"]), err)
			}
			out = append(out, v)
		}
		return Docs{"queries": out}, nil
	})
	value := func(d Docs, row map[string]string, i int) (any, error) {
		a, _ := d["queries"].([]any)
		if i >= len(a) || a[i] == nil {
			return nil, errorText("no query")
		}
		var raw any
		switch toString(get(Docs{"q": a[i]}, "q", "data.resultType")) {
		case "vector":
			raw = get(Docs{"q": a[i]}, "q", "data.result.0.value.1")
		case "scalar":
			raw = get(Docs{"q": a[i]}, "q", "data.result.1")
		}
		f := Format(defaultStr(row["format"], "number"))
		label := defaultStr(row["label"], fmt.Sprintf("Metric %d", i+1))
		if raw == nil {
			return Labeled{Label: label, Format: f, Value: nil}, nil
		}
		if f == FText {
			return Labeled{Label: label, Format: f, Value: toString(raw)}, nil
		}
		n, ok := num(raw)
		if !ok {
			return nil, fmt.Errorf("%q isn't a number", toString(raw))
		}
		if s := row["scale"]; s != "" {
			n *= scale(s)
		}
		return Labeled{Label: label, Format: f, Value: n}, nil
	}
	register(&Def{
		Slug: "prometheusmetric", Name: "Prometheus metric", Apps: []string{"prometheus"},
		Upstream: up("prometheusmetric"),
		Auth:     Auth{Kind: AuthBasic, Optional: true},
		Inputs: []Input{userInput, passInput,
			{Name: "metrics", Label: "Queries", Type: "rows", MaxRows: rows, Required: true,
				Help: "One block per query: its first value is shown.",
				Columns: []Column{{Name: "label", Label: "Label"},
					{Name: "query", Label: "PromQL", Help: "like node_load1{instance=\"10.0.0.5:9100\"}"},
					{Name: "format", Label: "Format", Options: promFormats},
					{Name: "scale", Label: "Scale", Help: "optional: a factor like 100 or 1/1024"}}}},
		Adapter: adapter,
		Fields:  rowFields("m", "Query", rows, rows, from, value, "metrics"),
		Guide: Guide{
			Needs: "Prometheus's address and one or more PromQL queries, each with a label and a format.",
			Steps: []string{"Try a query in Prometheus's Graph page first; a query that returns one series (or a scalar) works best.",
				"Pick the format the value is in: bytes for node_memory_*, percent for a ratio × 100 (set Scale to 100), temperature for °C."},
			ReadOnly: "Rackward sends only GET /api/v1/query (instant queries); PromQL can't change anything.",
			Failures: []string{"An empty block: the query returned no series; check its labels in Prometheus.",
				"HTTP 400: the query isn't valid PromQL."},
		},
	})
}

// scale reads a factor: "100", "0.001" or "1/1024" (Homepage's format.scale).
func scale(s string) float64 {
	if a, b, ok := strings.Cut(s, "/"); ok {
		n, d := 1.0, 1.0
		if a != "" {
			n, _ = strconv.ParseFloat(strings.TrimSpace(a), 64)
		}
		if b != "" {
			d, _ = strconv.ParseFloat(strings.TrimSpace(b), 64)
		}
		if d == 0 {
			return 1
		}
		return n / d
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 1
	}
	return f
}
