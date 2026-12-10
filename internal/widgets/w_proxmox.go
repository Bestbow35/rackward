// Widget "proxmox", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/proxmox/widget.js and component.jsx. Homepage is licensed under
// the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine; with the Proxmox source borrowed, guests come from what
// Rackward holds (no call).

package widgets

func init() {
	from := []string{"cluster/resources"}
	guests := func(kind string) func(Docs, *Conf) (any, error) {
		return func(d Docs, c *Conf) (any, error) {
			a, err := list(d, "cluster/resources", "data")
			if err != nil {
				return nil, err
			}
			run, all := 0, 0
			for _, m := range objs(a) {
				tpl, _ := num(m["template"])
				if str(m, "type") != kind || tpl != 0 || (c.In("node") != "" && str(m, "node") != c.In("node")) {
					continue
				}
				all++
				if str(m, "status") == "running" {
					run++
				}
			}
			return itoa(run) + " / " + itoa(all), nil
		}
	}
	nodes := func(d Docs, c *Conf) ([]map[string]any, error) {
		a, err := list(d, "cluster/resources", "data")
		if err != nil {
			return nil, err
		}
		var out []map[string]any
		for _, m := range objs(a) {
			if str(m, "type") == "node" && str(m, "status") == "online" && (c.In("node") == "" || str(m, "node") == c.In("node")) {
				out = append(out, m)
			}
		}
		return out, nil
	}
	register(&Def{
		Slug: "proxmox", Name: "Proxmox VE", Apps: []string{"proxmox"}, Upstream: up("proxmox"),
		Auth: Auth{Kind: AuthHeader, Name: "Authorization", Prefix: "PVEAPIToken=", Join: []string{"token_id", "=", "token_secret"}},
		Inputs: []Input{
			{Name: "token_id", Label: "Token ID", Type: "text", Required: true, Default: "rackward@pve!rackward"},
			{Name: "token_secret", Label: "Token secret", Type: "password", Secret: true, Required: true},
			{Name: "node", Label: "Node", Type: "text", Help: "Only this node; empty = the whole cluster."},
		},
		Endpoints: []Endpoint{{Name: "cluster/resources", Path: "/api2/json/cluster/resources"}},
		Fields: []Field{
			{Key: "vms", Label: "VMs", Format: FText, Default: true, From: from, Value: guests("qemu"),
				StoreFrom: []string{DocGuests}, StoreValue: guestsRunning("vm")},
			{Key: "lxc", Label: "LXC", Format: FText, Default: true, From: from, Value: guests("lxc"),
				StoreFrom: []string{DocGuests}, StoreValue: guestsRunning("lxc")},
			{Key: "cpu", Label: "CPU", Format: FPercent, Default: true, From: from,
				Value: func(d Docs, c *Conf) (any, error) {
					ns, err := nodes(d, c)
					if err != nil {
						return nil, err
					}
					var used, max float64
					for _, n := range ns {
						cpu, _ := num(n["cpu"])
						mc, _ := num(n["maxcpu"])
						used, max = used+cpu*mc, max+mc
					}
					if max == 0 {
						return nil, nil
					}
					return pct(used, max), nil
				}},
			{Key: "mem", Label: "Memory", Format: FPercent, Default: true, From: from,
				Value: func(d Docs, c *Conf) (any, error) {
					ns, err := nodes(d, c)
					if err != nil {
						return nil, err
					}
					var used, max float64
					for _, n := range ns {
						m, _ := num(n["mem"])
						mm, _ := num(n["maxmem"])
						used, max = used+m, max+mm
					}
					if max == 0 {
						return nil, nil
					}
					return pct(used, max), nil
				}},
		},
		Borrow: []Borrow{{From: "source", Kind: "proxmox", Store: true,
			Inputs: map[string]string{"token_id": "token_id", "token_secret": "token_secret"}}},
		Guide: Guide{
			Needs: "Proxmox's address (port 8006) and an API token. If Proxmox is a source already, pick *Use the Proxmox source*: " +
				"guests then come from what Rackward holds, and CPU and memory take one read.",
			Steps: []string{"Datacenter → Permissions → Users: add rackward@pve.",
				"Datacenter → Permissions → Add → User Permission: path /, role PVEAuditor, user rackward@pve.",
				"Datacenter → Permissions → API Tokens → Add: user rackward@pve, token ID rackward, Privilege Separation off. Copy the secret."},
			ReadOnly: "PVEAuditor can only read. Rackward sends only GET.",
			Failures: []string{"HTTP 401: the token ID must be user@realm!name; the secret is shown once.",
				"CPU and memory are empty: the token lacks Sys.Audit on /nodes (PVEAuditor on / has it)."},
		},
	})
}
