// Widget "netbox" (decision 0155): Rackward's own. Homepage v2.9.1 has none.

package widgets

import (
	"strings"
)

func init() {
	total := func(key, label string, def bool) Field {
		return Field{Key: key, Label: label, Format: FNumber, Default: def, From: []string{key}, Path: "count"}
	}
	register(&Def{
		Slug: "netbox", Name: "NetBox", Own: true, Apps: []string{"netbox"}, Upstream: "Rackward",
		Auth:   Auth{Kind: AuthHeader, Name: "Authorization"},
		Inputs: []Input{keyInput("API token", "Your profile → API Tokens, without Write enabled.")},
		Adapter: gets(map[string]func(*Conf) string{
			"devices": fixed("/api/dcim/devices/?limit=1"), "racks": fixed("/api/dcim/racks/?limit=1"), "addresses": fixed("/api/ipam/ip-addresses/?limit=1"),
			"prefixes": fixed("/api/ipam/prefixes/?limit=1"), "vms": fixed("/api/virtualization/virtual-machines/?limit=1"), "sites": fixed("/api/dcim/sites/?limit=1"),
		}, func(c *Conf) map[string]string {
			if k := c.In("key"); strings.HasPrefix(k, "nbt_") { // the tokens NetBox 4.5 makes
				return map[string]string{"Authorization": "Bearer " + k}
			}
			return map[string]string{"Authorization": "Token " + c.In("key")}
		}),
		Fields: []Field{total("devices", "Devices", true), total("racks", "Racks", true), total("addresses", "IP addresses", true),
			total("prefixes", "Prefixes", false), total("vms", "Virtual machines", false), total("sites", "Sites", false)},
		Guide: simpleGuide("NetBox", "NetBox's address and an API token that can't write.",
			[]string{"In NetBox open your profile → API Tokens → Add a token and turn Write enabled off.",
				"A token of a user with only view permissions is safest. A new kind of token (nbt_…) is pasted whole, with the part after the dot."},
			"HTTP 403 for one figure: the token's user may not view that kind of object."),
	})
}
