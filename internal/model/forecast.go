package model

import (
	"math"
	"time"
)

// Forecast is when a pool, storage or filesystem will be full if it keeps
// growing as it did (decision 0133).
type Forecast struct {
	FullAt time.Time `json:"full_at"`
	PerDay float64   `json:"per_day"` // percent of its size, a day
	Days   int       `json:"days"`    // how many days of readings it rests on
}

// StorageDay is how full one pool, storage or filesystem was on one day
// (decision 0133): the last reading of that day (UTC).
type StorageDay struct {
	DeviceKey string     `json:"device_key,omitempty"`
	DeviceID  string     `json:"device_id,omitempty"` // set by correlate
	Kind      HealthKind `json:"kind"`
	Name      string     `json:"name"`
	Day       time.Time  `json:"day"` // midnight UTC
	UsedPct   float64    `json:"used_pct"`
	Used      int64      `json:"used,omitempty"` // bytes; 0 with Total 0 when only the percentage is known
	Total     int64      `json:"total,omitempty"`
}

// Key identifies the item the day belongs to: "<device>/<kind>/<name>".
func (d *StorageDay) Key() string { return d.DeviceID + "/" + string(d.Kind) + "/" + d.Name }

// Fills reports whether an item of this kind can run full.
func (h *Health) Fills() bool {
	return h.Kind == HealthPool || h.Kind == HealthStorage || h.Kind == HealthFilesystem
}

// StorageDay is the item's reading as the day's point; false when it has no
// fill level.
func (h *Health) StorageDay(at time.Time) (StorageDay, bool) {
	if !h.Fills() || h.UsedPct == nil {
		return StorageDay{}, false
	}
	d := StorageDay{DeviceID: h.DeviceID, Kind: h.Kind, Name: h.Name, Day: at.UTC().Truncate(24 * time.Hour), UsedPct: *h.UsedPct}
	d.Used, d.Total, _ = h.Bytes()
	return d, true
}

// Bytes is how much of how much is used. Every source names its sizes its own
// way in Detail, and some have a raw size beside what can be used, so the pair
// only counts when it says the same as UsedPct.
func (h *Health) Bytes() (used, total int64, ok bool) {
	if h.UsedPct == nil {
		return 0, 0, false
	}
	t, u := h.size("usable", "total", "size"), h.size("used", "allocated", "alloc")
	if t <= 0 || u < 0 || math.Abs(u/t*100-*h.UsedPct) > 1 {
		return 0, 0, false
	}
	return int64(u), int64(t), true
}

// size is the first of these details that is a number, -1 when none is: an
// integer from a collector, a float64 after the store.
func (h *Health) size(names ...string) float64 {
	for _, n := range names {
		switch x := h.Detail[n].(type) {
		case int64:
			return float64(x)
		case int:
			return float64(x)
		case uint64:
			return float64(x)
		case float64:
			return x
		}
	}
	return -1
}
