// Widget "mikrotik", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/mikrotik/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine (the uptime read as a duration).

package widgets

func init() {
	sys := []string{"system"}
	register(&Def{
		Slug: "mikrotik", Name: "MikroTik RouterOS", Apps: []string{"routeros"}, Upstream: up("mikrotik"),
		Auth:   Auth{Kind: AuthBasic},
		Inputs: []Input{required(userInput), required(passInput)},
		Endpoints: []Endpoint{
			{Name: "system", Path: "/rest/system/resource"},
			{Name: "leases", Path: "/rest/ip/dhcp-server/lease?.proplist=address"},
		},
		Fields: []Field{
			{Key: "uptime", Label: "Uptime", Format: FDuration, Default: true, From: sys,
				Value: func(d Docs, _ *Conf) (any, error) {
					s, _ := get(d, "system", "uptime").(string)
					return rosDuration(s)
				}},
			{Key: "cpuLoad", Label: "CPU", Format: FPercent, Default: true, From: sys, Value: pathNum("system", "cpu-load")},
			{Key: "memoryUsed", Label: "Memory", Format: FPercent, Default: true, From: sys,
				Value: func(d Docs, _ *Conf) (any, error) {
					free, err := getNum(d, "system", "free-memory")
					if err != nil {
						return nil, err
					}
					total, err := getNum(d, "system", "total-memory")
					if err != nil {
						return nil, err
					}
					return 100 - pct(free, total), nil
				}},
			{Key: "numberOfLeases", Label: "Leases", Format: FNumber, Default: true, From: []string{"leases"}, Value: lenOf("leases", "")},
		},
		Borrow: []Borrow{{From: "source", Kind: "mikrotik", Inputs: map[string]string{"username": "username", "password": "password"}}},
		Guide: Guide{
			Needs: "RouterOS 7's address (its REST API, over www-ssl or www) and a read-only user. If the router is a source " +
				"already, pick *Use the MikroTik RouterOS source*.",
			Steps: []string{"`/user group add name=rackward-read policy=read,api,rest-api,!write,!policy,!sensitive`",
				"`/user add name=rackward group=rackward-read password=…`",
				"`/ip service enable www-ssl` (or www on a trusted network)."},
			ReadOnly: "The group has read but not write or policy. Rackward sends only GET.",
			Failures: []string{"HTTP 401: wrong username or password, or the group lacks rest-api.",
				"Connection refused: the www-ssl (or www) service is off or limited to other addresses."},
		},
	})
}
