package collector

import (
	"net/netip"
	"strings"
	"unicode"

	"github.com/Bestbow35/rackward/internal/model"
)

// Seen is a host a router or mesh sees on one of its networks: an ARP entry,
// or a client that is connected to it.
type Seen struct {
	MAC      string
	IP       string
	Hostname string
	// Connected: it is on the network for certain, so it counts without an
	// address too. An ARP entry without one says nothing.
	Connected bool
}

// AddClients adds the hosts a router sees as observed "client:<mac>" records
// (like a controller's client list), in the order they came: they merge into
// known devices and guests by MAC, unknown ones are clients. The router's own
// MACs (own) are left out. names are MAC → the name of its DHCP lease, which
// wins over the host's own.
func (s *Snapshot) AddClients(own map[string]bool, names map[string]string, seen []Seen) {
	byMAC := map[string]*model.Device{}
	var order []string
	for _, n := range seen {
		mac := model.MustMAC(n.MAC)
		ip, err := netip.ParseAddr(n.IP)
		known := err == nil && !ip.IsUnspecified()
		if mac == "" || own[mac] || !known && !n.Connected || mac == "ff:ff:ff:ff:ff:ff" || mac == "00:00:00:00:00:00" {
			continue
		}
		d := byMAC[mac]
		if d == nil {
			d = &model.Device{Key: "client:" + mac, Kind: model.KindClient, Status: model.StatusUp,
				Observed: true, Source: s.Kind}
			byMAC[mac] = d
			order = append(order, mac)
			s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: d.Key, MAC: mac,
				Kind: model.IfEthernet, OperUp: true, Source: s.Kind})
		}
		if h := HostName(n.Hostname); d.Hostname == "" && h != "" {
			d.Hostname = h
		}
		if !known {
			continue // connected, its address isn't known
		}
		ipS := ip.Unmap().String()
		if d.MgmtIP == "" {
			d.MgmtIP = ipS
		}
		s.Addresses = append(s.Addresses, model.Address{DeviceKey: d.Key, IP: ipS, Source: s.Kind})
	}
	for _, mac := range order {
		d := byMAC[mac]
		if h := HostName(names[mac]); h != "" {
			d.Hostname = h
		}
		d.Name, d.NameRank = d.Hostname, model.NameLease // announced (DHCP, the router's host hints)
		s.Devices = append(s.Devices, *d)
	}
}

// HostName is a hostname as people would use it, or "" ("*", "?", "-" are no name).
// Some devices announce bytes of their memory after their name: it ends at the
// first control character, and unreadable characters at the end go too. One in
// the middle stays visible: it stands for a letter in another encoding.
func HostName(s string) string {
	s = strings.ToValidUTF8(strings.TrimSpace(s), "\uFFFD")
	if i := strings.IndexFunc(s, unicode.IsControl); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(strings.TrimRight(s, "\uFFFD"))
	switch s {
	case "", "*", "?", "-", "unknown":
		return ""
	}
	return s
}
