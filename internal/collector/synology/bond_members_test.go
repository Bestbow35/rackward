package synology

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

// Synthetic DS1019+ responses from issue 147. Only the bond list names the two ports.
const bondOnlyNetwork = `{"success":true,"data":{"interfaces":[
	{"id":"bond0","type":"bond","mac":"02:00:00:00:22:01","ip":[{"address":"10.0.0.22","netmask":"255.255.255.0"}]}]}}`
const bondOnlySystem = `{"success":true,"data":{"nif":[{"id":"bond0","status":"connected"}]}}`
const bondList = `{"success":true,"data":[
	{"ifname":"bond0","type":"bond","mode":"802.3ad","status":"connected","speed":2000,"slaves":[
		{"ifname":"eth0","type":"lan","status":"connected","speed":1000,"max_supported_speed":1000},
		{"ifname":"eth1","type":"lan","status":"connected","speed":1000,"max_supported_speed":1000}]}]}`

func TestBondFetch(t *testing.T) {
	const api = "SYNO.Core.Network.Bond"
	for _, tc := range []struct {
		name, network            string
		listed, denied, wantRead bool
	}{
		{"bond only", bondOnlyNetwork, true, false, true},
		{"ordinary LAN", "", true, false, false},
		{"no ports", `{"success":true,"data":{"interfaces":[]}}`, true, false, false},
		{"unlisted", bondOnlyNetwork, false, false, false},
		{"discovery failed", bondOnlyNetwork, false, false, false},
		{"denied", bondOnlyNetwork, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := load(t)
			if tc.name == "discovery failed" {
				raw[FileAPIs] = []byte(`{"success":false}`)
			}
			if tc.listed {
				raw[FileAPIs] = []byte(strings.Replace(string(raw[FileAPIs]), `"SYNO.API.Auth"`,
					`"SYNO.Core.Network.Bond":{"path":"entry.cgi","minVersion":1,"maxVersion":2},"SYNO.API.Auth"`, 1))
			}
			if tc.network != "" {
				raw[FileNetwork] = []byte(tc.network)
			}
			raw[FileBonds] = []byte(bondList)
			f := &fake{loginOK: true, raw: raw}
			if tc.denied {
				f.deny = map[string]int{api: 105}
			}
			srv := f.server(t)
			c, err := New(config.Synology{Common: config.Common{Name: "nas-02", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			s, err := c.Collect(collector.WithHealth(context.Background(), nil))
			if err != nil {
				t.Fatal(err)
			}
			reads := 0
			for _, request := range f.gets {
				if request == api+" list" {
					reads++
				}
			}
			if len(f.posts) != 1 || f.logouts != 1 || reads > 1 || (reads == 1) != tc.wantRead {
				t.Fatalf("posts %v, reads %v, logouts %d", f.posts, f.gets, f.logouts)
			}
			if len(s.Storage) != 6 || len(s.HealthRead) != 1 {
				t.Fatalf("storage %d, health %v", len(s.Storage), s.HealthRead)
			}
			warnings := strings.Join(s.Warnings, " ")
			if tc.denied && (!strings.Contains(warnings, api+": DSM error 105") ||
				len(s.Interfaces) != 1 || s.Interfaces[0].Name != "bond0" || !s.Interfaces[0].OperUp) {
				t.Errorf("interfaces %+v, warnings %s", s.Interfaces, warnings)
			}
			if tc.wantRead && !tc.denied && (len(s.Interfaces) != 3 || strings.Contains(warnings, "no physical port MAC")) {
				t.Fatalf("interfaces %+v, warnings %s", s.Interfaces, warnings)
			}
		})
	}
}

func TestBondIdentity(t *testing.T) {
	const addr = "02:00:00:00:22:01"
	const row = `{"id":"bond0","type":"bond","mac":"02-00-00-00-22-01"}`
	for _, tc := range []struct{ name, system, want string }{
		{"matching", row, addr},
		{"missing", "", ""},
		{"competing MAC", strings.Replace(row, "22-01", "22-02", 1), ""},
		{"bridge", strings.Replace(row, `"type":"bond"`, `"type":"bridge"`, 1), ""},
		{"repeated name", row + "," + row, ""},
		{"also on VLAN", row + `,{"id":"bond0.20","mac":"02:00:00:00:22:01"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := load(t)
			raw[FileNetwork], raw[FileBonds] = []byte(bondOnlyNetwork), []byte(bondList)
			raw[FileSystemNetwork] = []byte(`{"success":true,"data":{"nif":[` + tc.system + `]}}`)
			s, err := Parse("storage", raw)
			if err != nil {
				t.Fatal(err)
			}
			if len(s.Interfaces) != 3 || s.Interfaces[0].MAC != tc.want || s.Interfaces[1].MAC != "" || s.Interfaces[2].MAC != "" {
				t.Fatalf("group and members %+v", s.Interfaces)
			}
		})
	}
}

func TestBondIdentityRequiresCompleteAggregation(t *testing.T) {
	for name, modify := range map[string]func(collector.Raw){
		"active backup": func(raw collector.Raw) {
			raw[FileBonds] = []byte(strings.Replace(bondList, "802.3ad", "active-backup", 1))
		},
		"bridge": func(raw collector.Raw) {
			raw[FileNetwork] = []byte(strings.Replace(bondOnlyNetwork, `"type":"bond"`, `"type":"bridge"`, 1))
		},
		"partial": func(raw collector.Raw) {
			raw[FileBonds] = []byte(strings.Replace(bondList, `"slaves":[`, `"slaves":[{"ifname":"eth2","type":"lan","status":"unknown"},`, 1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			raw := load(t)
			raw[FileNetwork], raw[FileBonds] = []byte(bondOnlyNetwork), []byte(bondList)
			raw[FileSystemNetwork] = []byte(`{"success":true,"data":{"nif":[{"id":"bond0","type":"bond","mac":"02:00:00:00:22:01"}]}}`)
			modify(raw)
			s, err := Parse("storage", raw)
			if err != nil {
				t.Fatal(err)
			}
			if s.Interfaces[0].MAC != "" {
				t.Fatalf("unreliable group identity: %+v", s.Interfaces)
			}
		})
	}
}

func TestBondMembers(t *testing.T) {
	wire := WireType(FileBonds)
	if err := json.Unmarshal([]byte(bondList), wire); err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(wire)
	if err != nil || strings.Contains(string(b), "max_supported_speed") {
		t.Fatalf("wire type: %s %v", b, err)
	}
	raw := load(t)
	raw[FileNetwork], raw[FileSystemNetwork], raw[FileBonds] = []byte(bondOnlyNetwork), []byte(bondOnlySystem), b
	s, err := Parse("nas-02", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Interfaces) != 3 || len(s.Addresses) != 1 || s.Addresses[0].Interface != "bond0" ||
		strings.Contains(strings.Join(s.Warnings, " "), "no unique physical port MAC") {
		t.Fatalf("interfaces %+v, addresses %+v, warnings %v", s.Interfaces, s.Addresses, s.Warnings)
	}
	if b := s.Interfaces[0]; b.Name != "bond0" || b.Kind != model.IfBond || b.PortIndex != 0 || !b.OperUp || b.SpeedMbps != 2000 {
		t.Fatalf("bond %+v", b)
	}
	for i, p := range s.Interfaces[1:] {
		if p.Name != fmt.Sprintf("eth%d", i) || p.Kind != model.IfEthernet || p.BondParent != "bond0" ||
			p.PortIndex != i+1 || p.Label != fmt.Sprintf("LAN %d", i+1) || p.Source != Kind ||
			p.MAC != "" || !p.OperUp || p.SpeedMbps != 1000 {
			t.Errorf("member %+v", p)
		}
	}
}

func TestBondMembersWithSystemPorts(t *testing.T) {
	for _, tc := range []struct{ name, reply, parent string }{
		{"unavailable", "", ""},
		{"wrong parent type", strings.Replace(bondList, `"type":"bond"`, `"type":"bridge"`, 1), ""},
		{"malformed", `{"success":true,"data":{}}`, ""},
		{"unknown state", strings.ReplaceAll(bondList, "connected", "unknown"), "bond0"},
		{"degraded", strings.Replace(bondList, `"status":"connected","speed":1000`, `"status":"disconnected","speed":-1`, 1), "bond0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := load(t)
			raw[FileNetwork], raw[FileSystemNetwork] = []byte(bondOnlyNetwork), []byte(systemNetwork)
			if tc.reply != "" {
				raw[FileBonds] = []byte(tc.reply)
			}
			s, err := Parse("nas-02", raw)
			if err != nil {
				t.Fatal(err)
			}
			if len(s.Interfaces) != 3 || len(s.Storage) != 6 || len(s.HealthRead) != 1 {
				t.Fatalf("ports %+v, storage %d, health %v", s.Interfaces, len(s.Storage), s.HealthRead)
			}
			a, b := s.Interfaces[1], s.Interfaces[2]
			if a.MAC != "02:00:00:00:22:01" || a.OperUp || a.SpeedMbps != 0 || a.BondParent != tc.parent ||
				b.MAC != "02:00:00:00:22:02" || !b.OperUp || b.BondParent != tc.parent {
				t.Fatalf("ports %+v", s.Interfaces)
			}
		})
	}
}

func TestBondMembersAmbiguous(t *testing.T) {
	raw := load(t)
	raw[FileNetwork] = []byte(`{"success":true,"data":{"interfaces":[{"id":"bond0","type":"bond"},{"id":"bond1","type":"bond"}]}}`)
	raw[FileBonds] = []byte(`{"success":true,"data":[
		{"ifname":"bond0","type":"bond","status":"connected","slaves":[
			{"ifname":"eth0","type":"lan","status":"connected"},
			{"ifname":"eth1","type":"lan","status":"connected"},
			{"ifname":"eth4","type":"lan","status":"unknown"},
			{"ifname":"eth2.10","type":"lan","status":"connected"}]},
		{"ifname":"bond1","type":"bond","status":"connected","slaves":[
			{"ifname":"eth1","type":"lan","status":"connected"},
			{"ifname":"eth2","type":"lan","status":"disconnected","speed":-1,"max_supported_speed":1000},
			{"ifname":"ovs_eth3","type":"ovseth","status":"connected"}]}]}`)
	s, err := Parse("nas-02", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Interfaces) != 4 || s.Interfaces[2].Name != "eth0" || s.Interfaces[2].BondParent != "bond0" ||
		s.Interfaces[3].Name != "eth2" || s.Interfaces[3].BondParent != "bond1" || s.Interfaces[3].OperUp || s.Interfaces[3].SpeedMbps != 0 {
		t.Fatalf("ports %+v", s.Interfaces)
	}
}
