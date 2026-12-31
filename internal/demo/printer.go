package demo

import (
	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// The demo's USB printer, the way a CUPS source on pve-01 reports one: no
// address or link of its own, only the machine it is plugged into.
func buildCUPS(s *collector.Snapshot, _ state, health bool) {
	const key, name, server = "usb/DEMO00000040", "Label printer", "10.10.0.10"
	s.Devices = append(s.Devices, model.Device{Key: key, Kind: model.KindOther, Name: name, Vendor: "Brother",
		Model: "QL-800", Serial: "DEMO00000040", AttachedIP: server, Status: model.StatusUnknown})
	if !health {
		return
	}
	s.HealthRead = append(s.HealthRead, key)
	s.Health = append(s.Health, model.Health{DeviceKey: key, Kind: model.HealthPrinter, Name: "printer", Status: model.HealthOK,
		Detail: map[string]any{"state": "idle", "server": server, "queues": []string{"label-printer"}, "location": "Server rack",
			"supplies": []map[string]any{{"name": "Label roll", "type": "ribbon", "level": 60, "low": 10}}}})
}
