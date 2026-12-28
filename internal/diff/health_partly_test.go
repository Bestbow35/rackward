package diff

import (
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/correlate"
	"github.com/Bestbow35/rackward/internal/model"
)

// Two sources of one kind have the same server, and each reads its health at
// its own times. What only the other one sees isn't gone, so its warning isn't
// raised again at its next reading. A disk that was pulled goes after a day.
func TestTwoSourcesOfAKindReadAtTheirOwnTimes(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	var state *State
	cycle := func(names ...string) []model.Event { // the sources whose health is due
		t.Helper()
		var snaps []*collector.Snapshot
		for name, disk := range map[string]string{"one": "sda", "two": "sdb"} {
			s := collector.NewSnapshot(name, "proxmox")
			s.Devices = append(s.Devices, model.Device{Key: "node", Kind: model.KindServer, Name: "pve-01", Serial: "S1", Status: model.StatusUp})
			for _, n := range names {
				if n == name {
					s.HealthRead = []string{"node"}
					s.Health = append(s.Health, model.Health{DeviceKey: "node", Kind: model.HealthDisk, Name: disk,
						Status: model.HealthWarning, Reasons: []string{"3 pending sectors"}, Source: "proxmox"})
				}
			}
			snaps = append(snaps, s)
		}
		next, evs := Diff(state, correlate.Correlate(snaps), Options{Now: now, GoneAfter: 2})
		state = next
		return evs
	}
	cycle("one", "two")
	for range 5 {
		for _, due := range []string{"one", "two"} {
			now = now.Add(15 * time.Minute)
			if evs := cycle(due); len(evs) != 0 {
				t.Fatalf("%s was read: %+v", due, evs)
			}
			if len(state.Health) != 2 {
				t.Fatalf("%s was read: health = %+v", due, state.Health)
			}
		}
	}
	now = now.Add(25 * time.Hour)
	cycle("one")
	if len(state.Health) != 1 || state.Health[0].Name != "sda" {
		t.Errorf("a day later: %+v", state.Health)
	}
}
