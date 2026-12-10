// Widget "nextcloud", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/nextcloud/widget.js and component.jsx. Homepage is licensed under the GNU GPL v3.0; this is a
// changed version: rewritten in Go for Rackward's server-side engine.

package widgets

func init() {
	from := []string{"info"}
	sys := "ocs.data.nextcloud.system."
	register(&Def{
		Slug: "nextcloud", Name: "Nextcloud", Apps: []string{"nextcloud"}, Upstream: up("nextcloud"),
		Inputs: []Input{optKey("Serverinfo token", "Administration settings → System → the token at the bottom (NC-Token). Or a user below."),
			userInput, passInput},
		Adapter: gets(map[string]func(*Conf) string{"info": fixed("/ocs/v2.php/apps/serverinfo/api/v1/info?format=json")},
			func(c *Conf) map[string]string {
				h := keyOrBasic("NC-Token", "")(c)
				if h == nil {
					h = map[string]string{}
				}
				h["OCS-APIRequest"] = "true"
				return h
			}),
		Fields: []Field{
			{Key: "cpuload", Label: "CPU load", Format: FNumber, From: from, Path: sys + "cpuload.0"},
			{Key: "memoryusage", Label: "Memory", Format: FPercent, From: from, Value: func(d Docs, _ *Conf) (any, error) {
				total, err := getNum(d, "info", sys+"mem_total")
				if err != nil {
					return nil, err
				}
				free, err := getNum(d, "info", sys+"mem_free")
				if err != nil {
					return nil, err
				}
				return pct(total-free, total), nil
			}},
			{Key: "freespace", Label: "Free", Format: FBytes, Default: true, From: from, Path: sys + "freespace"},
			{Key: "activeusers", Label: "Active users", Format: FNumber, Default: true, From: from, Path: "ocs.data.activeUsers.last24hours"},
			{Key: "numfiles", Label: "Files", Format: FNumber, Default: true, From: from, Path: "ocs.data.nextcloud.storage.num_files"},
			{Key: "numshares", Label: "Shares", Format: FNumber, Default: true, From: from, Path: "ocs.data.nextcloud.shares.num_shares"},
		},
		Guide: Guide{
			Needs: "Nextcloud's address with the Serverinfo app, and its token (or an admin's user name and app password).",
			Steps: []string{"As an admin open Administration settings → System; at the bottom copy the token for the serverinfo API.",
				"Or set one: occ config:app:set serverinfo token --value <a long random token>.",
				"Without a token: an admin's user name and an app password (Personal settings → Security)."},
			ReadOnly: "The serverinfo token only reads the system report; Rackward sends only GET requests.",
			Failures: []string{"HTTP 401: wrong token, or the user isn't an admin.",
				"HTTP 404: the Serverinfo app is off.",
				"CPU load is the 1-minute load average, as Nextcloud reports it."},
		},
	})
}
