package diff

import (
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/redfish"
	"github.com/Bestbow35/rackward/internal/collector/unifi"
	"github.com/Bestbow35/rackward/internal/collector/unraid"
)

// The bridge has an IP, but Unraid sees no physical NIC. Only the UniFi
// client connects that IP to the MAC iLO sees (issue 63).
func TestRedfishUnraidWithoutUniFi(t *testing.T) {
	host, err := unraid.Parse("unraid", collector.Raw{
		unraid.FileInfo: []byte(`{"data":{"info":{"os":{"hostname":"nas-01"},"system":{"serial":"SN-FAKE-0001"}}}}`),
		unraid.FileNetwork: []byte(`{"data":{"info":{"networkInterfaces":[
			{"name":"bond0","macAddress":"02:00:00:00:00:01"},{"name":"br0","ipAddress":"10.0.0.10"}]}}}`),
		unraid.FileDocker: []byte(`{"data":{"docker":{"containers":[{"names":["/demo"],"state":"RUNNING"}]}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	network, err := unifi.Parse("unifi", collector.Raw{
		unifi.FileDevices: []byte(`{"data":[]}`),
		unifi.FileClients: []byte(`{"data":[{"mac":"02:00:00:00:00:01","ip":"10.0.0.10","is_wired":true}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	ilo, err := redfish.Parse("ilo", collector.Raw{
		redfish.File("/redfish/v1"):          []byte(`{"Systems":{"@odata.id":"/redfish/v1/Systems/"}}`),
		redfish.File("/redfish/v1/Systems/"): []byte(`{"Members":[{"@odata.id":"/redfish/v1/Systems/1/"}]}`),
		redfish.File("/redfish/v1/Systems/1/"): []byte(`{"Id":"1","Manufacturer":"HP","SerialNumber":" sn-fake-0001 ",
			"EthernetInterfaces":{"@odata.id":"/nics/"}}`),
		redfish.File("/nics/"):   []byte(`{"Members":[{"@odata.id":"/nics/1/"}]}`),
		redfish.File("/nics/1/"): []byte(`{"PermanentMACAddress":"02:00:00:00:00:01"}`),
	})
	if err != nil {
		t.Fatal(err)
	}

	w := newWorld(t)
	snaps := map[string]*collector.Snapshot{"unraid": host, "unifi": network}
	w.cycle(snaps)
	id, guest := w.device("nas-01").ID, w.device("demo").ID
	snaps["ilo"] = ilo
	for _, failed := range [][]string{nil, {"unifi"}, {"unifi"}, nil} {
		w.cycle(snaps, failed...)
		d, g := w.device("nas-01"), w.device("demo")
		if len(w.state.Devices) != 2 || !d.Present || d.ID != id || !slices.Contains(d.Sources, "ilo") ||
			d.Serial != "SN-FAKE-0001" || !g.Present || g.ID != guest || g.ParentID != id {
			t.Fatalf("failed sources %v: got %d devices, host %s (%v), container %s on %s, want host %s and container %s",
				failed, len(w.state.Devices), d.ID, d.Sources, g.ID, g.ParentID, id, guest)
		}
	}
}
