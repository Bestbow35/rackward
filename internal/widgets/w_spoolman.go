// Widget "spoolman", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/spoolman/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine (the spools as a list with what's left).

package widgets

import "strings"

func init() {
	from := []string{"spools"}
	register(&Def{
		Slug: "spoolman", Name: "Spoolman", Apps: []string{"spoolman"}, Upstream: up("spoolman"), ListLen: 4,
		Inputs:    []Input{{Name: "spoolIds", Label: "Spool IDs", Type: "text", Help: "Optional: only these spools, like 1, 4, 7."}},
		Endpoints: []Endpoint{{Name: "spools", Path: "/api/v1/spool"}},
		Fields: []Field{
			{Key: "spools", Label: "Spools", Format: FList, Default: true, From: from, Value: func(d Docs, c *Conf) (any, error) {
				a, err := list(d, "spools", "")
				if err != nil {
					return nil, err
				}
				want := map[string]bool{}
				for _, id := range strings.Split(c.In("spoolIds"), ",") {
					if id = strings.TrimSpace(id); id != "" {
						want[id] = true
					}
				}
				items := []Item{}
				for _, s := range objs(a) {
					if len(want) > 0 && !want[toString(s["id"])] {
						continue
					}
					left, _ := num(s["remaining_weight"])
					all, _ := num(s["initial_weight"])
					p := pct(left, all)
					name := toString(get(Docs{"s": s}, "s", "filament.name"))
					items = append(items, Item{Title: name, Sub: fmtNum(left) + " g left", Progress: &p})
				}
				return items, nil
			}},
			{Key: "count", Label: "Spools", Format: FNumber, From: from, Value: lenOf("spools", "")},
		},
		Guide: Guide{
			Needs:    "Spoolman's address (port 7912). Its API needs no key.",
			Steps:    []string{"Nothing to set up. To show only some spools, list their IDs."},
			ReadOnly: "Rackward sends only GET /api/v1/spool; it never uses up filament or edits a spool.",
			Failures: []string{"An empty list: the IDs set don't exist.", "Not a JSON answer: the address isn't Spoolman."},
		},
	})
}
