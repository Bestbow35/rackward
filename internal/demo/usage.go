package demo

import (
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// What the demo's machines use (decision 0156), and web-01 read once more from
// inside, the way node_exporter does: its disks, waiting updates and a restart.

// drift moves a figure a little with the time, always the same at the same time.
func drift(st state, seed int) float64 {
	return float64((int(st.at.Unix()/60)*7+seed*13)%11) - 5
}

// usage of a machine: CPU %, cores, memory % of so many GiB, days since it started.
func usage(st state, key string, cpu float64, cores int, mem float64, gib int64, days int) model.Usage {
	total := gib << 30
	used := int64(float64(total) * (mem + drift(st, cores+days)/2) / 100)
	return model.Usage{DeviceKey: key, CPUPct: model.F(max(0.4, cpu+drift(st, days))), CPUs: cores, MemUsed: &used, MemTotal: total,
		UptimeS: float64(days)*86400 + 3*3600 + float64(st.at.Unix()%(int64(Period/time.Second)))}
}

func guestUsage(st state, key string, g guest) model.Usage {
	cores, gib := 2, int64(2)
	switch {
	case g.name == "media-01":
		cores, gib = 6, 8
	case g.kind == model.GuestVM:
		cores, gib = 4, 8
	}
	u := usage(st, key, float64(6+g.vmid*5%14), cores, float64(22+g.vmid*7%48), gib, 4+g.vmid%39)
	u.Outside = true
	if !g.running(st) {
		return model.Usage{DeviceKey: key, CPUs: cores, MemTotal: gib << 30, Outside: true}
	}
	return u
}

// linuxHost is web-01 through node_exporter.
func linuxHost(s *collector.Snapshot, st state, health bool) {
	const gib = int64(1) << 30
	const key = "host"
	s.Devices = append(s.Devices, model.Device{Key: key, Kind: model.KindServer, Name: "web-01", Hostname: "web-01", OS: "Ubuntu",
		OSVersion: "24.04", MgmtIP: "10.10.1.56", MACs: []string{guestMAC(206)}, Status: model.StatusUp, MayBeGuest: true, Yields: true})
	s.Interfaces = append(s.Interfaces, model.Interface{DeviceKey: key, Name: "ens18", Kind: model.IfEthernet, MAC: guestMAC(206), OperUp: true})
	u := usage(st, key, 9, 4, 31, 8, 57)
	u.Load1 = model.F(0.42)
	s.Usage = append(s.Usage, u)
	if !health {
		return
	}
	s.HealthRead = append(s.HealthRead, key)
	fs := func(mount, dev string, used float64, size int64) model.Health {
		b := int64(float64(size) * used / 100)
		return model.Health{DeviceKey: key, Kind: model.HealthFilesystem, Name: mount, Status: model.HealthOK, UsedPct: pct(used), Yields: true,
			Detail: map[string]any{"total": size, "used": b, "avail": size - b, "fs": "ext4", "dev": dev}}
	}
	s.Health = append(s.Health, fs("/", "/dev/vda2", 47, 32*gib), fs("/boot", "/dev/vda1", 38, 2*gib),
		model.Health{DeviceKey: key, Kind: model.HealthRestart, Name: "system", Status: model.HealthWarning, Yields: true,
			Reasons: []string{"a restart is needed to finish its updates"}})
	checked := st.at.UTC().Add(-3 * time.Hour).Truncate(time.Hour)
	s.Updates = append(s.Updates, model.UpdateInfo{DeviceKey: key, Source: s.Collector, Product: "Ubuntu", Packages: 14,
		Notes: "3 of them close security holes", Checked: &checked})
}
