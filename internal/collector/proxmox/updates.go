package proxmox

import (
	"encoding/json"
	"fmt"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// AptUpdates is /nodes/<n>/apt/update: the packages the node's own last apt
// check found newer versions of.
type AptUpdates struct {
	Data []struct {
		Package    string `json:"Package"`
		Version    string `json:"Version"`
		OldVersion string `json:"OldVersion"`
		Origin     string `json:"Origin,omitempty"`
	} `json:"data"`
}

// managerPackage carries Proxmox VE's own version (what /version reports).
const managerPackage = "pve-manager"

// parseUpdates reports the node's pending updates (M19): Proxmox VE's newer
// version when pve-manager is among them, and how many packages are waiting.
func parseUpdates(snap *collector.Snapshot, key, node, running string, raw collector.Raw) error {
	b, ok := raw[AptFile(node)]
	if !ok {
		return nil
	}
	var apt AptUpdates
	if err := json.Unmarshal(b, &apt); err != nil {
		return fmt.Errorf("proxmox %s: %w", AptFile(node), err)
	}
	u := model.UpdateInfo{DeviceKey: key, Source: snap.Collector, Product: "Proxmox VE", Current: running,
		Packages: len(apt.Data)}
	for _, p := range apt.Data {
		if p.Package == managerPackage && p.Version != p.OldVersion {
			u.Latest = p.Version
			if p.OldVersion != "" {
				u.Current = p.OldVersion
			}
		}
	}
	snap.Updates = append(snap.Updates, u)
	return nil
}
