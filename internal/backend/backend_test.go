package backend

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// A proxy asks a container at its own port, by its name; the check is at the port its host publishes (decision 0169). Seen
// with a real Caddy and Docker: the app had two checks.
func TestPublishedUnderAnotherPort(t *testing.T) {
	st := &diff.State{Devices: []diff.Device{{Device: model.Device{ID: "host", Name: "docker-01", MgmtIP: "10.0.0.5"}},
		{Device: model.Device{ID: "wiki", Name: "wiki", ParentID: "host", GuestKind: model.GuestContainer}}},
		Services: []model.Service{{DeviceID: "wiki", Port: 8080, Inner: 80}, {DeviceID: "wiki", Port: 2222, Inner: 22}}}
	svcs := []store.Service{{ID: 1, DeviceID: "wiki", Port: 8080, Source: store.ServiceScan}, {ID: 2, DeviceID: "wiki", Name: "wiki.example.com", Port: 443, Source: store.ServiceName}}
	f := New(st, svcs)
	for backend, want := range map[string]int64{"http://wiki:80": 1, "http://wiki": 1, "http://10.0.0.5:8080": 0, "http://wiki:3000": 0, "http://wiki:22": 0, "https://wiki": 0} {
		dev, svc := f.Route(model.Route{Backend: backend, DeviceID: "host"})
		got := int64(0)
		if svc != nil {
			got = svc.ID
		}
		if got != want || dev == "" {
			t.Errorf("%s leads to %q, service %d, want %d", backend, dev, got, want)
		}
	}
}
