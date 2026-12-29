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
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		hdr := map[string]string{}
		if name := strings.TrimSpace(conf.In("header")); name != "" && conf.In("key") != "" {
			hdr[name] = conf.In("key")
		}
		docs := Docs{}
		if strings.TrimSpace(conf.URL) != "" {
			v, err := c.GetJSON(ctx, "", hdr)
			if err != nil {
				return nil, err
			}
			docs["answer"] = v
		}
		// Sources: other devices that answer the same way. One device that
		// isn't answering carries its error as the doc, so its fields show
		// that device's failure while the others keep their values.
		for _, row := range Rows(conf.In("sources")) {
			name, u := strings.TrimSpace(row["name"]), strings.TrimSpace(row["url"])
			if name == "" || u == "" {
				continue
			}
			v, err := c.GetJSON(ctx, u, hdr)
			if err != nil {
				docs["answer@"+name] = errDoc(err.Error())
				continue
			}
			docs["answer@"+name] = v
		}
		if len(docs) == 0 {
			return nil, errors.New("customapi: set an address, or devices under Devices")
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
		Guide: Guide{
			Needs: "The address of an app's JSON answer, and its key if it wants one.",
			Steps: []string{"Open the address in a browser first: it must answer JSON.",
				"*Test* reads it; then *Add your own field*: a path into the answer (data.count), a label and a format.",
				"For a fleet: list same-shaped devices under *Devices* — a list field rows them all, a table field gives each device a column."},
			ReadOnly: "Rackward sends only GET to that address. A path that looks like it holds a secret (key, token, password…) is refused.",
			Failures: []string{"Not a JSON answer: the address is a web page, not the API.",
				"the path leads to an object: pick one value inside it (data.0.name)."},
		},
	})
}
