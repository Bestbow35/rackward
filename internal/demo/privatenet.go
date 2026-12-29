package demo

import (
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// buildPrivateNet is a Headscale server on web-01 (decision 0178): openwrt-01
// lets the others into the lab, a phone and a laptop use it from outside. The
// phone and the laptop are matched by name, and one is nobody known.
func buildPrivateNet(s *collector.Snapshot, st state, _ bool) {
	s.Devices = append(s.Devices, model.Device{Key: "server", Kind: model.KindOther, Name: "headscale", MgmtIP: "10.10.1.56", Observed: true,
		Status: model.StatusUp})
	at := st.at.UTC()
	in := func(d time.Duration) *time.Time { t := at.Add(d).Truncate(time.Minute); return &t }
	s.PrivateNets = []model.PrivateNet{{DeviceKey: "server", Kind: Kind, Source: s.Collector, Version: "0.29.9", Machines: []model.NetMachine{
		{ID: "3", Name: "holiday-tv", Hostname: "holiday-tv", Owner: "family", Addresses: []string{"10.64.0.3", "2001:db8:64::3"},
			LastSeen: in(-19 * 24 * time.Hour), KeyExpires: in(96 * 24 * time.Hour)},
		{ID: "1", Name: "openwrt-01", Hostname: "openwrt-01", Owner: "admin", Addresses: []string{"10.64.0.1", "2001:db8:64::1"},
			Online: true, LastSeen: in(0), Routes: []string{"10.10.0.0/16"}, Waiting: []string{"10.30.0.0/24"}, ExitNode: true},
		{ID: "2", Name: "phone-01", Hostname: "phone-01", Owner: "family", Addresses: []string{"10.64.0.2", "2001:db8:64::2"},
			Online: true, LastSeen: in(0), KeyExpires: in(131 * 24 * time.Hour)},
		{ID: "4", Name: "ws-01", Hostname: "ws-01", Owner: "admin", Addresses: []string{"10.64.0.4", "2001:db8:64::4"},
			Online: true, LastSeen: in(0), KeyExpires: in(74 * 24 * time.Hour)},
	}}}
}
