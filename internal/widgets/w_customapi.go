// Widget "customapi", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/customapi/widget.js, utils.js and component.jsx. Homepage is
// licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go
// for Rackward's server-side engine; GET only (Homepage also allows POST), and
// every field is a custom field set in the UI with the same refusals.

package widgets

import (
	"context"
	"errors"
	"strings"
	"sync"
)

// deviceTimeout reads one address on a shorter limit than a whole round
// (ReadTimeout): a device that accepts the connection and stays silent
// carries its own failure instead of holding up the others.
const deviceTimeout = ReadTimeout / 2

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		hdr := map[string]string{}
		if name := strings.TrimSpace(conf.In("header")); name != "" && conf.In("key") != "" {
			hdr[name] = conf.In("key")
		}
		type ask struct{ key, url string }
		asks := []ask{}
		if strings.TrimSpace(conf.URL) != "" {
			asks = append(asks, ask{"answer", ""})
		}
		var order []string
		seen := map[string]bool{}
		for _, row := range Rows(conf.In("sources")) {
			name, u := strings.TrimSpace(row["name"]), strings.TrimSpace(row["url"])
			if name == "" || u == "" || seen[name] {
				continue
			}
			seen[name] = true
			order = append(order, name)
			asks = append(asks, ask{"answer@" + name, u})
		}
		if len(asks) == 0 {
			return nil, errors.New("customapi: set an address, or devices under Devices")
		}
		// Read every address at the same time, each with its own shorter
		// limit: one dead device neither waits behind another nor takes
		// the widget's own answer with it. The answers keep the order set
		// under Devices, not the alphabet's.
		vals := make([]any, len(asks))
		why := make([]string, len(asks))
		var wg sync.WaitGroup
		for i := range asks {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(ctx, deviceTimeout)
				defer cancel()
				v, err := c.GetJSON(ctx, asks[i].url, hdr)
				if err != nil {
					why[i] = err.Error()
					return
				}
				vals[i] = v
			}(i)
		}
		wg.Wait()
		docs := Docs{}
		failed, n := "", 0
		for i := range asks {
			if why[i] == "" {
				docs[asks[i].key] = vals[i]
				continue
			}
			n++
			docs[asks[i].key] = errDoc(why[i])
			who := "this address"
			if asks[i].key != "answer" {
				who = strings.TrimPrefix(asks[i].key, "answer@")
			}
			failed += who + ": " + why[i] + "; "
		}
		if n == len(asks) {
			// Nobody answered: the card says why instead of a table of
			// "no rows in any answer".
			if len(asks) == 1 {
				return nil, errors.New(why[0])
			}
			return nil, errors.New(strings.TrimSuffix(failed, "; "))
		}
		if len(order) > 0 {
			docs["@devices"] = order
		}
		return docs, nil
	})
	register(&Def{
		Slug: "customapi", Info: true, Name: "Any JSON API", Upstream: up("customapi", "widget.js", "utils.js", "component.jsx"),
		Auth: Auth{Kind: AuthBasic, Optional: true},
		Inputs: []Input{userInput, passInput,
			{Name: "header", Label: "Key header", Type: "text", Help: "A header that carries a key (X-Api-Key); empty = none."},
			{Name: "key", Label: "Key", Type: "password", Secret: true},
			{Name: "sources", Label: "Devices", Type: "rows", MaxRows: 8,
				Columns: []Column{{Name: "name", Label: "Name"}, {Name: "url", Label: "Address"}},
				Help:    "Other devices answering the same way, a name and an address each: every field is read from each of them too — a list rows them all with the device's name, a table gives each device its own column. With devices set, the address above is the first device or can stay empty."}},
		URLHelp: "The whole address of a JSON answer (http://10.0.0.5:8080/api/status). Only GET is ever sent.",
		Adapter: adapter,
		Custom:  true,
		ListLen: 5,
		Guide: Guide{
			Needs: "The address of an app's JSON answer, and its key if it wants one.",
			Steps: []string{"Open the address in a browser first: it must answer JSON.",
				"*Test* reads it; then *Add your own field*: a path into the answer (data.count), a label and a format.",
				"For several devices: list those that answer the same way under *Devices* — a list field rows them all, a table field gives each device a column."},
			ReadOnly: "Rackward sends only GET to that address. A path that looks like it holds a secret (key, token, password…) is refused.",
			Failures: []string{"Not a JSON answer: the address is a web page, not the API.",
				"the path leads to an object: pick one value inside it (data.0.name)."},
		},
	})
}
