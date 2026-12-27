package diff

import (
	"fmt"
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

// ManualWiFi is a device put on an access point by hand (decision 0136).
type ManualWiFi struct {
	DeviceID, APID string
	Added          time.Time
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
	next.ManualWiFi = d.prev.ManualWiFi
	d.roams(next)
}

// roams is wifi_roamed: a device that was on one access point at the last
// read and is on another now. Only devices both reads know, so the first
// read of a source, a new device and a device that left Wi-Fi say nothing.
// A read that failed keeps the old one, so it can't make a roam; what was
// said by hand isn't a read.
func (d *differ) roams(next *State) {
	was := map[string]Association{}
	for _, a := range d.prev.reported() {
		was[a.Client.DeviceID] = a
	}
	for _, a := range next.reported() {
		old, ok := was[a.Client.DeviceID]
		if !ok || old.APID == a.APID || d.next[a.Client.DeviceID] == nil || d.next[a.APID] == nil || d.next[old.APID] == nil {
			continue
		}
		from, to := label(&d.next[old.APID].Device), label(&d.next[a.APID].Device)
		d.emit(model.Event{Kind: model.EventWiFiRoamed, DeviceID: a.Client.DeviceID, Subject: "wifi:" + a.Client.DeviceID,
			Summary: fmt.Sprintf("%s moved from %s to %s", label(&d.next[a.Client.DeviceID].Device), from, to),
			Before:  map[string]any{"ap": old.APID, "ap_name": from, "signal_dbm": old.Client.SignalDBm},
			After:   map[string]any{"ap": a.APID, "ap_name": to, "signal_dbm": a.Client.SignalDBm, "band": a.Client.Band}})
	}
}

// Association is a device on Wi-Fi: the access point it's on now.
type Association struct {
	APID   string
	Client model.WiFiClient // Client.DeviceID is the device
	Source string
	ReadAt time.Time // when it was read, or said by hand
	ByHand bool
}

// Associations says which access point each wireless device is on, by device
// ID: what the sources report, and for the rest what was said by hand
// (decision 0136). Hand-made ones have no band or signal: nothing measured it.
func (s *State) Associations() []Association {
	best := s.reported()
	for _, m := range s.ManualWiFi {
		if _, seen := best[m.DeviceID]; !seen {
			best[m.DeviceID] = Association{APID: m.APID, Client: model.WiFiClient{DeviceID: m.DeviceID},
				Source: model.SourceManual, ReadAt: m.Added, ByHand: true}
		}
	}
	out := make([]Association, 0, len(best))
	for _, a := range best {
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b Association) int { return strings.Compare(a.Client.DeviceID, b.Client.DeviceID) })
	return out
}

// reported is what the sources say, by device ID. Two reports of one device
// (it roamed between reads of two controllers, or one stopped answering): the
// newer read wins, then the stronger signal; no signal is the weakest.
func (s *State) reported() map[string]Association {
	louder := func(a, b int) bool { return a != 0 && (b == 0 || a > b) }
	best := map[string]Association{}
	for _, w := range s.WiFi {
		for _, c := range w.Clients {
			if c.DeviceID == "" || c.DeviceID == w.DeviceID {
				continue
			}
			a := Association{APID: w.DeviceID, Client: c, Source: w.Source, ReadAt: w.ReadAt}
			old, seen := best[c.DeviceID]
			if !seen || a.ReadAt.After(old.ReadAt) || a.ReadAt.Equal(old.ReadAt) && louder(c.SignalDBm, old.Client.SignalDBm) {
				best[c.DeviceID] = a
			}
		}
	}
	return best
}

// CountWiFi counts the access points that of picks and what is on them. An access point on another one's Wi-Fi (a Velop
// node, a UniFi one without a cable: decisions 0137, 0152) isn't one of its clients.
func (s *State) CountWiFi(of func(*WiFiState) bool) (clients, aps int) {
	isAP := map[string]bool{}
	for _, w := range s.WiFi {
		isAP[w.DeviceID] = w.DeviceID != ""
	}
	for i := range s.WiFi {
		if !of(&s.WiFi[i]) {
			continue
		}
		aps++
		for _, c := range s.WiFi[i].Clients {
			if !isAP[c.DeviceID] {
				clients++
			}
		}
	}
	return clients, aps
}
