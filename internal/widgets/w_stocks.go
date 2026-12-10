// Widget "stocks", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/stocks/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (one list; the Finnhub key is the widget's own).

package widgets

import (
	"context"
	"net/url"
	"strings"
)

// maxTickers caps a stocks widget's watch list (Homepage's limit).
const maxTickers = 28

func init() {
	tickers := func(c *Conf) ([]string, error) {
		var out []string
		seen := map[string]bool{}
		for _, p := range strings.Split(c.In("watchlist"), ",") {
			p = strings.ToUpper(strings.TrimSpace(p))
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			out = append(out, p)
		}
		if len(out) == 0 || len(out) > maxTickers {
			return nil, errorText("list 1 to 28 tickers")
		}
		return out, nil
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		docs := Docs{}
		for _, n := range need {
			switch n {
			case "quotes":
				ts, err := tickers(conf)
				if err != nil {
					return nil, err
				}
				q := map[string]any{}
				for _, t := range ts {
					v, err := c.GetJSON(ctx, "https://finnhub.io/api/v1/quote?symbol="+url.QueryEscape(t), nil)
					if err != nil {
						return nil, err
					}
					q[t] = v
				}
				docs[n] = q
			case "market":
				v, err := c.GetJSON(ctx, "https://finnhub.io/api/v1/stock/market-status?exchange=US", nil)
				if err != nil {
					return nil, err
				}
				docs[n] = v
			}
		}
		return docs, nil
	})
	register(&Def{
		Slug: "stocks", Info: true, Name: "Stocks (Finnhub)", Upstream: up("stocks"),
		Internet: true, Calls: []string{"finnhub.io"}, NoURL: true,
		Auth: Auth{Kind: AuthHeader, Name: "X-Finnhub-Token"},
		Inputs: []Input{keyInput("Finnhub API key", "finnhub.io → Dashboard."),
			required(Input{Name: "watchlist", Label: "Tickers", Type: "text", Help: "Comma-separated, up to 28 (e.g. AAPL, MSFT)."})},
		Adapter: adapter,
		ListLen: 10,
		Fields: []Field{
			{Key: "watchlist", Label: "Watch list", Format: FList, Default: true, From: []string{"quotes"}, Value: func(d Docs, c *Conf) (any, error) {
				ts, err := tickers(c)
				if err != nil {
					return nil, err
				}
				out := []Item{}
				for _, t := range ts {
					q := Docs{"q": get(d, "quotes", t)}
					it := Item{Title: t, Sub: "no quote"}
					if p, ok := num(get(q, "q", "c")); ok && p != 0 {
						dp, _ := num(get(q, "q", "dp"))
						it.Sub = money(p, "USD") + " · " + signedPct(dp)
					}
					out = append(out, it)
				}
				return out, nil
			}},
			{Key: "market", Label: "US market", Format: FText, From: []string{"market"}, Value: func(d Docs, _ *Conf) (any, error) {
				if truthy(get(d, "market", "isOpen")) {
					return "Open", nil
				}
				return "Closed", nil
			}},
		},
		Guide: Guide{
			Needs: "Widgets that call internet services switched on (Settings → Home), and a Finnhub API key (the free plan is enough).",
			Steps: []string{"Sign up on finnhub.io and copy the key from the dashboard.",
				"List the tickers, comma-separated. Each read asks Finnhub once per ticker: the free plan allows 60 a minute."},
			ReadOnly: "Finnhub's API only has reads; Rackward sends GET requests to finnhub.io.",
			Failures: []string{"HTTP 401: wrong key.", "HTTP 429: too many tickers for the interval; read less often.",
				"\"Widgets that call internet services are off\": turn them on in Settings → Home."},
		},
	})
}
