package api

import (
	"slices"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestUnchecked(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	st := &diff.State{}
	add := func(id, parent string, kind model.GuestKind, note string, seen time.Duration, ports ...int) *diff.Device {
		st.Devices = append(st.Devices, diff.Device{Device: model.Device{ID: id, Name: id, ParentID: parent, GuestKind: kind,
			Status: model.StatusUp, PortNote: note}, Present: true, FirstSeen: now.Add(-seen)})
		for _, p := range ports {
			st.Services = append(st.Services, model.Service{DeviceID: id, Port: p})
		}
		return &st.Devices[len(st.Devices)-1]
	}
	const ct, old = model.GuestContainer, time.Hour
	add("docker", "", "", "", old)
	add("edge", "", "", "", old) // a host without a known address
	add("nas", "", "", "", old)
	st.Addresses = append(st.Addresses, model.Address{DeviceID: "docker", IP: "10.0.0.30"},
		model.Address{DeviceID: "nas", IP: "10.0.0.20"}, model.Address{DeviceID: "lan", IP: "10.0.0.53"})
	add("checked", "docker", ct, "", old, 3000)
	add("silent", "docker", ct, "", old, 9000, 8080)
	add("new", "docker", ct, "", time.Minute, 7000)
	add("hostnet", "docker", ct, model.PortNoteHostNetwork, old)
	add("behind-vpn", "docker", ct, model.PortNoteShares+"vpn", old)
	add("db", "docker", ct, model.PortNoteNone, old)
	add("lan", "docker", ct, model.PortNoteNone, old) // an address of its own: the usual ports are tried
	add("remote", "edge", ct, "", old, 80)
	add("plain", "nas", ct, "", old)
	add("package", "nas", model.GuestApp, "", old) // most NAS packages have no port
	add("app", "nas", model.GuestApp, "", old, 30000)
	add("stopped", "docker", ct, model.PortNoteNone, old).Status = model.StatusDown
	add("gone", "docker", ct, model.PortNoteNone, old).Present = false
	svcs := []store.Service{{DeviceID: "checked", Port: 3000}}

	want := []string{"behind-vpn shares", "db no_ports", "hostnet host_network", "lan no_answer", "silent no_answer",
		"remote no_address", "app no_answer", "plain unknown"}
	var got []string
	for _, u := range unchecked(st, svcs, nil, nil, true, now) {
		got = append(got, u.Name+" "+u.Reason)
		if u.Name == "behind-vpn" && (u.With != "vpn" || u.HostName != "docker") {
			t.Errorf("behind-vpn = %+v", u)
		}
		if u.Name == "silent" && !slices.Equal(u.Ports, []int{8080, 9000}) {
			t.Errorf("silent = %+v", u)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("unchecked:\n got %q\nwant %q", got, want)
	}
	// Discovery off: nothing was tried, so nothing is said about answers.
	for _, u := range unchecked(st, svcs, nil, nil, false, now) {
		if u.Reason == "no_answer" {
			t.Errorf("discovery off: %+v", u)
		}
	}
}
