package demo

import (
	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// buildDocker is what a Docker host's Engine API reports about monitor-01
// (M14): the host as an observed record with its address, so it merges into
// the LXC, and its containers as guests with their images, published ports
// and health checks. Digests are made up.
func buildDocker(s *collector.Snapshot, _ state, _ bool) {
	s.Devices = append(s.Devices, model.Device{Key: "dk", Kind: model.KindServer, Name: "monitor-01", Hostname: "monitor-01",
		OS: "Debian GNU/Linux 13 (trixie)", MgmtIP: "10.10.1.15", Observed: true, Status: model.StatusUp})
	s.Addresses = append(s.Addresses, model.Address{DeviceKey: "dk", IP: "10.10.1.15"})
	type ct struct {
		name, image, digest string
		up                  bool
		port                int
		health              model.HealthStatus
		note                string
	}
	for _, c := range []ct{
		{"grafana", "grafana/grafana:12.0.2", "sha256:de30000000000000000000000000000000000000000000000000000000000001", true, 3000, model.HealthOK, ""},
		{"uptime-kuma", "louislam/uptime-kuma:1", "sha256:de30000000000000000000000000000000000000000000000000000000000002", true, 3001, model.HealthDegraded, ""},
		{"prometheus", "prom/prometheus:v3.4.1", "sha256:de30000000000000000000000000000000000000000000000000000000000003", true, 9090, "", ""},
		{"backup-runner", "ghcr.io/demo/backup-runner:0.4", "", false, 0, "", ""},
		// Running, and nothing to check: Services says why (decision 0125).
		{"log-shipper", "ghcr.io/demo/log-shipper:1.8", "", true, 0, "", model.PortNoteNone},
		{"smart-home", "ghcr.io/demo/smart-home:2026.12", "", true, 0, "", model.PortNoteHostNetwork},
	} {
		key := "ct:" + c.name
		status := model.StatusDown
		if c.up {
			status = model.StatusUp
		}
		s.Guests = append(s.Guests, model.Device{Key: key, Kind: model.KindOther, Name: c.name, ParentKey: "dk",
			GuestKind: model.GuestContainer, GuestID: c.name, Status: status, Image: c.image, ImageDigest: c.digest,
			HomeLabels: demoHomeLabels[c.name], PortNote: c.note})
		if c.port > 0 {
			s.Services = append(s.Services, model.Service{DeviceKey: key, Port: c.port})
		}
		s.HealthRead = append(s.HealthRead, key)
		if c.health != "" && c.up {
			h := model.Health{DeviceKey: key, Kind: model.HealthContainer, Name: c.name, Status: c.health}
			if c.health == model.HealthDegraded {
				h.Reasons = []string{"health check failing"}
			}
			s.Health = append(s.Health, h)
		}
	}
}

// demoHomeLabels are Homepage's labels on a demo container (M36): Home's edit
// mode suggests what they say. Like the real collector, no credential label.
var demoHomeLabels = map[string]map[string]string{
	"uptime-kuma": {
		"homepage.group":       "Monitoring",
		"homepage.name":        "Status page",
		"homepage.description": "Uptime checks",
		"homepage.icon":        "uptime-kuma.png",
		"homepage.widget.type": "uptimekuma",
		"homepage.widget.url":  "http://10.10.1.15:3001",
		"homepage.widget.slug": "demo",
	},
}
