package diff

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

// A wireless device that turns up on another access point is one
// wifi_roamed; nothing while it stays, and a failed read says nothing.
func TestWiFiRoamed(t *testing.T) {
	w := newWorld(t)
	snaps := lab(t)
	want(t, w.cycle(snaps), model.EventBaseline)
	want(t, w.cycle(snaps))

	// Move the first client that has a device from its access point to another.
	wifi := snaps["unifi"].WiFi
	from, to, idx := -1, -1, -1
	for i := range wifi {
		for j, c := range wifi[i].Clients {
			if c.DeviceKey != "" && from < 0 {
				from, idx = i, j
			}
		}
	}
	if from < 0 {
		t.Fatal("the fixture has no Wi-Fi client with a device")
	}
	for i := range wifi {
		if i != from {
			to = i
			break
		}
	}
	if to < 0 {
		t.Fatal("the fixture has only one access point")
	}
	c := wifi[from].Clients[idx]
	wifi[from].Clients = append(wifi[from].Clients[:idx:idx], wifi[from].Clients[idx+1:]...)
	wifi[to].Clients = append(wifi[to].Clients, c)

	evs := w.cycle(snaps)
	want(t, evs, model.EventWiFiRoamed)
	if e := evs[0]; !strings.Contains(e.Summary, " moved from ") || e.DeviceID == "" || e.After["ap_name"] == e.Before["ap_name"] ||
		e.Subject != "wifi:"+e.DeviceID {
		t.Errorf("event = %+v", e)
	}
	want(t, w.cycle(snaps))          // it stays
	want(t, w.cycle(snaps, "unifi")) // the source failing keeps what it had: no roam
	want(t, w.cycle(snaps))          // back, same place
}
