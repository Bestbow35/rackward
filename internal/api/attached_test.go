package api

import (
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// A USB printer is on the map joined to the machine it is plugged into, which
// isn't a cable: not a link, not in an export, not in the metrics.
func TestAttached(t *testing.T) {
	dev := func(id, name string, kind model.DeviceKind, present bool, host string) diff.Device {
		return diff.Device{Device: model.Device{ID: id, Name: name, Kind: kind, Status: model.StatusUp, AttachedID: host}, Present: present}
	}
	lab := func(pair bool) *diff.State {
		on := func(host string) string {
			if pair {
				return host
			}
			return ""
		}
		vm := dev("vm", "vm-01", model.KindServer, true, "")
		vm.GuestKind = model.GuestLXC
		return &diff.State{Devices: []diff.Device{
			// The machine was only ever found by its address: a client.
			dev("host", "box-01", model.KindClient, true, ""),
			dev("prn", "Printer-b", model.KindOther, true, on("host")),
			dev("prn2", "printer-a", model.KindOther, true, on("host")),
			dev("lost", "printer-lost", model.KindOther, true, on("deleted")),
			dev("onvm", "printer-vm", model.KindOther, true, on("vm")), vm,
			// Gone: neither it nor its machine is pulled onto the map.
			dev("old", "printer-old", model.KindOther, false, on("spare")),
			dev("spare", "spare-01", model.KindClient, true, ""),
			dev("prn3", "printer-c", model.KindOther, true, on("dead")),
			dev("dead", "dead-01", model.KindServer, false, ""),
		}}
	}
	serve := func(st *diff.State) string {
		return apiServer(t, Deps{Data: wifiData{st: st}, Auth: AuthConfig{Mode: AuthNone}}).URL
	}
	u := serve(lab(true))
	get := func(u, path string) string {
		t.Helper()
		resp, body := do(t, nil, "GET", u+path, "")
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, body)
		}
		return body
	}

	topo := decode[Topology](t, get(u, "/api/topology"))
	a := AttachedDTO{DeviceID: "prn2", DeviceName: "printer-a", HostID: "host", HostName: "box-01", Type: "usb"}
	b := AttachedDTO{DeviceID: "prn", DeviceName: "Printer-b", HostID: "host", HostName: "box-01", Type: "usb"}
	if want := []AttachedDTO{a, b}; !reflect.DeepEqual(topo.Attached, want) {
		t.Errorf("on the map: %+v, want %+v", topo.Attached, want)
	}
	shown := map[string]bool{}
	for _, n := range topo.Nodes {
		shown[n.ID] = true
	}
	for id, want := range map[string]bool{"host": true, "prn": true, "prn2": true, "lost": true, "onvm": true,
		"prn3": true, "vm": false, "old": false, "spare": false, "dead": false} {
		if shown[id] != want {
			t.Errorf("%s on the map: %v, want %v", id, shown[id], want)
		}
	}
	if len(topo.Links) != 0 {
		t.Errorf("USB made a cable: %+v", topo.Links)
	}

	detail := func(id string) []AttachedDTO {
		return decode[DeviceDetail](t, get(u, "/api/devices/"+id)).Attached
	}
	if got := detail("host"); !reflect.DeepEqual(got, []AttachedDTO{a, b}) {
		t.Errorf("machine: %+v", got)
	}
	if got := detail("prn"); !reflect.DeepEqual(got, []AttachedDTO{b}) {
		t.Errorf("printer: %+v", got)
	}
	for _, id := range []string{"lost", "onvm", "vm"} {
		if got := detail(id); got == nil || len(got) != 0 {
			t.Errorf("%s: %#v", id, got)
		}
	}

	plain := serve(lab(false))
	if body := get(plain, "/api/topology"); !strings.Contains(body, `"attached":[]`) {
		t.Errorf("no pairs: %s", body)
	}
	for _, path := range []string{"/api/devices.csv", "/api/devices.md", "/api/portmap?format=csv", "/api/portmap?format=cables"} {
		// The Markdown export says when it was made.
		undated := func(u string) string {
			lines := strings.Split(get(u, path), "\n")
			for i, l := range lines {
				if strings.Contains(l, time.Now().UTC().Format("2006-01-02")) {
					lines[i] = ""
				}
			}
			return strings.Join(lines, "\n")
		}
		if with, without := undated(u), undated(plain); with != without {
			t.Errorf("%s changed:\n%s\nwithout:\n%s", path, with, without)
		}
	}
	metricsOf := func(st *diff.State) string {
		s := &server{data: metricsData{summaryData: summaryData{st}}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		return scrape(t, s, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	}
	if with, without := metricsOf(lab(true)), metricsOf(lab(false)); with != without {
		t.Errorf("metrics changed:\n%s\nwithout:\n%s", with, without)
	}
}
