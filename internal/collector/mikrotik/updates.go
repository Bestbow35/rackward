package mikrotik

import (
	"strings"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// parseUpdates reports RouterOS's newer version from its own last update
// check (system/package/update), and RouterBOOT's: the firmware the
// installed RouterOS carries but the board doesn't run yet (M19).
func parseUpdates(snap *collector.Snapshot, raw collector.Raw, key, running string, rb Routerboard) error {
	pu, ok, err := decode[PackageUpdate](raw, "system/package/update.json", false)
	if err != nil {
		return err
	}
	if ok && running != "" {
		u := model.UpdateInfo{DeviceKey: key, Source: snap.Collector, Product: "RouterOS", Current: running}
		if l, _, _ := strings.Cut(strings.TrimSpace(pu.Latest), " "); l != "" && l != running {
			u.Latest = l
			if pu.Channel != "" {
				u.Notes = pu.Channel + " channel"
			}
		}
		snap.Updates = append(snap.Updates, u)
	}
	if rb.CurrentFirmware != "" && rb.UpgradeFirmware != "" {
		u := model.UpdateInfo{DeviceKey: key, Source: snap.Collector, Product: "RouterBOOT", Current: rb.CurrentFirmware}
		if rb.UpgradeFirmware != rb.CurrentFirmware {
			u.Latest = rb.UpgradeFirmware
			u.Notes = "install with /system/routerboard/upgrade, then reboot"
		}
		snap.Updates = append(snap.Updates, u)
	}
	return nil
}
