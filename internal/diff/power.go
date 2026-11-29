package diff

import (
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// PowerState is a power reading as stored (M21, decision 0036).
type PowerState struct {
	model.PowerInfo           // DeviceID = stable device ID
	ReadAt          time.Time `json:"read_at"`
	// Fresh: read this cycle (the store adds it to the hourly rollups).
	Fresh bool `json:"-"`
}

// power carries UPS, PDU, plug and server readings: a source that answered
// replaces its own, one that failed keeps its last (marked by ReadAt), one no
// longer configured loses them, and a reading whose device left the
// inventory goes with it. Events come from the UPS's health items.
func (d *differ) power(next *State) {
	reported := map[string]bool{}
	seen := map[string]bool{}
	for _, p := range d.res.Power {
		reported[p.Source] = true
		p.DeviceID = d.stable(p.DeviceID)
		if d.next[p.DeviceID] == nil || seen[p.Key()] {
			continue
		}
		seen[p.Key()] = true
		next.Power = append(next.Power, PowerState{PowerInfo: p, ReadAt: d.o.Now, Fresh: true})
	}
	for _, p := range d.prev.Power {
		_, ran := d.res.Collectors[p.Source]
		if reported[p.Source] || !ran && !d.o.Failed[p.Source] || seen[p.Key()] || d.next[p.DeviceID] == nil {
			continue
		}
		if !d.o.Failed[p.Source] {
			continue // ran fine and reported nothing: it has no readings now
		}
		p.Fresh = false
		seen[p.Key()] = true
		next.Power = append(next.Power, p)
	}
	slices.SortStableFunc(next.Power, func(a, b PowerState) int { return strings.Compare(a.Key(), b.Key()) })
}

// PowerSubject is the alert subject of a UPS's output or battery: its
// health item's.
func PowerSubject(deviceID string, kind model.HealthKind, name string) string {
	return HealthSubject(deviceID, &model.Health{Kind: kind, Name: name})
}

// upsEvent turns a UPS health item's change into its own kind (M21):
// ups_on_battery / ups_on_mains for the output, ups_low_battery /
// ups_battery_ok for the battery. ok=false: not a power change, the usual
// health event applies.
func upsEvent(p, n *HealthItem) (kind model.EventKind, what string, ok bool) {
	from := model.HealthUnknown
	if p != nil {
		from = p.Status
	}
	onBattery := func(h *HealthItem) bool { return h != nil && h.Detail["state"] == model.UPSOnBattery }
	wasOnBattery := from == model.HealthDegraded && onBattery(p)
	switch n.Kind {
	case model.HealthUPS:
		switch {
		case n.Status == model.HealthDegraded && onBattery(n) && !wasOnBattery:
			return model.EventUPSOnBattery, "on battery", true
		case wasOnBattery && !onBattery(n):
			return model.EventUPSOnMains, "back on mains", true
		}
	case model.HealthBattery:
		switch {
		case n.Status == model.HealthDegraded && from != model.HealthDegraded:
			return model.EventUPSLowBattery, "battery low", true
		case from == model.HealthDegraded && n.Status.Rank() < from.Rank() && n.Status != model.HealthUnknown:
			return model.EventUPSBatteryOK, "battery no longer low", true
		}
	}
	return "", "", false
}
