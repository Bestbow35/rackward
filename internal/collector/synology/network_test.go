package synology

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
)

// Synthetic system information, including a bridge that carries eth1's MAC.
const systemNetwork = `{"success":true,"data":{"nif":[
	{"id":"eth1","mac":"02-00-00-00-22-02","addr":"10.0.0.22","status":"connected","unused":"drop me"},
	{"id":"eth0","mac":"02-00-00-00-22-01","addr":"0.0.0.0","status":"disconnected"},
	{"id":"ovs_eth1","mac":"02-00-00-00-22-02"}
]}}`

func TestSystemNetworkFetch(t *testing.T) {
	const empty = `{"success":true,"data":{"hostname":"nas-02","interfaces":[]}}`
	for _, tc := range []struct {
		name, network              string
		unlisted, denied, wantRead bool
		wantPorts                  int
	}{
		{"normal", "", false, false, false, 2},
		{"case", `{"success":true,"data":{"interfaces":[{"id":"eth1","type":" LAN ","mac":"02-00-00-00-22-03"}]}}`, false, false, false, 1},
		{"bond", `{"success":true,"data":{"interfaces":[{"id":"bond0","type":"bond"},{"id":"eth1","type":"lan","mac":"02-00-00-00-22-02"}]}}`, false, false, true, 3},
		{"Open vSwitch bond", `{"success":true,"data":{"interfaces":[{"id":"ovs_bond0","type":"ovsbond"},{"id":"eth1","type":"lan","mac":"02-00-00-00-22-02"}]}}`, false, false, true, 3},
		{"empty", empty, false, false, true, 2},
		{"malformed", `{"success":true,"data":{"interfaces":{}}}`, false, false, true, 2},
		{"not advertised", empty, true, false, false, 0},
		{"permission denied", empty, false, true, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := load(t)
			if !tc.unlisted {
				raw[FileAPIs] = []byte(strings.Replace(string(raw[FileAPIs]), `"SYNO.API.Auth"`,
					`"SYNO.Core.System":{"minVersion":1,"maxVersion":3,"path":"entry.cgi"},"SYNO.API.Auth"`, 1))
			}
			if tc.network != "" {
				raw[FileNetwork] = []byte(tc.network)
			}
			raw[FileSystemNetwork] = []byte(systemNetwork)
			f := &fake{loginOK: true, raw: raw}
			if tc.denied {
				f.deny = map[string]int{"SYNO.Core.System": 105}
			}
			srv := f.server(t)
			c, err := New(config.Synology{Common: config.Common{Name: "nas-02", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Fetch(collector.WithHealth(context.Background(), func(string) bool { return true }))
			if err != nil {
				t.Fatal(err)
			}
			if len(f.posts) != 1 || f.logouts != 1 || slices.Contains(f.gets, "SYNO.Core.System info") != tc.wantRead {
				t.Fatalf("posts %v, reads %v, logouts %d", f.posts, f.gets, f.logouts)
			}
			if (got[FileSystemNetwork] != nil) != (tc.wantRead && !tc.denied) {
				t.Fatal("wrong raw capture")
			}
			s, err := Parse("nas-02", got)
			if err != nil {
				t.Fatal(err)
			}
			if len(s.Interfaces) != tc.wantPorts || len(s.Storage) != 6 || len(s.HealthRead) != 1 {
				t.Fatalf("ports %v, storage %d, health %v", s.Interfaces, len(s.Storage), s.HealthRead)
			}
			if tc.denied && !strings.Contains(string(got[FileMissing]), "SYNO.Core.System: DSM error 105") {
				t.Fatalf("missing diagnostic %s", got[FileMissing])
			}
		})
	}
}

func TestSystemNetworkReplay(t *testing.T) {
	wire := WireType(FileSystemNetwork)
	if err := json.Unmarshal([]byte(systemNetwork), wire); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(wire)
	if err != nil || strings.Contains(string(b), "drop me") {
		t.Fatalf("wire type: %s %v", b, err)
	}
	raw := load(t)
	raw[FileSystemNetwork] = b
	raw[FileNetwork] = []byte(`{"success":true,"data":{"hostname":"nas-02","interfaces":[
		{"id":"ovs_eth1","type":"lan","mac":"02-00-00-00-22-02"},
		{"id":"eth0","type":"lan","mac":"00:00:00:00:00:00"}
	]}}`)
	s, err := Parse("nas-02", raw)
	if err != nil {
		t.Fatal(err)
	}
	if s.Devices[0].Name != "nas-02" || len(s.Interfaces) != 3 || s.Interfaces[0].MAC != "" || s.Interfaces[0].PortIndex != 0 ||
		s.Interfaces[1].MAC != "02:00:00:00:22:01" || s.Interfaces[1].OperUp || s.Interfaces[2].Label != "LAN 2" ||
		s.Interfaces[2].MAC != "02:00:00:00:22:02" || !s.Interfaces[2].OperUp || len(s.Addresses) != 1 || s.Addresses[0].IP != "10.0.0.22" {
		t.Fatalf("interfaces %+v, addresses %+v", s.Interfaces, s.Addresses)
	}
}

func TestSystemNetworkUnusable(t *testing.T) {
	raw := load(t)
	delete(raw, FileNetwork)
	for _, body := range []string{
		`{"success":true,"data":{"nif":{}}}`,
		`{"success":true,"data":{"nif":[
			{"id":"bond0","mac":"02:00:00:00:22:00"},
			{"id":"eth0.20","mac":"02:00:00:00:22:01"},
			{"id":"eth1","mac":"02:00:00:00:22:02"},
			{"id":"eth2","mac":"02-00-00-00-22-02"},
			{"id":"eth3","mac":"02:00:00:00:22:03"},
			{"id":"eth3","mac":"02:00:00:00:22:04"},
			{"id":"eth4","mac":"ff:ff:ff:ff:ff:ff"}
		]}}`,
	} {
		raw[FileSystemNetwork] = []byte(body)
		s, err := Parse("nas-02", raw)
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Interfaces) != 0 || len(s.Storage) != 6 || !strings.Contains(strings.Join(s.Warnings, " "), "SYNO.Core.System") {
			t.Fatalf("interfaces %+v, warnings %v", s.Interfaces, s.Warnings)
		}
	}
}

func TestNetworkPrecedence(t *testing.T) {
	raw := load(t)
	raw[FileSystemNetwork] = []byte(systemNetwork)
	for _, mac := range []string{"02:00:00:00:22:05", ""} {
		raw[FileNetwork] = []byte(`{"success":true,"data":{"interfaces":[
			{"id":"eth1","mac":"` + mac + `","ip":[{"address":"10.0.0.15","netmask":"255.255.255.0"}]}
		]}}`)
		s, err := Parse("nas-02", raw)
		if err != nil {
			t.Fatal(err)
		}
		wantPorts := 1
		wantMAC := mac
		if mac == "" {
			wantPorts, wantMAC = 2, "02:00:00:00:22:02"
		}
		if len(s.Interfaces) != wantPorts || s.Interfaces[wantPorts-1].MAC != wantMAC ||
			len(s.Addresses) != 1 || s.Addresses[0].IP != "10.0.0.15" || s.Addresses[0].PrefixLen != 24 {
			t.Fatalf("interfaces %+v, addresses %+v", s.Interfaces, s.Addresses)
		}
	}
}

// Both responses have the shape of the two ports on a DS918+ with Open vSwitch.
func TestSystemNetworkOVS(t *testing.T) {
	const first = `{"id":"ovs_eth0","type":"ovseth","mac":"02-00-00-00-22-01"}`
	const second = `{"id":"ovs_eth1","type":"ovseth","mac":"02-00-00-00-22-02"}`
	const active = `{"id":"ovs_eth0","type":"ovseth","mac":"02:00:00:00:22:01","status":"connected","speed":1000,"addr":"10.0.0.22","mask":"255.255.255.0"}`
	const inactive = `{"id":"ovs_eth1","type":"ovseth","mac":"02:00:00:00:22:02","status":"disconnected","speed":-1,"addr":"10.0.0.23"}`
	parseOVS := func(t *testing.T, primary, system string) *collector.Snapshot {
		t.Helper()
		raw := load(t)
		raw[FileNetwork] = []byte(`{"success":true,"data":{"interfaces":[` + primary + `]}}`)
		raw[FileSystemNetwork] = []byte(`{"success":true,"data":{"nif":[` + system + `]}}`)
		s, err := Parse("nas-02", raw)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := parseOVS(t, second+","+first, active+","+inactive)
	if len(s.Interfaces) != 2 || len(s.Addresses) != 1 || len(s.Storage) != 6 || len(s.HealthRead) != 1 {
		t.Fatalf("unexpected snapshot: %+v", s)
	}
	a, b := s.Interfaces[0], s.Interfaces[1]
	if a.Name != "eth0" || a.PortIndex != 1 || a.Label != "LAN 1" || !a.OperUp || a.SpeedMbps != 1000 || a.MAC != "02:00:00:00:22:01" ||
		!slices.Equal(a.Aliases, []string{"ovs_eth0"}) || b.Name != "eth1" || b.PortIndex != 2 || b.OperUp || b.SpeedMbps != 0 ||
		s.Addresses[0].Interface != "eth0" || s.Addresses[0].PrefixLen != 24 {
		t.Fatalf("ports %+v, addresses %+v", s.Interfaces, s.Addresses)
	}
	const bond = `,{"id":"ovs_bond0","type":"ovsbond","mac":"02:00:00:00:22:01"}`
	for _, tc := range []struct{ name, primary, system string }{
		{"missing", "", active},
		{"type", strings.Replace(first, "ovseth", "bridge", 1), active},
		{"other type", first, strings.Replace(active, "ovseth", "bridge", 1)},
		{"unknown state", first, strings.Replace(active, "connected", "unknown", 1)},
		{"different MAC", strings.Replace(first, "22-01", "22-02", 1), active},
		{"duplicate in Network", first + "," + first, active},
		{"duplicate in System", first, active + "," + active},
		{"bond", first + bond, active},
		{"system bond", first, active + bond},
		{"vlan", strings.Replace(first, "eth0", "eth0.10", 1), strings.Replace(active, "eth0", "eth0.10", 1)},
		{"physical record", first, active + `,{"id":"eth0"}`},
		{"other physical record", first + `,{"id":"eth0"}`, active},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := parseOVS(t, tc.primary, tc.system)
			for _, p := range got.Interfaces {
				if p.MAC != "" || len(p.Aliases) > 0 {
					t.Fatalf("ambiguous port %+v", p)
				}
			}
		})
	}
}
