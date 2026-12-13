// Widget "lubelogger", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/lubelogger/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

import "context"

func init() {
	vehicles := func(d Docs, c *Conf) ([]map[string]any, error) {
		a, err := list(d, "info", "")
		if err != nil {
			return nil, err
		}
		all := objs(a)
		id := c.In("vehicle_id")
		if id == "" {
			return all, nil
		}
		var out []map[string]any
		for _, v := range all {
			if toString(get(Docs{"v": v}, "v", "vehicleData.id")) == id {
				out = append(out, v)
			}
		}
		if len(out) == 0 {
			return nil, errorText("vehicle " + id + " not found")
		}
		return out, nil
	}
	sum := func(keys ...string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			vs, err := vehicles(d, c)
			if err != nil {
				return nil, err
			}
			var n float64
			for _, v := range vs {
				for _, k := range keys {
					f, _ := num(v[k])
					n += f
				}
			}
			return n, nil
		}
	}
	one := func(f func(v map[string]any) any) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			if c.In("vehicle_id") == "" {
				return nil, errAbsent
			}
			vs, err := vehicles(d, c)
			if err != nil {
				return nil, err
			}
			return f(vs[0]), nil
		}
	}
	from := []string{"info"}
	register(&Def{
		Slug: "lubelogger", Name: "LubeLogger", Apps: []string{"lubelogger"}, Upstream: up("lubelogger"),
		Auth: Auth{Kind: AuthBasic},
		Inputs: []Input{userInput, passInput,
			{Name: "vehicle_id", Label: "Vehicle ID", Type: "text", Help: "Optional: show one vehicle (its number in the vehicle's address)."}},
		Adapter: AdapterFunc(func(ctx context.Context, c *Client, _ *Conf, _ []string) (Docs, error) {
			v, err := c.GetJSON(ctx, "/api/vehicle/info", nil)
			return Docs{"info": v}, err
		}),
		Fields: []Field{
			{Key: "vehicles", Label: "Vehicles", Format: FNumber, Default: true, From: from, Value: func(d Docs, c *Conf) (any, error) {
				vs, err := vehicles(d, c)
				return float64(len(vs)), err
			}},
			{Key: "serviceRecords", Label: "Service records", Format: FNumber, Default: true, From: from, Value: sum("serviceRecordCount")},
			{Key: "reminders", Label: "Reminders", Format: FNumber, Default: true, From: from,
				Value: sum("veryUrgentReminderCount", "urgentReminderCount", "notUrgentReminderCount")},
			{Key: "vehicle", Label: "Vehicle", Format: FText, Optional: true, From: from, Value: one(func(v map[string]any) any {
				d := Docs{"v": v}
				return toString(get(d, "v", "vehicleData.year")) + " " + toString(get(d, "v", "vehicleData.model"))
			})},
			{Key: "nextReminder", Label: "Next reminder", Format: FDate, Optional: true, From: from, Value: one(func(v map[string]any) any {
				return get(Docs{"v": v}, "v", "nextReminder.dueDate")
			})},
		},
		Guide: Guide{
			Needs: "LubeLogger's address, and a user name and password if it asks for a login.",
			Steps: []string{"Use a LubeLogger user that can see the vehicles (a viewer is enough).",
				"Leave them empty if LubeLogger runs without authentication."},
			ReadOnly: "Rackward sends only GET /api/vehicle/info.",
			Failures: []string{"HTTP 401: wrong user name or password.", "Vehicle not found: check the vehicle ID."},
		},
	})
}
