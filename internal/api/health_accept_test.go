package api

import (
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Accept a share on one Proxmox server: it counts on the other of its cluster too, and is no problem any more (decision 0190).
func TestAcceptHealthOverTheAPI(t *testing.T) {
	st, state := labStore(t)
	now := time.Now().UTC()
	dev := func(id, src string) {
		state.Devices = append(state.Devices, diff.Device{Device: model.Device{ID: id, Name: id, Kind: model.KindServer, Source: "proxmox",
			Sources: []string{src}}, CorrelateID: src + "/" + id, Present: true, FirstSeen: now, LastSeen: now})
		state.Health = append(state.Health, diff.HealthItem{Since: now, ReadAt: now, Health: model.Health{DeviceID: id, Kind: model.HealthStorage, Name: "backup-nas",
			Status: model.HealthDegraded, Reasons: []string{"not active"}, Source: "proxmox", Detail: map[string]any{"shared": true}}})
	}
	dev("node-a", "pve")
	dev("node-b", "pve")
	dev("alone", "other")
	state.Health = append(state.Health, diff.HealthItem{Since: now, ReadAt: now, Health: model.Health{DeviceID: "node-a", Kind: model.HealthBackup, Name: "vzdump",
		Status: model.HealthDegraded, Source: "proxmox"}})
	if _, err := st.SaveCycle(t.Context(), state, nil, nil); err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	put := func(body string, want int) {
		t.Helper()
		if r, b := do(t, nil, "PUT", srv.URL+"/api/health/accepted", body); r.StatusCode != want {
			t.Fatalf("%s: %d, want %d: %s", body, r.StatusCode, want, b)
		}
	}
	list := func() map[string]HealthDTO {
		t.Helper()
		_, b := do(t, nil, "GET", srv.URL+"/api/health?kind=storage", "")
		out := map[string]HealthDTO{}
		for _, h := range decode[HealthList](t, b).Items {
			if h.Name == "backup-nas" {
				out[h.DeviceID] = h
			}
		}
		return out
	}
	put(`{"device_id":"node-a","kind":"storage","name":"gone","accepted":true}`, 404)
	put(`{"device_id":"node-a","kind":"backup","name":"vzdump","accepted":true}`, 400)
	put(`{"device_id":"node-a","kind":"storage","name":"backup-nas","accepted":true,"note":"`+strings.Repeat("x", 501)+`"}`, 400)
	put(`{"device_id":"node-a","kind":"storage","name":"backup-nas","accepted":true,"note":" once a week "}`, 204)
	got := list()
	for _, id := range []string{"node-a", "node-b"} {
		if h := got[id]; h.Status != model.HealthOK || h.Was != model.HealthDegraded || h.Accepted == nil || h.Accepted.Note != "once a week" || h.Accepted.Lapsed {
			t.Errorf("%s: %+v", id, h)
		}
	}
	if h := got["alone"]; h.Status != model.HealthDegraded || h.Accepted != nil {
		t.Errorf("a storage of another source: %+v", h)
	}
	put(`{"device_id":"node-b","kind":"storage","name":"backup-nas","accepted":false}`, 204)
	for id, h := range list() {
		if h.Status != model.HealthDegraded || h.Was != "" || h.Accepted != nil {
			t.Errorf("taken back, %s: %+v", id, h)
		}
	}
}
