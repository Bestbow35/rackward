package diff

import (
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A router with forwards, and a NAS the forwards reach.
func exposureWorld(fwds ...model.Forward) map[string]*collector.Snapshot {
	r := collector.NewSnapshot("gw", "test")
	r.Devices = []model.Device{{Key: "gw", Kind: model.KindRouter, Name: "gw-01", Serial: "R1", Status: model.StatusUp, Source: "test"},
		{Key: "nas", Kind: model.KindServer, Name: "nas-01", Serial: "N1", Status: model.StatusUp, Source: "test"}}
	r.Addresses = []model.Address{{DeviceKey: "nas", IP: "10.0.0.5", PrefixLen: 24, Source: "test"}}
	r.Routers = []model.RouterInfo{{DeviceKey: "gw", Kind: "openwrt", Source: "gw", Forwards: fwds,
		VPNServers: []model.VPNServer{{Kind: "wireguard", Name: "wg0", Protocol: "udp", Port: "51820", Enabled: true}}}}
	return map[string]*collector.Snapshot{"gw": r}
}

var plex = model.Forward{Name: "plex", Protocol: "tcp", ExtPort: "32400", IntIP: "10.0.0.5", Enabled: true}
var ssh = model.Forward{Name: "ssh", Protocol: "tcp", ExtPort: "2222", IntIP: "10.0.0.5", IntPort: "22", Enabled: true}

func TestExposureEvents(t *testing.T) {
	w := newWorld(t)
	want(t, w.cycle(exposureWorld(plex)), model.EventBaseline) // inventory, not news
	if len(w.state.Exposures) != 2 || len(w.state.ExposureSources) != 1 {
		t.Fatalf("exposures %+v sources %v", w.state.Exposures, w.state.ExposureSources)
	}
	want(t, w.cycle(exposureWorld(plex)))

	evs := w.cycle(exposureWorld(plex, ssh))
	want(t, evs, model.EventExposureNew)
	if e := evs[0]; !strings.Contains(e.Summary, "TCP 2222 → 10.0.0.5:22 (ssh)") || e.DeviceID == "" ||
		!strings.HasPrefix(e.Subject, "exposure:forward|gw|") {
		t.Errorf("event %+v", e)
	}
	// A disabled forward isn't reachable.
	off := ssh
	off.Enabled = false
	want(t, w.cycle(exposureWorld(plex, off)))
	want(t, w.cycle(exposureWorld(plex, off)), model.EventExposureGone)

	// A failed source keeps its forwards (carried), so nothing changes.
	want(t, w.cycle(exposureWorld(plex, ssh)), model.EventExposureNew)
	want(t, w.cycle(exposureWorld(plex), "gw"))
	want(t, w.cycle(exposureWorld(plex, ssh)))
}

// A source read for the first time (or after an upgrade) isn't news.
func TestExposureNewSourceIsInventory(t *testing.T) {
	w := newWorld(t)
	snaps := exposureWorld()
	snaps["gw"].Routers = nil
	want(t, w.cycle(snaps), model.EventBaseline)
	want(t, w.cycle(exposureWorld(plex, ssh)))
	want(t, w.cycle(exposureWorld(plex)))
	want(t, w.cycle(exposureWorld(plex)), model.EventExposureGone)
}
