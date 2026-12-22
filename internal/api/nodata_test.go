package api

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// What a source reported is marked once it hasn't answered twice in a row, and not before (decision 0115).
func TestNoDataWhenASourceStopsAnswering(t *testing.T) {
	st, next := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	ctx := context.Background()
	marked := func() (n int, links int) {
		_, body := do(t, nil, "GET", srv.URL+"/api/topology", "")
		top := decode[Topology](t, body)
		for _, x := range top.Nodes {
			if x.NoData == nil {
				continue
			}
			n++
			if x.NoData.Source != "swos" || !slices.Contains(x.Sources, "swos") || !x.NoData.Since.Equal(t0) {
				t.Errorf("%s: %+v, sources %v", x.Name, x.NoData, x.Sources)
			}
			_, body := do(t, nil, "GET", srv.URL+"/api/devices/"+x.ID, "")
			if d := decode[DeviceDetail](t, body); d.NoData == nil {
				t.Errorf("%s: marked on the map, not on its page", x.Name)
			}
		}
		for _, l := range top.Links {
			if l.NoData != nil {
				links++
			}
		}
		return n, links
	}
	for i, c := range []struct{ ok, want bool }{{true, false}, {false, false}, {false, true}, {true, false}} {
		at := t0.Add(time.Duration(i+1) * time.Minute)
		if _, err := st.SaveCycle(ctx, next, nil, []store.Run{{Collector: "swos", Started: at, Finished: at, OK: c.ok}}); err != nil {
			t.Fatal(err)
		}
		if n, links := marked(); (n > 0) != c.want || (links > 0) != c.want {
			t.Errorf("run %d: %d devices and %d cables without data, want any: %v", i, n, links, c.want)
		}
	}
}

// Nothing discovers a cable added by hand: it is down when a port it is plugged into has no link (decision 0115).
func TestManualCableFollowsItsPorts(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Trigger: func() {}})
	ctx := context.Background()
	state, err := st.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A discovered device with two ports.
	ports := map[string][]string{}
	var dev string
	for _, x := range state.Interfaces {
		if x.Kind.IsPhysical() && x.Name != "" {
			if ports[x.DeviceID] = append(ports[x.DeviceID], x.Name); len(ports[x.DeviceID]) == 2 && dev == "" {
				dev = x.DeviceID
			}
		}
	}
	resp, body := do(t, nil, "POST", srv.URL+"/api/devices", `{"name": "desk switch", "kind": "unmanaged", "ports": 5}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add device: %d %s", resp.StatusCode, body)
	}
	desk := decode[struct{ ID string }](t, body).ID
	resp, body = do(t, nil, "POST", srv.URL+"/api/links", `{"a": {"device_id": "`+desk+`", "interface": "Port1"}, "b": {"device_id": "`+dev+`", "interface": "`+ports[dev][0]+`"}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("add cable: %d %s", resp.StatusCode, body)
	}
	id := decode[struct{ ID string }](t, body).ID
	for _, c := range []struct {
		name        string
		first, rest bool
		want        string
	}{
		{"its port has a link", true, true, "up"},
		{"its port has none, others do", false, true, "down"},
		{"no port has one: the source may not report links", false, false, "up"},
	} {
		if state, err = st.LoadState(ctx); err != nil {
			t.Fatal(err)
		}
		for i := range state.Interfaces {
			if x := &state.Interfaces[i]; x.DeviceID == dev && x.Kind.IsPhysical() {
				x.OperUp = c.rest
				if x.Name == ports[dev][0] {
					x.OperUp = c.first
				}
			}
		}
		if _, err := st.SaveCycle(ctx, state, nil, nil); err != nil {
			t.Fatal(err)
		}
		_, body := do(t, nil, "GET", srv.URL+"/api/devices/"+desk, "")
		links := decode[DeviceDetail](t, body).Links
		if len(links) != 1 || links[0].ID != id || links[0].Source != model.LinkManual || links[0].Status != c.want {
			t.Errorf("%s: %+v, want %s", c.name, links, c.want)
		}
	}
	// What is stored doesn't change.
	if state, err = st.LoadState(ctx); err != nil {
		t.Fatal(err)
	}
	for _, l := range state.Links {
		if l.ID == id && l.Status != "up" {
			t.Errorf("stored status %q", l.Status)
		}
	}
}
