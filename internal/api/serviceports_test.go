package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestAddServicePort(t *testing.T) {
	ctx := context.Background()
	st, state := labStore(t)
	guest := ""
	for _, d := range state.Devices {
		if d.GuestID == "100" {
			guest = d.ID
		}
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	add := func(dev string, port int) (*http.Response, string) {
		t.Helper()
		return do(t, nil, "POST", srv.URL+"/api/services", fmt.Sprintf(`{"device_id":%q,"port":%d}`, dev, port))
	}
	for _, bad := range []struct {
		dev        string
		port, want int
	}{{guest, 0, 400}, {guest, 70000, 400}, {"dev_nobody", 80, 404}} {
		if resp, body := add(bad.dev, bad.port); resp.StatusCode != bad.want {
			t.Errorf("%+v: %d %s", bad, resp.StatusCode, body)
		}
	}
	if resp, body := add(guest, 8123); resp.StatusCode != 201 {
		t.Fatalf("add: %d %s", resp.StatusCode, body)
	}
	_, body := do(t, nil, "GET", srv.URL+"/api/devices/"+guest, "")
	if d := decode[DeviceDetail](t, body); !d.CanAddPort || len(d.AddedPorts) != 1 || d.AddedPorts[0] != (AddedPortDTO{Port: 8123, Looking: true}) {
		t.Errorf("device = %v %+v", d.CanAddPort, d.AddedPorts)
	}

	// Found: a service like any other, and it can't be added twice.
	if _, err := st.SaveDiscovered(ctx, []store.Discovered{{DeviceID: guest, Name: "HTTP :8123", Port: 8123, Protocol: "http",
		Kind: "http", Target: "http://10.0.2.18:8123/"}}, time.Now(), 60, 5); err != nil {
		t.Fatal(err)
	}
	_, body = do(t, nil, "GET", srv.URL+"/api/devices/"+guest, "")
	if d := decode[DeviceDetail](t, body); len(d.AddedPorts) != 0 || len(d.Services) != 1 {
		t.Errorf("found: added = %+v, services = %+v", d.AddedPorts, d.Services)
	}
	if resp, body := add(guest, 8123); resp.StatusCode != 409 || !strings.Contains(body, "already checked") {
		t.Errorf("twice: %d %s", resp.StatusCode, body)
	}

	// Removing one that nothing answered at.
	if resp, _ := add(guest, 9000); resp.StatusCode != 201 {
		t.Fatal(resp.Status)
	}
	del := srv.URL + "/api/services/ports/" + guest + "/9000"
	if resp, body := do(t, nil, "DELETE", del, ""); resp.StatusCode != 200 {
		t.Errorf("remove: %d %s", resp.StatusCode, body)
	}
	if resp, _ := do(t, nil, "DELETE", del, ""); resp.StatusCode != 404 {
		t.Errorf("remove twice: %d", resp.StatusCode)
	}

	// Discovery off: nothing would look, so it says so.
	off := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, DiscoverOff: true})
	if resp, _ := do(t, nil, "POST", off.URL+"/api/services", fmt.Sprintf(`{"device_id":%q,"port":9000}`, guest)); resp.StatusCode != 409 {
		t.Errorf("discovery off: %d", resp.StatusCode)
	}
}

func TestPortRefused(t *testing.T) {
	st := &diff.State{Addresses: []model.Address{{DeviceID: "host", IP: "10.0.0.30"}},
		Services: []model.Service{{DeviceID: "web", Port: 8080}}}
	dev := func(id, parent string, status model.Status) {
		d := diff.Device{Device: model.Device{ID: id, Name: id, ParentID: parent, Status: status}, Present: true}
		if parent != "" {
			d.GuestKind = model.GuestContainer
		}
		st.Devices = append(st.Devices, d)
	}
	dev("host", "", model.StatusUp)
	dev("edge", "", model.StatusUp) // no address known
	dev("web", "host", model.StatusUp)
	dev("smart-home", "host", model.StatusUp)
	dev("remote", "edge", model.StatusUp)
	dev("stopped", "host", model.StatusDown)
	byHand := []store.ServicePort{{DeviceID: "web", Port: 9000}}
	for _, tc := range []struct {
		dev  string
		port int
		want string // part of the reason; "" = allowed
	}{
		{"smart-home", 8123, ""}, {"stopped", 8123, ""}, {"host", 9100, ""},
		{"smart-home", 8080, "belongs to web"}, {"smart-home", 9000, "belongs to web"},
		{"remote", 80, "doesn't know an IPv4 address"}, {"edge", 80, "doesn't know an IPv4 address"},
	} {
		for i := range st.Devices {
			if st.Devices[i].ID != tc.dev {
				continue
			}
			got := portRefused(st, &st.Devices[i], nil, byHand, tc.port)
			if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
				t.Errorf("%s:%d = %q, want %q", tc.dev, tc.port, got, tc.want)
			}
		}
	}
	// What was just added is looked at, then it's said that nothing answered.
	now := time.Now()
	for age, want := range map[time.Duration]string{0: "looking", time.Hour: "no_answer"} {
		ok := false
		for _, u := range unchecked(st, nil, []store.ServicePort{{DeviceID: "smart-home", Port: 8123, Added: now.Add(-age)}}, nil, true, now) {
			ok = ok || (u.Name == "smart-home" && u.Reason == want && len(u.Added) == 1)
		}
		if !ok {
			t.Errorf("added %s ago: not %s", age, want)
		}
	}
	// One whose service was removed by hand is said there, not here.
	for _, u := range unchecked(st, nil, nil, []store.RemovedService{{DeviceID: "smart-home", Port: 8123}}, true, now) {
		if u.DeviceID == "smart-home" {
			t.Errorf("removed by hand and still listed: %+v", u)
		}
	}
}
