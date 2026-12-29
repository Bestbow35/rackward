package api

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestNASPortsAPI(t *testing.T) {
	st, state := labStore(t)
	const id = "dev_nas"
	state.Devices = append(state.Devices, diff.Device{
		Device:  model.Device{ID: id, Kind: model.KindNAS, Source: "synology", Serial: "NAS-01"},
		Present: true, FirstSeen: t0, LastSeen: t0,
	})
	if _, err := st.SaveCycle(context.Background(), state, nil, nil); err != nil {
		t.Fatal(err)
	}
	var scans atomic.Int32
	var sink auditSink
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}, Audit: sink.record, Trigger: func() { scans.Add(1) }})
	base := srv.URL + "/api/devices/"
	put := func(device, body string, want int) {
		t.Helper()
		resp, out := do(t, nil, "PUT", base+device+"/nas-ports", body)
		if resp.StatusCode != want {
			t.Fatalf("PUT %s: %d %s, want %d", body, resp.StatusCode, out, want)
		}
	}
	const save = `{"serial":"NAS-01","ports":[{"mac":"02-00-00-00-00-AA","port":2}]}`
	put(id, save, http.StatusNoContent)
	_, body := do(t, nil, "GET", base+id, "")
	ports := decode[DeviceDetail](t, body).NASPorts
	if len(ports) != 1 || ports[0].Port != 2 || ports[0].MAC != "02:00:00:00:00:aa" {
		t.Fatalf("confirmed ports: %+v", ports)
	}
	events := sink.all()
	if len(events) != 1 || events[0].DeviceID != id || events[0].Outcome != model.OutcomeSuccess ||
		!strings.Contains(events[0].Message, "NAS ports") || strings.Contains(events[0].Message, "NAS-01") {
		t.Fatalf("audit: %+v", events)
	}
	for _, bad := range []string{
		`{"serial":"NAS-01"}`, `{"serial":"NAS-01","ports":null}`, `{"ports":[]}`,
		`{"serial":"NAS-01","ports":[{"mac":"bad","port":1}]}`,
		`{"serial":"NAS-01","ports":[],"switch":"sw-core"}`,
	} {
		put(id, bad, http.StatusBadRequest)
	}
	put("dev_missing", save, http.StatusNotFound)
	put(state.Devices[0].ID, save, http.StatusBadRequest)
	put(id, `{"serial":"NAS-02","ports":[]}`, http.StatusConflict)
	put(id, `{"serial":"NAS-01","ports":[]}`, http.StatusNoContent)
	_, body = do(t, nil, "GET", base+id, "")
	if strings.Contains(body, `"nas_ports"`) || scans.Load() != 2 {
		t.Errorf("expected no assignment and two scans, got %d scans and %s", scans.Load(), body)
	}
}

func TestNASPortDoesNotReportLinkState(t *testing.T) {
	st := &diff.State{
		Devices: []diff.Device{{Device: model.Device{ID: "nas", Source: "synology"}, Present: true}},
		Interfaces: []model.Interface{
			{DeviceID: "nas", Name: "eth0", Kind: model.IfEthernet, Source: "synology", OperUp: true},
			{DeviceID: "nas", Name: "eth1", Kind: model.IfEthernet, Source: model.SourceNASPort},
		},
	}
	ix := newIndex(st)
	if ix.dark(model.Endpoint{DeviceID: "nas", Interface: "eth1"}) {
		t.Error("a confirmed card has no link-state evidence of its own")
	}
	st.Interfaces[0].OperUp, st.Interfaces[1].OperUp = false, true
	if ix.portsTell("nas") {
		t.Error("a MAC table observation does not mean DSM reports link states")
	}
}
