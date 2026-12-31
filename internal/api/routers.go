package api

import (
	"context"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Router kinds as people name them.
var routerLabels = map[string]string{"unifi": "UniFi", "omada": "Omada", "openwrt": "OpenWrt", "opnsense": "OPNsense", "pfsense": "pfSense", "fritzbox": "FRITZ!Box", "velop": "Linksys Velop", "edgeos": "EdgeRouter", "genieacs": "TR-069 router", "demo": "Demo router"}

// RouterDTO is one router's networks, gateways, leases, forwards and VPN
// peers (M13, decision 0028), each tied to the device it reaches when known.
type RouterDTO struct {
	Source     string       `json:"source"`
	Kind       string       `json:"kind"`
	KindLabel  string       `json:"kind_label"`
	DeviceID   string       `json:"device_id,omitempty"`
	DeviceName string       `json:"device_name,omitempty"`
	Status     string       `json:"status,omitempty"`
	Networks   []NetworkDTO `json:"networks"`
	Gateways   []GatewayDTO `json:"gateways"`
	Leases     []LeaseDTO   `json:"leases"`
	Forwards   []ForwardDTO `json:"forwards"`
	Peers      []PeerDTO    `json:"peers"`
	Missing    []string     `json:"missing"`
}

// NetworkDTO is a network with what's on it.
type NetworkDTO struct {
	model.Network
	// AddressKind says what the router's own address is: public (a WAN with a
	// public address), private (a WAN behind another router: double NAT),
	// cgnat (the ISP's carrier-grade NAT range) or "" (not a WAN).
	AddressKind string `json:"address_kind,omitempty"`
	Leases      int    `json:"leases"` // DHCP leases in it
	Hosts       int    `json:"hosts"`  // known devices with an address in it
}

// GatewayDTO is a WAN gateway's state (a health item of kind gateway).
type GatewayDTO struct {
	Name    string         `json:"name"`
	Status  string         `json:"status"`
	Summary string         `json:"summary"`
	Since   time.Time      `json:"since"`
	Detail  map[string]any `json:"detail,omitempty"`
}

// LeaseDTO is a lease with the device it belongs to.
type LeaseDTO struct {
	model.Lease
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	Expired    bool   `json:"expired,omitempty"`
}

// ForwardDTO is a port forward with what it reaches.
type ForwardDTO struct {
	model.Forward
	DeviceID    string `json:"device_id,omitempty"`
	DeviceName  string `json:"device_name,omitempty"`
	ServiceID   int64  `json:"service_id,omitempty"`
	ServiceName string `json:"service_name,omitempty"`
}

// PeerDTO is a VPN peer; StatusKnown is false when the router only lists its
// configuration (pfSense's WireGuard, OpenWrt without luci-proto-wireguard).
type PeerDTO struct {
	model.VPNPeer
	StatusKnown bool `json:"status_known"`
}

// GET /api/routers[?device=<id>]
func (s *server) routers(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	st, err := s.data.LoadState(ctx)
	if err != nil {
		s.log.Error("api: routers", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the routers")
		return
	}
	var svcs []store.Service
	if rd, ok := s.data.(RouteData); ok {
		if svcs, err = rd.Services(ctx); err != nil {
			s.log.Error("api: routers", "err", err)
			writeError(w, http.StatusInternalServerError, "could not load the routers")
			return
		}
	}
	list := buildRouters(st, svcs, r.URL.Query().Get("device"), time.Now())
	writeJSON(w, http.StatusOK, map[string]any{"routers": list})
}

func buildRouters(st *diff.State, svcs []store.Service, device string, now time.Time) []RouterDTO {
	ix := newIndex(st)
	byMAC := map[string]string{}
	for _, x := range st.Interfaces {
		if x.MAC != "" && byMAC[x.MAC] == "" {
			byMAC[x.MAC] = x.DeviceID
		}
	}
	for i := range st.Devices {
		for _, m := range st.Devices[i].MACs {
			if byMAC[m] == "" {
				byMAC[m] = st.Devices[i].ID
			}
		}
	}
	byIP := map[string]string{}
	var addrs []netip.Addr
	addrDev := map[netip.Addr]string{}
	for _, a := range st.Addresses {
		if ip, err := netip.ParseAddr(a.IP); err == nil && byIP[a.IP] == "" {
			byIP[a.IP] = a.DeviceID
			addrs = append(addrs, ip)
			addrDev[ip] = a.DeviceID
		}
	}
	for i := range st.Devices {
		d := &st.Devices[i]
		if ip, err := netip.ParseAddr(d.MgmtIP); err == nil && byIP[d.MgmtIP] == "" {
			byIP[d.MgmtIP] = d.ID
			addrs = append(addrs, ip)
			addrDev[ip] = d.ID
		}
	}
	name := func(id string) string {
		if d := ix.devices[id]; d != nil {
			for _, n := range []string{d.Name, d.Hostname, d.MgmtIP} {
				if n != "" {
					return n
				}
			}
		}
		return ""
	}
	svcAt := map[string]*store.Service{}
	for i := range svcs {
		v := &svcs[i]
		if v.DeviceID != "" && v.Port > 0 && v.Source != store.ServiceName {
			svcAt[v.DeviceID+"|"+strconv.Itoa(v.Port)] = v
		}
	}
	gws := map[string][]GatewayDTO{}
	for i := range st.Health {
		h := &st.Health[i]
		if h.Kind == model.HealthGateway {
			gws[h.DeviceID] = append(gws[h.DeviceID], GatewayDTO{Name: h.Name, Status: string(h.Status),
				Summary: health.Summary(&h.Health), Since: h.Since, Detail: h.Detail})
		}
	}

	out := []RouterDTO{}
	for _, ri := range st.Routers {
		if device != "" && ri.DeviceID != device {
			continue
		}
		d := RouterDTO{Source: ri.Source, Kind: ri.Kind, KindLabel: routerLabels[ri.Kind], DeviceID: ri.DeviceID,
			DeviceName: name(ri.DeviceID), Networks: []NetworkDTO{}, Gateways: gws[ri.DeviceID], Leases: []LeaseDTO{},
			Forwards: []ForwardDTO{}, Peers: []PeerDTO{}, Missing: ri.Missing}
		if d.KindLabel == "" {
			d.KindLabel = ri.Kind
		}
		if d.Gateways == nil {
			d.Gateways = []GatewayDTO{}
		}
		if d.Missing == nil {
			d.Missing = []string{}
		}
		if dev := ix.devices[ri.DeviceID]; dev != nil {
			d.Status = string(dev.Status)
			if !dev.Present {
				d.Status = "gone"
			}
		}
		for _, n := range ri.Networks {
			nd := NetworkDTO{Network: n}
			if n.Role == model.RoleWAN {
				nd.AddressKind = addressKind(n.Address)
			}
			if p, err := netip.ParsePrefix(n.CIDR); err == nil {
				for _, l := range ri.Leases {
					if a, err := netip.ParseAddr(l.IP); err == nil && p.Contains(a) {
						nd.Leases++
					}
				}
				seen := map[string]bool{}
				for _, a := range addrs {
					if id := addrDev[a]; p.Contains(a) && id != ri.DeviceID && !seen[id] {
						seen[id] = true
						nd.Hosts++
					}
				}
			}
			d.Networks = append(d.Networks, nd)
		}
		for _, l := range ri.Leases {
			ld := LeaseDTO{Lease: l, Expired: l.Expires != nil && l.Expires.Before(now)}
			if id := byMAC[l.MAC]; id != "" && l.MAC != "" {
				ld.DeviceID = id
			} else if id := byIP[l.IP]; id != "" {
				ld.DeviceID = id
			}
			ld.DeviceName = name(ld.DeviceID)
			d.Leases = append(d.Leases, ld)
		}
		for _, f := range ri.Forwards {
			fd := ForwardDTO{Forward: f}
			target := f.IntIP
			if target == "" {
				fd.DeviceID = ri.DeviceID // a redirect to the router itself
			} else {
				fd.DeviceID = byIP[target]
			}
			fd.DeviceName = name(fd.DeviceID)
			port := f.IntPort
			if port == "" {
				port = f.ExtPort
			}
			if v := svcAt[fd.DeviceID+"|"+port]; v != nil && fd.DeviceID != "" {
				fd.ServiceID, fd.ServiceName = v.ID, v.Name
			}
			d.Forwards = append(d.Forwards, fd)
		}
		for _, p := range ri.Peers {
			d.Peers = append(d.Peers, PeerDTO{VPNPeer: p, StatusKnown: !p.StateUnknown})
		}
		out = append(out, d)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Source < out[j].Source })
	return out
}

// cgnat is the ISPs' shared address space (RFC 6598).
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// addressKind says what a WAN address is, without asking anything on the
// internet (decision 0028): public, private (double NAT), cgnat, or "".
func addressKind(a string) string {
	ip, err := netip.ParseAddr(a)
	if err != nil {
		return ""
	}
	switch {
	case cgnat.Contains(ip):
		return "cgnat"
	case ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast():
		return "private"
	}
	return "public"
}
