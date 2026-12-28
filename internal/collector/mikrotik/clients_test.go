package mikrotik

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// home is a router with a bridge for the LAN, a VLAN on it, and the internet on ether1.
func home(files map[string]string) collector.Raw {
	raw := collector.Raw{
		"system/identity.json":    []byte(`{"name": "gw-01"}`),
		"system/routerboard.json": []byte(`{"model": "RB3011UiAS"}`),
		"interface.json": []byte(`[
			{"name": "ether1", "type": "ether", "mac-address": "02:00:00:00:09:01", "running": "true"},
			{"name": "ether2", "type": "ether", "mac-address": "02:00:00:00:09:02", "running": "true"},
			{"name": "ether5", "type": "ether", "mac-address": "02:00:00:00:09:05", "running": "true"},
			{"name": "bridge", "type": "bridge", "mac-address": "02:00:00:00:09:02", "running": "true"},
			{"name": "vlan20", "type": "vlan", "mac-address": "02:00:00:00:09:02", "running": "true"}]`),
		"interface/vlan.json":        []byte(`[{"name": "vlan20", "interface": "bridge", "vlan-id": "20"}]`),
		"interface/bridge/port.json": []byte(`[{"interface": "ether2", "bridge": "bridge"}]`),
		"interface/bridge/host.json": []byte(`[
			{"mac-address": "02:00:00:00:09:02", "on-interface": "bridge", "local": "true"},
			{"mac-address": "02:00:00:00:0A:01", "on-interface": "ether2"},
			{"mac-address": "02:00:00:00:0A:02", "on-interface": "ether2"},
			{"mac-address": "02:00:00:00:0A:05", "on-interface": "ether2"}]`),
		"ip/address.json": []byte(`[
			{"address": "203.0.113.10/24", "interface": "ether1"},
			{"address": "10.0.0.1/24", "interface": "bridge"},
			{"address": "10.0.20.1/24", "interface": "vlan20"},
			{"address": "10.0.50.1/24", "interface": "ether5"}]`),
		"ip/route.json": []byte(`[{"dst-address": "0.0.0.0/0", "gateway": "203.0.113.1", "immediate-gw": "203.0.113.1%ether1", "active": "true"}]`),
		"ip/dhcp-server/lease.json": []byte(`[
			{"mac-address": "02:00:00:00:0A:02", "host-name": "phone-01", "dynamic": "true", "status": "bound"}]`),
		"ip/arp.json": []byte(`[
			{"address": "203.0.113.1", "mac-address": "02:00:00:00:0B:01", "interface": "ether1", "status": "reachable", "complete": "true", "dynamic": "true"},
			{"address": "10.0.0.11", "mac-address": "02:00:00:00:0A:01", "interface": "bridge", "status": "reachable", "complete": "true", "dynamic": "true"},
			{"address": "10.0.0.12", "mac-address": "02:00:00:00:0A:02", "interface": "bridge", "status": "stale", "complete": "true", "dynamic": "true"},
			{"address": "10.0.20.12", "mac-address": "02:00:00:00:0A:02", "interface": "vlan20", "status": "stale", "complete": "true", "dynamic": "true"},
			{"address": "10.0.0.13", "mac-address": "02:00:00:00:0A:03", "interface": "bridge", "status": "stale", "complete": "true", "dynamic": "true"},
			{"address": "10.0.20.14", "mac-address": "02:00:00:00:0A:04", "interface": "vlan20", "status": "stale", "complete": "true", "dynamic": "true"},
			{"address": "10.0.0.15", "mac-address": "02:00:00:00:0A:05", "interface": "bridge", "status": "permanent", "complete": "true", "dynamic": "false"},
			{"address": "10.0.0.16", "mac-address": "02:00:00:00:0A:06", "interface": "bridge", "status": "permanent", "complete": "true", "dynamic": "false"},
			{"address": "10.0.50.17", "mac-address": "02:00:00:00:0A:07", "interface": "ether5", "status": "stale", "complete": "true", "dynamic": "true"},
			{"address": "10.0.50.18", "mac-address": "02:00:00:00:0A:08", "interface": "ether5", "status": "permanent", "complete": "true", "dynamic": "false"},
			{"address": "10.0.0.20", "interface": "bridge", "status": "incomplete", "complete": "false", "dynamic": "true"},
			{"address": "10.0.0.21", "mac-address": "02:00:00:00:0A:01", "interface": "bridge", "status": "failed", "complete": "false", "dynamic": "true"},
			{"address": "10.0.0.22", "mac-address": "02:00:00:00:0A:09", "interface": "bridge", "status": "reachable", "invalid": "true"},
			{"address": "10.0.0.23", "mac-address": "02:00:00:00:0A:0A", "interface": "bridge", "status": "reachable", "disabled": "true"},
			{"address": "10.0.0.1", "mac-address": "02:00:00:00:09:02", "interface": "bridge", "status": "reachable", "complete": "true"}]`),
	}
	for f, b := range files {
		raw[f] = []byte(b)
	}
	return raw
}

// clients is the last byte of each client's MAC, with its name and addresses.
func clients(t *testing.T, raw collector.Raw) map[string]string {
	t.Helper()
	snap, err := Parse("gw", "10.0.0.1", raw)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, d := range snap.Devices {
		if d.Kind != model.KindClient {
			continue
		}
		if !d.Observed || d.Status != model.StatusUp || d.Source != Kind {
			t.Errorf("client = %+v", d)
		}
		v := []string{d.Name}
		for _, a := range snap.Addresses {
			if a.DeviceKey == d.Key {
				v = append(v, a.IP)
			}
		}
		out[d.Key[len(d.Key)-2:]] = strings.TrimSpace(strings.Join(v, " "))
	}
	return out
}

func TestClientsFromARP(t *testing.T) {
	// 01 answered just now; 02 and 05 are aged or typed in, and the MAC table sees them; 07 is on a port no bridge has.
	// Not there: the provider's gateway, 03, 04 and 06, which only the ARP table still has, 08, which was only typed in.
	want := map[string]string{"01": "10.0.0.11", "02": "phone-01 10.0.0.12 10.0.20.12", "05": "10.0.0.15", "07": "10.0.50.17"}
	if got := clients(t, home(nil)); !maps.Equal(got, want) {
		t.Errorf("clients = %v\nwant      %v", got, want)
	}
}

// Without a MAC table nothing tells an aged entry from one that left: it stays, as on other routers.
func TestClientsWithoutAMACTable(t *testing.T) {
	got := clients(t, home(map[string]string{"interface/bridge/host.json": `[]`}))
	if want := []string{"01", "02", "03", "04", "07"}; !slices.Equal(slices.Sorted(maps.Keys(got)), want) {
		t.Errorf("clients = %v", got)
	}
}

func TestClientsAndTheInternetSide(t *testing.T) {
	arp := `[{"address": "10.9.0.1", "mac-address": "02:00:00:00:0B:01", "interface": "ether1", "status": "reachable"},
		{"address": "10.0.0.11", "mac-address": "02:00:00:00:0A:01", "interface": "bridge", "status": "reachable"}]`
	for name, c := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"the list WAN": {map[string]string{"ip/route.json": `[]`,
			"interface/list/member.json": `[{"list": "WAN", "interface": "ether1"}, {"list": "LAN", "interface": "bridge"}]`}, []string{"01"}},
		"a gateway without its interface": {map[string]string{"ip/address.json": `[{"address": "10.9.0.2/24", "interface": "ether1"}, {"address": "10.0.0.1/24", "interface": "bridge"}]`,
			"ip/route.json": `[{"dst-address": "0.0.0.0/0", "gateway": "10.9.0.1"}]`}, []string{"01"}},
		// Its gateway is on the LAN: the hosts there are the owner's.
		"a default route over the bridge": {map[string]string{"ip/route.json": `[{"dst-address": "0.0.0.0/0", "gateway": "10.0.0.254", "immediate-gw": "10.0.0.254%bridge", "active": "true"}]`}, []string{"01", "11"}},
		"one network only": {map[string]string{"ip/address.json": `[{"address": "10.9.0.2/24", "interface": "ether1"}]`,
			"ip/route.json": `[{"dst-address": "0.0.0.0/0", "gateway": "10.9.0.1"}]`}, []string{"01", "11"}},
		"a switch": {map[string]string{"system/routerboard.json": `{"model": "CRS326-24G-2S+"}`}, []string{"01", "11"}},
	} {
		c.files["ip/arp.json"] = strings.ReplaceAll(arp, "0B:01", "0B:11")
		if got := slices.Sorted(maps.Keys(clients(t, home(c.files)))); !slices.Equal(got, c.want) {
			t.Errorf("%s: clients = %v, want %v", name, got, c.want)
		}
	}
}

func TestNoARPTable(t *testing.T) {
	raw := home(nil)
	delete(raw, "ip/arp.json")
	if got := clients(t, raw); len(got) != 0 {
		t.Errorf("clients = %v", got)
	}
}
