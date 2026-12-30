package mikrotik

import (
	"net/netip"
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// The hosts in the ARP table (decision 0161), by the rules the other routers follow (collector.AddClients).

// lease is what is read of an /ip/dhcp-server/lease row, one of the configuration's menus.
type lease struct {
	MAC      string `json:"mac-address"`
	Active   string `json:"active-mac-address"`
	HostName string `json:"host-name"`
	Disabled string `json:"disabled"`
}

// route is what is read of an /ip/route row.
type route struct {
	Dst       string `json:"dst-address"`
	Gateway   string `json:"gateway"`      // "10.0.0.1", "10.0.0.1%ether1" or "pppoe-out1"
	Immediate string `json:"immediate-gw"` // "10.0.0.1%ether1"
	Active    string `json:"active"`
	Disabled  string `json:"disabled"`
}

type listMember struct {
	List      string `json:"list"`
	Interface string `json:"interface"`
	Disabled  string `json:"disabled"`
}

type vlanIface struct {
	Name      string `json:"name"`
	Interface string `json:"interface"`
}

// parseClients adds the hosts in the ARP table as clients. Left out: what is on the internet's side, the router's own MACs, and entries
// that don't say a host is there now. RouterOS 7 keeps an entry long after its host left, so one it hasn't just confirmed counts only
// when the MAC table, which forgets after minutes, still has it.
// wifi are the clients the registration table has (decision 0195): connected for certain, they count without an ARP entry.
func parseClients(snap *collector.Snapshot, raw collector.Raw, ifs []Iface, bports []BridgePort, hosts []BridgeHost, addrs []Address, router bool,
	wifi []collector.Seen) error {
	arp, ok, err := decode[[]ARP](raw, "ip/arp.json", false)
	if err != nil || !ok && len(wifi) == 0 {
		return err
	}
	leases, _, err := decode[[]lease](raw, "ip/dhcp-server/lease.json", false)
	if err != nil {
		return err
	}
	vlans, _, err := decode[[]vlanIface](raw, "interface/vlan.json", false)
	if err != nil {
		return err
	}
	wan, err := wanInterfaces(raw, ifs, addrs, router)
	if err != nil {
		return err
	}

	own, bridge := map[string]bool{}, map[string]bool{}
	for _, i := range ifs {
		own[model.MustMAC(i.MAC)] = true
		bridge[i.Name] = i.Type == "bridge"
	}
	for _, v := range vlans { // a bridge's VLAN is seen by the same MAC table
		bridge[v.Name] = bridge[v.Interface]
	}
	learned := map[string]bool{} // MACs the bridges see now
	for _, h := range hosts {
		switch m := model.MustMAC(h.MAC); {
		case h.Local == "true":
			own[m] = true
		case h.Disabled != "true" && h.Invalid != "true" && m != "":
			learned[m] = true
		}
	}
	// A port of a bridge isn't where addresses are, but a host known on one is there.
	for _, p := range bports {
		if p.Disabled != "true" {
			bridge[p.Interface] = true
		}
	}

	names := map[string]string{}
	for _, l := range leases {
		if l.Disabled == "true" || l.HostName == "" {
			continue
		}
		for _, m := range []string{l.MAC, l.Active} {
			if m = model.MustMAC(m); m != "" {
				names[m] = l.HostName
			}
		}
	}

	var seen []collector.Seen
	for _, a := range arp {
		if a.MAC == "" || a.Disabled == "true" || a.Invalid == "true" || a.Published == "true" || a.Complete == "false" ||
			a.Status == "failed" || a.Status == "incomplete" || wan[a.Interface] {
			continue
		}
		if a.Status != "reachable" && !learned[model.MustMAC(a.MAC)] {
			// Not confirmed. No MAC table can tell on an interface outside the bridges, or when the switch chip keeps the table to itself:
			// what the router learned itself counts then, what someone typed in doesn't.
			if bridge[a.Interface] && len(learned) > 0 || a.Dynamic == "false" && a.DHCP != "true" {
				continue
			}
		}
		seen = append(seen, collector.Seen{MAC: a.MAC, IP: a.Address})
	}
	snap.AddClients(own, names, append(seen, wifi...))
	return nil
}

// wanInterfaces are the interfaces to the internet: the members of the interface list WAN (RouterOS's default configuration makes it).
// Without one, a router's default route tells, unless it leads over a bridge or over its only network: that is a device in someone
// else's network, and the hosts there are neighbours.
func wanInterfaces(raw collector.Raw, ifs []Iface, addrs []Address, router bool) (map[string]bool, error) {
	out := map[string]bool{}
	members, _, err := decode[[]listMember](raw, "interface/list/member.json", false)
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		if strings.EqualFold(m.List, "WAN") && m.Disabled != "true" {
			out[m.Interface] = true
		}
	}
	if len(out) > 0 || !router {
		return out, nil
	}
	routes, _, err := decode[[]route](raw, "ip/route.json", false)
	if err != nil {
		return nil, err
	}
	bridge, named := map[string]bool{}, map[string]bool{}
	for _, i := range ifs {
		bridge[i.Name], named[i.Name] = i.Type == "bridge", true
	}
	on := map[string]bool{} // interfaces with an address
	for _, a := range addrs {
		if a.Disabled != "true" && a.Invalid != "true" {
			on[a.Interface] = true
		}
	}
	for _, r := range routes {
		if r.Dst != "0.0.0.0/0" || r.Disabled == "true" || r.Active == "false" {
			continue
		}
		for _, gw := range strings.Split(r.Immediate+","+r.Gateway, ",") {
			ip, i, _ := strings.Cut(strings.TrimSpace(gw), "%")
			if i == "" && named[ip] {
				i = ip
			}
			if i == "" {
				i = towards(ip, addrs)
			}
			if i != "" && !bridge[i] && (len(on) > 1 || len(on) == 1 && !on[i]) {
				out[i] = true
			}
		}
	}
	return out, nil
}

// towards is the interface whose network has this address.
func towards(ip string, addrs []Address) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	for _, x := range addrs {
		if p, err := netip.ParsePrefix(x.Address); err == nil && x.Disabled != "true" && x.Invalid != "true" && p.Contains(a) {
			return x.Interface
		}
	}
	return ""
}
