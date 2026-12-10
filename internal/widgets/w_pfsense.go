// Widget "pfsense", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/pfsense/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine.

package widgets

import (
	"context"
	"errors"
)

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
		v1 := conf.In("version") == "1"
		paths := map[string]string{"system": "/api/v2/status/system", "interface": "/api/v2/status/interfaces?limit=0&offset=0"}
		hdr := map[string]string{"X-API-Key": conf.In("key")}
		if v1 {
			paths = map[string]string{"system": "/api/v1/status/system", "interface": "/api/v1/status/interface"}
			hdr = map[string]string{"Authorization": conf.In("username") + " " + conf.In("key")}
		}
		docs := Docs{}
		for _, n := range need {
			v, err := c.GetJSON(ctx, paths[n], hdr)
			if err != nil {
				return nil, err
			}
			docs[n] = v
		}
		return docs, nil
	})
	sys := []string{"system"}
	scaled := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			f, err := getNum(d, "system", "data."+key)
			if c.In("version") == "1" {
				f *= 100
			}
			return f, err
		}
	}
	wan := func(d Docs, c *Conf) (map[string]any, error) {
		a, err := list(d, "interface", "data")
		if err != nil {
			return nil, err
		}
		for _, m := range objs(a) {
			if str(m, "hwif") == c.In("wan") {
				return m, nil
			}
		}
		return nil, errors.New("no interface " + c.In("wan"))
	}
	register(&Def{
		Slug: "pfsense", Name: "pfSense", Apps: []string{"pfsense"}, Upstream: up("pfsense"),
		Auth: Auth{Kind: AuthSession},
		Inputs: []Input{keyInput("API key", "System → REST API → Keys (v2); the client token for v1."),
			{Name: "wan", Label: "WAN interface", Type: "text", Required: true, Default: "igb0", Help: "The WAN's hardware name (igb0, vtnet0)."},
			{Name: "version", Label: "REST API package", Type: "select", Options: []string{"2", "1"}, Default: "2"},
			{Name: "username", Label: "Client ID (v1 only)", Type: "text"}},
		Adapter: adapter,
		Fields: []Field{
			{Key: "load", Label: "Load", Format: FNumber, Default: true, From: sys,
				Value: func(d Docs, c *Conf) (any, error) {
					if c.In("version") == "1" {
						return getNum(d, "system", "data.load_avg.0")
					}
					return getNum(d, "system", "data.cpu_load_avg.0")
				}},
			{Key: "memory", Label: "Memory", Format: FPercent, Default: true, From: sys, Value: scaled("mem_usage")},
			{Key: "temp", Label: "Temp °C", Format: FNumber, Default: true, From: sys, Value: pathNum("system", "data.temp_c")},
			{Key: "wanStatus", Label: "WAN", Format: FText, Default: true, From: []string{"interface"},
				Value: func(d Docs, c *Conf) (any, error) {
					w, err := wan(d, c)
					if err != nil {
						return nil, err
					}
					return upDown(str(w, "status") == "up"), nil
				}},
			{Key: "wanIP", Label: "WAN IP", Format: FText, From: []string{"interface"},
				Value: func(d Docs, c *Conf) (any, error) {
					w, err := wan(d, c)
					if err != nil {
						return nil, err
					}
					return str(w, "ipaddr"), nil
				}},
			{Key: "disk", Label: "Disk", Format: FPercent, From: sys, Value: scaled("disk_usage")},
		},
		Borrow: []Borrow{{From: "source", Kind: "pfsense", Inputs: map[string]string{"key": "api_key"}}},
		Guide: Guide{
			Needs: "pfSense with the REST API package, and a key of a read-only user. If pfSense is a source already, pick " +
				"*Use the pfSense source*.",
			Steps: []string{"System → User Manager → Groups: rackward-read with *WebCfg - System: REST API* read privileges only.",
				"System → REST API → Keys → Add for a user in that group; copy the key.",
				"Type the WAN's hardware name (Interfaces → Assignments)."},
			ReadOnly: "The user's privileges are reads. Rackward sends only GET.",
			Failures: []string{"HTTP 401 or 403: wrong key, or the user lacks the REST API read privilege.",
				"no interface igb0: type the WAN's hardware name, not its description."},
		},
	})
}
