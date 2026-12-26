package demo

import (
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// historyDays is how many earlier days the demo's storages remember.
const historyDays = 35

// storageHistory gives a storage earlier days (decision 0133), as Proxmox's own
// month of history does: growing by perDay percent of its size a day, up to
// what it holds now.
func storageHistory(s *collector.Snapshot, device string, kind model.HealthKind, name string, now, perDay float64, at time.Time) {
	today := at.UTC().Truncate(24 * time.Hour)
	for ago := historyDays; ago > 0; ago-- {
		s.StorageDays = append(s.StorageDays, model.StorageDay{DeviceKey: device, Kind: kind, Name: name,
			Day: today.AddDate(0, 0, -ago), UsedPct: max(0, now-perDay*float64(ago))})
	}
}
