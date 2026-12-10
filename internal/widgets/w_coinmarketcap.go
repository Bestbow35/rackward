// Widget "coinmarketcap", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/coinmarketcap/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (one list; the period is a setting).

package widgets

import (
	"context"
	"net/url"
	"slices"
	"strings"
)

func init() {
	split := func(s string) []string {
		var out []string
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		q := url.Values{"convert": {defaultStr(conf.In("currency"), "USD")}}
		if s := split(conf.In("slugs")); len(s) > 0 {
			q.Set("slug", strings.Join(s, ","))
		} else if s := split(conf.In("symbols")); len(s) > 0 {
			q.Set("symbol", strings.ToUpper(strings.Join(s, ",")))
		} else {
			return nil, errorText("set the coins: symbols or slugs")
		}
		v, err := c.GetJSON(ctx, "https://pro-api.coinmarketcap.com/v1/cryptocurrency/quotes/latest?"+q.Encode(), nil)
		return Docs{"quotes": v}, err
	})
	register(&Def{
		Slug: "coinmarketcap", Name: "CoinMarketCap", Upstream: up("coinmarketcap"),
		Internet: true, Calls: []string{"pro-api.coinmarketcap.com"}, NoURL: true,
		Auth: Auth{Kind: AuthHeader, Name: "X-CMC_PRO_API_KEY"},
		Inputs: []Input{keyInput("API key", "pro.coinmarketcap.com → API key."),
			{Name: "symbols", Label: "Symbols", Type: "text", Help: "Comma-separated, e.g. BTC, ETH."},
			{Name: "slugs", Label: "Slugs", Type: "text", Help: "Instead of symbols: e.g. bitcoin, ethereum."},
			{Name: "currency", Label: "Currency", Type: "text", Default: "USD"},
			{Name: "range", Label: "Change over", Type: "select", Options: []string{"1h", "24h", "7d", "30d"}, Default: "1h"}},
		Adapter: adapter,
		ListLen: 10,
		Fields: []Field{
			{Key: "coins", Label: "Coins", Format: FList, Default: true, From: []string{"quotes"}, Value: func(d Docs, c *Conf) (any, error) {
				m, ok := get(d, "quotes", "data").(map[string]any)
				if !ok {
					return nil, errorText("no data in the answer")
				}
				cur := strings.ToUpper(defaultStr(c.In("currency"), "USD"))
				rng := defaultStr(c.In("range"), "1h")
				order := append(split(strings.ToLower(c.In("slugs"))), split(strings.ToUpper(c.In("symbols")))...)
				type coin struct {
					it  Item
					pos int
				}
				var cs []coin
				for k, v := range m {
					o, _ := v.(map[string]any)
					if a, ok := v.([]any); ok && len(a) > 0 { // v2-style lists per symbol
						o, _ = a[0].(map[string]any)
					}
					q := Docs{"c": o}
					ch := get(q, "c", "quote."+cur+".percent_change_"+rng)
					if ch == nil {
						continue
					}
					price, _ := num(get(q, "c", "quote."+cur+".price"))
					p, _ := num(ch)
					pos := slices.Index(order, k)
					if i := slices.Index(order, toString(get(q, "c", "slug"))); i >= 0 {
						pos = i
					}
					cs = append(cs, coin{Item{Title: toString(get(q, "c", "name")), Sub: money(price, cur) + " · " + signedPct(p)}, pos})
				}
				slices.SortFunc(cs, func(a, b coin) int {
					if a.pos != b.pos {
						return a.pos - b.pos
					}
					return strings.Compare(a.it.Title, b.it.Title)
				})
				out := []Item{}
				for _, c := range cs {
					out = append(out, c.it)
				}
				return out, nil
			}},
		},
		Guide: Guide{
			Needs: "Widgets that call internet services switched on (Settings → Home), and a CoinMarketCap API key (the free plan is enough).",
			Steps: []string{"Sign up on pro.coinmarketcap.com and copy the key from the dashboard.",
				"List the coins by symbol (BTC) or by slug (bitcoin), comma-separated."},
			ReadOnly: "CoinMarketCap's API only has reads; Rackward sends one GET per read to pro-api.coinmarketcap.com.",
			Failures: []string{"HTTP 401: wrong key.", "HTTP 429: over the plan's credits; read less often.",
				"\"Widgets that call internet services are off\": turn them on in Settings → Home."},
		},
	})
}
