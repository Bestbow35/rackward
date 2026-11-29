package demo

import (
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// buildDNS is what the demo's Pi-hole on dns-01 reports (M15): local records,
// upstreams, blocking (off for a few minutes in the script's desk-switch
// window, as if someone paused it), the DHCP pool for the clients' network,
// leases, and a reservation that names the printer "Office printer" (the
// controller only knows the hostname it announced).
func buildDNS(s *collector.Snapshot, st state, _ bool) {
	s.Devices = append(s.Devices, model.Device{Key: "dns", Kind: model.KindServer, Name: "dns-01", Hostname: "dns-01",
		MgmtIP: "10.10.1.11", Observed: true, Status: model.StatusUp})
	s.Addresses = append(s.Addresses, model.Address{DeviceKey: "dns", IP: "10.10.1.11"})
	s.Services = append(s.Services, model.Service{DeviceKey: "dns", Name: "DNS", Port: 53, Protocol: "tcp"},
		model.Service{DeviceKey: "dns", Port: 80, Protocol: "http"})

	at := st.at.UTC()
	in := func(d time.Duration) *time.Time { t := at.Add(d).Truncate(time.Minute); return &t }
	x := model.DNSServer{DeviceKey: "dns", Kind: Kind, Source: s.Collector, Version: "v6.1.4", DNS: true, DHCP: true,
		Upstreams: []string{"10.10.0.1", "127.0.0.1#5335"}, Blocking: "on",
		Records: []model.DNSRecord{
			{Name: "pve.home.arpa", Type: "A", Value: "10.10.0.10", Enabled: true},
			{Name: "proxy.home.arpa", Type: "A", Value: "10.10.1.12", Enabled: true},
			{Name: "wiki.home.arpa", Type: "CNAME", Value: "proxy.home.arpa", Enabled: true},
			{Name: "media.home.arpa", Type: "A", Value: "10.10.1.13", Enabled: true},
		},
		Pools: []model.DHCPPool{{Name: "dhcp", Subnet: "10.10.20.0/24", Start: "10.10.20.40", End: "10.10.20.250",
			Gateway: "10.10.0.1"}},
		Leases: []model.Lease{
			{IP: "10.10.20.31", MAC: clientMAC(1), Hostname: "Office printer", Static: true},
			{IP: "10.10.20.41", MAC: clientMAC(3), Hostname: "desktop-01", Expires: in(3 * time.Hour)},
			{IP: "10.10.20.51", MAC: clientMAC(4), Hostname: "tv-lounge", Expires: in(5 * time.Hour)},
			{IP: "10.10.20.52", MAC: clientMAC(5), Hostname: "console-01", Expires: in(90 * time.Minute)},
		}}
	h := model.Health{DeviceKey: "dns", Kind: model.HealthDNS, Name: "blocking", Status: model.HealthOK}
	if st.deskDown {
		x.Blocking, x.BlockingUntil = "off", in(5*time.Minute)
		h.Status, h.Reasons = model.HealthWarning, []string{"blocking is off until " + x.BlockingUntil.Format(time.RFC3339)}
	}
	s.Health = append(s.Health, h)
	s.HealthRead = append(s.HealthRead, "dns")
	s.DNS = []model.DNSServer{x}
	for _, l := range x.Leases {
		rank := model.NameLease
		if l.Static {
			rank = model.NameChosen
		}
		s.Names = append(s.Names, model.NameHint{MAC: l.MAC, IP: l.IP, Name: l.Hostname, Rank: rank, Source: s.Collector})
	}
	// pve.home.arpa doesn't rename pve-01: a device's own name wins.
	for _, r := range x.Records {
		if r.Type == "A" {
			s.Names = append(s.Names, model.NameHint{IP: r.Value, Name: r.Name, Rank: model.NameChosen, Source: s.Collector})
		}
	}
}
