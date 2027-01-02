// Widget "homeassistant", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/homeassistant/widget.js, proxy.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine; entities and templates are set in the UI.

package widgets

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// haDefaults are Homepage's blocks when no rows are set. Homepage asks for them with templates, which Home Assistant
// renders for administrators only; counted from the states they work with any user's token.
var haDefaults = []map[string]string{
	{"label": "People home", "count": "person", "is": "home"},
	{"label": "Lights on", "count": "light", "is": "on"},
	{"label": "Switches on", "count": "switch", "is": "on"},
}

// haCount says how many of a kind of entity are in a state: "2 / 3".
func haCount(states any, domain, is string) string {
	n, all := 0, 0
	list, _ := states.([]any)
	for _, x := range list {
		if id, _ := Lookup(x, "entity_id"); strings.HasPrefix(toString(id), domain+".") {
			all++
			if st, _ := Lookup(x, "state"); toString(st) == is {
				n++
			}
		}
	}
	return fmt.Sprintf("%d / %d", n, all)
}

// haRows are the rows set, or Homepage's defaults.
func haRows(c *Conf) []map[string]string {
	if r := Rows(c.In("queries")); len(r) > 0 {
		return r
	}
	return haDefaults
}

var haPlaceholder = regexp.MustCompile(`\{[^{}]*\}`)

// haFormat fills "{state} {attributes.unit_of_measurement}" from an entity.
func haFormat(pattern string, v any) string {
	out := haPlaceholder.ReplaceAllStringFunc(pattern, func(m string) string {
		x, ok := Lookup(v, strings.Trim(m, "{}"))
		if !ok || x == nil {
			return ""
		}
		return toString(x)
	})
	return strings.TrimSpace(out)
}

func init() {
	const rows = 8
	from := []string{"queries"}
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		var out []any
		var states any
		for _, r := range haRows(conf) {
			switch {
			case r["count"] != "":
				if states == nil {
					v, err := c.GetJSON(ctx, "/api/states", nil)
					if err != nil {
						return nil, err
					}
					states = v
				}
				out = append(out, haCount(states, r["count"], r["is"]))
			case r["entity"] != "":
				v, err := c.GetJSON(ctx, "/api/states/"+url.PathEscape(r["entity"]), nil)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", r["entity"], err)
				}
				out = append(out, v)
			case r["template"] != "":
				body, _ := json.Marshal(map[string]string{"template": r["template"]})
				b, _, err := c.Do(ctx, "POST", "/api/template", body, map[string]string{"Accept": "text/plain"}, false)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", defaultStr(r["label"], "template"), err)
				}
				out = append(out, strings.TrimSpace(string(b)))
			default:
				out = append(out, nil)
			}
		}
		return Docs{"queries": out}, nil
	})
	value := func(d Docs, row map[string]string, i int) (any, error) {
		a, _ := d["queries"].([]any)
		if i >= len(a) || a[i] == nil {
			return nil, errorText("set an entity or a template")
		}
		if s, ok := a[i].(string); ok { // a template's text
			return Labeled{Label: defaultStr(row["label"], fmt.Sprintf("Template %d", i+1)), Format: FText, Value: s}, nil
		}
		label := row["label"]
		if label == "" {
			label = haFormat("{attributes.friendly_name}", a[i])
		}
		return Labeled{Label: defaultStr(label, row["entity"]), Format: FText,
			Value: haFormat(defaultStr(row["value"], "{state} {attributes.unit_of_measurement}"), a[i])}, nil
	}
	fields := rowFields("e", "Entity", rows, rows, from, value, "queries")
	for i := range fields {
		i := i
		inner := fields[i].Value
		fields[i].Value = func(d Docs, c *Conf) (any, error) {
			if i >= len(haRows(c)) {
				return nil, errAbsent
			}
			if len(Rows(c.In("queries"))) == 0 { // Homepage's defaults
				return value(d, haDefaults[i], i)
			}
			return inner(d, c)
		}
	}
	register(&Def{
		Slug: "homeassistant", Name: "Home Assistant", Apps: []string{"home-assistant"},
		Upstream: up("homeassistant", "widget.js", "proxy.js", "component.jsx"),
		Auth:     Auth{Kind: AuthBearer},
		Inputs: []Input{keyInput("Long-lived access token", "Your profile → Security → Long-lived access tokens."),
			{Name: "queries", Label: "Blocks", Type: "rows", MaxRows: rows,
				Help: "Each block shows an entity's state or a template. Empty: people home, lights on, switches on.",
				Columns: []Column{{Name: "label", Label: "Label", Help: "empty = the entity's name"},
					{Name: "entity", Label: "Entity", Help: "like sensor.outside_temperature"},
					{Name: "value", Label: "Value", Help: "for an entity: {state} {attributes.unit_of_measurement}"},
					{Name: "template", Label: "Template", Help: "or a Jinja template, like {{ states('sensor.power') }} W"}}}},
		Adapter:    adapter,
		AllowWrite: []string{"POST /api/template"},
		Version:    versionAt("/api/config"),
		Fields:     fields,
		Guide: Guide{
			Needs: "Home Assistant's address (port 8123) and a long-lived access token.",
			Steps: []string{"Best: make a non-admin user (rackward) in Settings → People, sign in as it, and in its profile → Security create a long-lived access token.",
				"Set the blocks: an entity (its state and unit), or a template."},
			ReadOnly: "Rackward reads entity states with GET /api/states, its version with GET /api/config, and renders templates with POST /api/template, the one POST it allows. It never calls /api/services, so nothing is switched or changed; templates can only read.",
			Failures: []string{"HTTP 401: the token was deleted or belongs to another instance.",
				"HTTP 401 on a template only: Home Assistant renders templates for administrators only. Use an entity instead, or an administrator's token.",
				"HTTP 404 on an entity: its ID is wrong (Settings → Entities shows it).",
				"HTTP 400 on a template: the template has an error; try it in Developer tools → Template."},
		},
	})
}
