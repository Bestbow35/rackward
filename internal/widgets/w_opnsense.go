// Widget "opnsense", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/opnsense/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine.

package widgets

import (
	"errors"
	"regexp"
	"strconv"
)

var (
	opnIdle = regexp.MustCompile(` ([0-9.]+)% idle`)
	opnMem  = regexp.MustCompile(`Mem: (.+) Active,`)
)

func init() {
	header := func(d Docs, i int) (string, error) {
		s, _ := get(d, "activity", "headers."+strconv.Itoa(i)).(string)
		if s == "" {
			return "", errors.New("no activity header")
		}
		return s, nil
	}
	wan := func(key string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			name := c.In("wan")
			if name == "" {
				name = "wan"
			}
			m, ok := get(d, "interface", "interfaces").(map[string]any)
			if !ok {
				return nil, errors.New("no interfaces in the answer")
			}
			w, ok := m[name].(map[string]any)
			if !ok {
				return nil, errors.New("no interface " + name)
			}
			f, _ := num(w[key])
			return f, nil
		}
	}
	register(&Def{
		Slug: "opnsense", Name: "OPNsense", Apps: []string{"opnsense"}, Upstream: up("opnsense"),
		Auth: Auth{Kind: AuthBasic},
		Inputs: []Input{
			{Name: "username", Label: "API key", Type: "password", Secret: true, Required: true},
			{Name: "password", Label: "API secret", Type: "password", Secret: true, Required: true},
			{Name: "wan", Label: "WAN interface", Type: "text", Default: "wan", Help: "The interface's internal name (wan, opt1)."},
		},
		Endpoints: []Endpoint{
			{Name: "activity", Path: "/api/diagnostics/activity/getActivity"},
			{Name: "interface", Path: "/api/diagnostics/traffic/interface"},
		},
		Fields: []Field{
			{Key: "cpu", Label: "CPU", Format: FPercent, Default: true, From: []string{"activity"},
				Value: func(d Docs, _ *Conf) (any, error) {
					h, err := header(d, 2)
					if err != nil {
						return nil, err
					}
					m := opnIdle.FindStringSubmatch(h)
					if m == nil {
						return nil, errors.New("CPU line not understood")
					}
					idle, _ := strconv.ParseFloat(m[1], 64)
					return 100 - idle, nil
				}},
			{Key: "memory", Label: "Memory", Format: FText, Default: true, From: []string{"activity"},
				Value: func(d Docs, _ *Conf) (any, error) {
					h, err := header(d, 3)
					if err != nil {
						return nil, err
					}
					m := opnMem.FindStringSubmatch(h)
					if m == nil {
						return nil, errors.New("memory line not understood")
					}
					return m[1], nil
				}},
			{Key: "wanUpload", Label: "WAN up", Format: FBytes, Default: true, From: []string{"interface"}, Value: wan("bytes transmitted")},
			{Key: "wanDownload", Label: "WAN down", Format: FBytes, Default: true, From: []string{"interface"}, Value: wan("bytes received")},
		},
		Borrow: []Borrow{{From: "source", Kind: "opnsense", Inputs: map[string]string{"username": "api_key", "password": "api_secret"}}},
		Guide: Guide{
			Needs: "OPNsense's address and an API key and secret. If OPNsense is a source already, pick *Use the OPNsense source*.",
			Steps: []string{"System → Access → Groups → Add: rackward-read with only the privileges *Diagnostics: Activity* and " +
				"*Status: Traffic Graph* (plus the source's own, if it borrows that user).",
				"System → Access → Users → Add: rackward in that group; then its API keys → +: download the key file."},
			ReadOnly: "The group's privileges are reads. Rackward sends only GET.",
			Failures: []string{"HTTP 401: wrong key or secret. HTTP 403: the group lacks Diagnostics: Activity or Status: Traffic Graph.",
				"no interface wan: type the WAN's internal name (Interfaces → Assignments shows it)."},
		},
	})
}
