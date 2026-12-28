package api

import (
	"context"
	"net/http"
	"net/netip"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/health"
	"github.com/Bestbow35/rackward/internal/model"
)

// DNS / DHCP server kinds as people name them.
var dnsLabels = map[string]string{"pihole": "Pi-hole", "adguard": "AdGuard Home", "technitium": "Technitium DNS",
	"telltaledns": "TelltaleDNS", "kea": "Kea DHCP", "demo": "Demo DNS"}

// DNSServerDTO is one DNS / DHCP server's state (M15, decision 0030): its
// records and leases, each tied to the device it names when known.
type DNSServerDTO struct {
	Source        string         `json:"source"`
	Kind          string         `json:"kind"`
	KindLabel     string         `json:"kind_label"`
	DeviceID      string         `json:"device_id,omitempty"`
	DeviceName    string         `json:"device_name,omitempty"`
	Status        string         `json:"status,omitempty"`
	Version       string         `json:"version,omitempty"`
	DNS           bool           `json:"dns"`
	DHCP          bool           `json:"dhcp"`
	Blocking      string         `json:"blocking,omitempty"`
	BlockingUntil *time.Time     `json:"blocking_until,omitempty"`
	Upstreams     []string       `json:"upstreams"`
	Records       []DNSRecordDTO `json:"records"`
	Pools         []DHCPPoolDTO  `json:"pools"`
	Leases        []LeaseDTO     `json:"leases"`
	Health        []GatewayDTO   `json:"health"` // the server's own state items (blocking, daemon)
	Missing       []string       `json:"missing"`
}

// DNSRecordDTO is a local record with the device its address belongs to.
type DNSRecordDTO struct {
	model.DNSRecord
	DeviceID   string `json:"device_id,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
}

// DHCPPoolDTO is a pool with how many of its addresses are leased.
type DHCPPoolDTO struct {
	model.DHCPPool
	Leased int `json:"leased"`
	Size   int `json:"size"`
}

// GET /api/dns[?device=<id>]
func (s *server) dnsServers(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	st, err := s.data.LoadState(ctx)
	if err != nil {
		s.log.Error("api: dns", "err", err)
		writeError(w, http.StatusInternalServerError, "could not load the DNS servers")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"servers": buildDNS(st, r.URL.Query().Get("device"), time.Now())})
}

func buildDNS(st *diff.State, device string, now time.Time) []DNSServerDTO {
	ix := newIndex(st)
	byMAC, byIP := map[string]string{}, map[string]string{}
	for _, x := range st.Interfaces {
		if x.MAC != "" && byMAC[x.MAC] == "" {
			byMAC[x.MAC] = x.DeviceID
		}
	}
	for i := range st.Devices {
		d := &st.Devices[i]
		for _, m := range d.MACs {
			if byMAC[m] == "" {
				byMAC[m] = d.ID
			}
		}
		if d.MgmtIP != "" && byIP[d.MgmtIP] == "" {
			byIP[d.MgmtIP] = d.ID
		}
	}
	for _, a := range st.Addresses {
		if byIP[a.IP] == "" {
			byIP[a.IP] = a.DeviceID
		}
	}
	name := func(id string) string {
		if d := ix.devices[id]; d != nil {
			return displayName(d)
		}
		return ""
	}
	own := map[string][]GatewayDTO{}
	for i := range st.Health {
		h := &st.Health[i]
		if h.Kind == model.HealthDNS {
			own[h.DeviceID] = append(own[h.DeviceID], GatewayDTO{Name: h.Name, Status: string(h.Status),
				Summary: health.Summary(&h.Health), Since: h.Since, Detail: h.Detail})
		}
	}

	out := []DNSServerDTO{}
	for _, x := range st.DNS {
		if device != "" && x.DeviceID != device {
			continue
		}
		d := DNSServerDTO{Source: x.Source, Kind: x.Kind, KindLabel: dnsLabels[x.Kind], DeviceID: x.DeviceID,
			DeviceName: name(x.DeviceID), Version: x.Version, DNS: x.DNS, DHCP: x.DHCP, Blocking: x.Blocking,
			BlockingUntil: x.BlockingUntil, Upstreams: nonNil(x.Upstreams), Records: []DNSRecordDTO{},
			Pools: []DHCPPoolDTO{}, Leases: []LeaseDTO{}, Health: own[x.DeviceID], Missing: nonNil(x.Missing)}
		if d.KindLabel == "" {
			d.KindLabel = x.Kind
		}
		if d.Health == nil {
			d.Health = []GatewayDTO{}
		}
		if dev := ix.devices[x.DeviceID]; dev != nil {
			d.Status = string(dev.Status)
			if !dev.Present {
				d.Status = "gone"
			}
		}
		for _, rec := range x.Records {
			rd := DNSRecordDTO{DNSRecord: rec}
			if rec.Type == "A" || rec.Type == "AAAA" {
				rd.DeviceID = byIP[rec.Value]
				rd.DeviceName = name(rd.DeviceID)
			}
			d.Records = append(d.Records, rd)
		}
		for _, l := range x.Leases {
			ld := LeaseDTO{Lease: l, Expired: l.Expires != nil && l.Expires.Before(now)}
			if id := byMAC[l.MAC]; id != "" && l.MAC != "" {
				ld.DeviceID = id
			} else if id := byIP[l.IP]; id != "" {
				ld.DeviceID = id
			}
			ld.DeviceName = name(ld.DeviceID)
			d.Leases = append(d.Leases, ld)
		}
		for _, p := range x.Pools {
			pd := DHCPPoolDTO{DHCPPool: p}
			a, e1 := netip.ParseAddr(p.Start)
			b, e2 := netip.ParseAddr(p.End)
			if e1 == nil && e2 == nil && a.Is4() && b.Is4() {
				x4, y4 := a.As4(), b.As4()
				lo := uint32(x4[0])<<24 | uint32(x4[1])<<16 | uint32(x4[2])<<8 | uint32(x4[3])
				hi := uint32(y4[0])<<24 | uint32(y4[1])<<16 | uint32(y4[2])<<8 | uint32(y4[3])
				if hi >= lo {
					pd.Size = int(hi - lo + 1)
				}
				for _, l := range x.Leases {
					if ip, err := netip.ParseAddr(l.IP); err == nil && !l.Static && a.Compare(ip) <= 0 && ip.Compare(b) <= 0 &&
						(l.Expires == nil || l.Expires.After(now)) {
						pd.Leased++
					}
				}
			}
			d.Pools = append(d.Pools, pd)
		}
		out = append(out, d)
	}
	return out
}
