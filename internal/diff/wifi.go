package diff

import (
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// WiFiState is an access point's radios and clients as stored (M23,
// decision 0038).
type WiFiState struct {
	model.WiFiAP           // DeviceID = stable device ID (the AP's and each client's)
	ReadAt       time.Time `json:"read_at"`
}

// wifi carries access points' Wi-Fi reports like power: a source that
// answered replaces its own, one that failed keeps its last (marked by
// ReadAt), one no longer configured loses them, and an AP that left the
// inventory goes with it. A client whose device left is kept by MAC only.
// No events: this is current state for the floor plan.
func (d *differ) wifi(next *State) {
	reported := map[string]bool{}
	seen := map[string]bool{}
	// fix gives clients their stable IDs (fresh: from correlate's) and drops
	// the ID of a client no longer in the inventory.
	fix := func(w *model.WiFiAP, fresh bool) {
		w.Clients = slices.Clone(w.Clients)
		for i := range w.Clients {
			c := &w.Clients[i]
			if fresh {
				c.DeviceID = d.stable(c.DeviceID)
			}
			if d.next[c.DeviceID] == nil {
				c.DeviceID = ""
			}
		}
	}
	for _, w := range d.res.WiFi {
		reported[w.Source] = true
		w.DeviceID = d.stable(w.DeviceID)
		if d.next[w.DeviceID] == nil || seen[w.Key()] {
			continue
		}
		seen[w.Key()] = true
		fix(&w, true)
		next.WiFi = append(next.WiFi, WiFiState{WiFiAP: w, ReadAt: d.o.Now})
	}
	for _, w := range d.prev.WiFi {
		if reported[w.Source] || !d.o.Failed[w.Source] || seen[w.Key()] || d.next[w.DeviceID] == nil {
			continue
		}
		seen[w.Key()] = true
		fix(&w.WiFiAP, false)
		next.WiFi = append(next.WiFi, w)
	}
	slices.SortStableFunc(next.WiFi, func(a, b WiFiState) int { return strings.Compare(a.Key(), b.Key()) })
}
