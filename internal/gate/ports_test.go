package gate_test

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/api"
	"github.com/Bestbow35/rackward/internal/faceplate/catalog"
	"github.com/Bestbow35/rackward/internal/gate"
	"github.com/Bestbow35/rackward/internal/model"
)

// M4 Done-when: "every switch in the lab renders with the right port count and
// order, and clicking a port shows what is connected to it" — checked from what
// the API serves the faceplate (/api/faceplates, /api/devices/{id}/ports):
//
//   - every switch/router has a real layout (a hint file or rule, not the generic
//     guess), every live port has a place, none is left in the extra row, and
//     the layout's port count is the device's;
//   - order: each port sits at the position its collector reports (port index),
//     printed with that number;
//   - the model resolved to the one the answer key names (live key only);
//   - every verified cable in the answer key shows up on the switch port it is
//     plugged into, pointing at the device on the other end.

func keyDevice(key *gate.Key, d api.FaceplateRow, det api.DeviceDetail) *gate.KeyDevice {
	for i := range key.Devices {
		kd := &key.Devices[i]
		for _, n := range append([]string{kd.Name, kd.Hostname, kd.MgmtIP}, kd.Aliases...) {
			if n != "" && (strings.EqualFold(n, d.Name) || strings.EqualFold(n, det.Hostname) || n == det.MgmtIP) {
				return kd
			}
		}
	}
	return nil
}

func portMatches(p api.PortDTO, want string) bool {
	return want != "" && (p.Name == want || p.Display == want || strings.HasPrefix(want, p.Name+" ("))
}

func portChecks(t *testing.T, key *gate.Key, m *mapClient) {
	t.Helper()
	var list struct{ Devices []api.FaceplateRow }
	m.get("/api/faceplates", &list)

	type dev struct {
		row   api.FaceplateRow
		ports api.PortsDTO
		key   *gate.KeyDevice
	}
	byKey := map[string]*dev{} // key device name →
	switches := 0
	for _, row := range list.Devices {
		if row.Kind != model.KindSwitch && row.Kind != model.KindRouter {
			continue
		}
		switches++
		var det api.DeviceDetail
		m.get("/api/devices/"+url.PathEscape(row.ID), &det)
		d := &dev{row: row, key: keyDevice(key, row, det)}
		m.get("/api/devices/"+url.PathEscape(row.ID)+"/ports", &d.ports)
		if d.key != nil {
			byKey[d.key.Name] = d
		}
		fp := d.ports.Faceplate
		name := row.Name
		if fp == nil {
			t.Errorf("%s: no faceplate", name)
			continue
		}
		matched := "unmatched"
		if fp.Match != nil {
			matched = fp.Match.DisplayName() + " (" + fp.Match.By + ")"
		}
		// The layout must be a real one, not the generic guess.
		if fp.Source == "generic" || fp.Source == "catalog" {
			t.Errorf("%s: layout is the %s guess (model %s)", name, fp.Source, matched)
		}
		if d.key != nil && d.key.Model != "" && (fp.Match == nil ||
			(catalog.Norm(fp.Match.PartNumber) != catalog.Norm(d.key.Model) && catalog.Norm(fp.Match.SKU) != catalog.Norm(d.key.Model))) {
			t.Errorf("%s: model resolved to %s, answer key says %s", name, matched, d.key.Model)
		}
		slots, live := 0, 0
		at := map[string]string{} // interface → printed label
		for _, b := range fp.Groups {
			for _, s := range b.Ports {
				slots++
				if s.Interface != "" {
					at[s.Interface] = s.Label
				}
			}
		}
		for _, p := range d.ports.Ports {
			if !p.Physical {
				continue
			}
			live++
			label, ok := at[p.Name]
			if !ok {
				t.Errorf("%s: port %s has no place on the faceplate", name, p.Display)
				continue
			}
			// Order: a port sits under its own printed number. Its number is the
			// one in its name (Port 7, sfp-sfpplus7, Port7), else its port index.
			// Text labels (ETH/BOOT, PoE IN) carry no number to compare.
			own := trailingNumber(p.Name)
			if own == "" && p.PortIndex > 0 {
				own = strconv.Itoa(p.PortIndex)
			}
			if trailingNumber(label) == label && own != "" && label != own {
				t.Errorf("%s: port %s is drawn under the number %s", name, p.Display, label)
			}
		}
		if len(fp.Extra) > 0 {
			t.Errorf("%s: ports left in the extra row: %v", name, fp.Extra)
		}
		if slots != live {
			t.Errorf("%s: faceplate has %d ports, the device reports %d", name, slots, live)
		}
		t.Logf("faceplate %-24s %-28s layout %-10s %d/%d ports placed", name, matched, fp.Source, len(at), live)
	}
	if switches == 0 {
		t.Fatal("no switches served")
	}

	// Which MikroTik collector ran: a SwitchOS switch over SNMP alone (M8)
	// names a LAG's cables by its bridge port (port_snmp), like the gate.
	var cs struct{ Collectors []api.CollectorStatus }
	m.get("/api/collectors", &cs)
	ran := map[string]bool{}
	for _, c := range cs.Collectors {
		ran[c.Kind] = true
	}
	viaSNMP := ran["snmp"] && !ran["swos"]

	// Clicking a port shows what is connected to it.
	checked := 0
	for _, l := range key.Links {
		if !l.Verified {
			continue
		}
		for _, end := range [][2]gate.KeyEnd{{l.A, l.B}, {l.B, l.A}} {
			near, far := end[0], end[1]
			d := byKey[near.Device]
			if d == nil {
				continue // not a switch/router
			}
			want := near.Port
			if d.key.OS == "swos" && near.PortSwOS != "" {
				want = near.PortSwOS
			}
			if d.key.OS == "swos" && viaSNMP && near.PortSNMP != "" {
				want = near.PortSNMP
			}
			var port *api.PortDTO
			for i := range d.ports.Ports {
				if portMatches(d.ports.Ports[i], want) {
					port = &d.ports.Ports[i]
				}
			}
			if port == nil {
				t.Errorf("%s: no port %q", d.row.Name, want)
				continue
			}
			ok := false
			for _, pl := range port.Links {
				var other api.DeviceDetail
				m.get("/api/devices/"+url.PathEscape(pl.Remote.DeviceID), &other)
				for _, n := range []string{other.Name, other.Hostname, other.MgmtIP} {
					if n != "" && isKeyName(key, far.Device, n) {
						ok = true
					}
				}
			}
			checked++
			if !ok {
				t.Errorf("%s port %s: clicking it doesn't show %s (links: %d)", d.row.Name, port.Display, far.Device, len(port.Links))
			} else {
				t.Logf("port %-22s %-20s → %s", d.row.Name, port.Display, far.Device)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no answer-key cable ends on a switch port were checked")
	}
	t.Logf("ports: %d switches/routers, %d cable ends checked", switches, checked)
}

func trailingNumber(s string) string {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	return strings.TrimLeft(s[i:], "0")
}

func isKeyName(key *gate.Key, keyName, apiName string) bool {
	for _, kd := range key.Devices {
		if kd.Name != keyName {
			continue
		}
		for _, n := range append([]string{kd.Name, kd.Hostname, kd.MgmtIP}, kd.Aliases...) {
			if n != "" && strings.EqualFold(n, apiName) {
				return true
			}
		}
	}
	return false
}

// TestFixturePorts runs the M4 checks on one stored cycle of the recorded lab (CI).
func TestFixturePorts(t *testing.T) {
	key, err := gate.Load("../../testdata/gate/expected-topology.yaml")
	if err != nil {
		t.Fatal(err)
	}
	srv := fixtureServer(t)
	portChecks(t, key, &mapClient{t: t, base: srv.URL, c: srv.Client()})
}

// TestLabPorts is the live M4 check against a running server (make ports-check).
func TestLabPorts(t *testing.T) {
	m, key := labClient(t)
	portChecks(t, key, m)
}
