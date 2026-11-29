package api

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/model"
)

func TestHealthEndpoints(t *testing.T) {
	st, next := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	if len(next.Health) == 0 {
		t.Fatal("the recorded lab has no health")
	}
	host := next.Health[0].DeviceID

	_, body := do(t, nil, "GET", srv.URL+"/api/health", "")
	list := decode[HealthList](t, body)
	if len(list.Items) != len(next.Health) || list.Counts.OK != len(next.Health) || list.Counts.Status != model.HealthOK {
		t.Errorf("items %d, counts %+v (want %d ok)", len(list.Items), list.Counts, len(next.Health))
	}
	for _, h := range list.Items {
		if h.DeviceName == "" || h.DeviceName == h.DeviceID || h.Summary != "ok" || h.ReadAt.IsZero() {
			t.Errorf("item %+v", h)
		}
	}
	if list.Items[0].Kind != model.HealthPool {
		t.Errorf("pools first, got %s", list.Items[0].Kind)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/health?status=degraded", "")
	if l := decode[HealthList](t, body); len(l.Items) != 0 || l.Counts.OK != len(next.Health) {
		t.Errorf("status filter: %d items, counts %+v", len(l.Items), l.Counts)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/health?kind=disk", "")
	if l := decode[HealthList](t, body); len(l.Items) != 10 || l.Items[0].Name != "sda" || l.Items[9].Name != "sdk" {
		t.Errorf("disks: %d, first %+v", len(l.Items), l.Items)
	}

	_, body = do(t, nil, "GET", srv.URL+"/api/devices/"+host, "")
	d := decode[DeviceDetail](t, body)
	if len(d.Health) != len(next.Health) || d.HealthBadge == nil || d.HealthBadge.OK != len(next.Health) {
		t.Errorf("device health %d, badge %+v", len(d.Health), d.HealthBadge)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/topology", "")
	for _, n := range decode[Topology](t, body).Nodes {
		if (n.ID == host) != (n.Health != nil) {
			t.Errorf("node %s health badge %+v", n.Name, n.Health)
		}
	}
}
