package api

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"reflect"
	"testing"

	gearfiles "github.com/Bestbow35/rackward/gear"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/faceplate"
	"github.com/Bestbow35/rackward/internal/gear"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

type managementData struct {
	wifiData
	BMCData
	bindings []store.BMC
}

func (d managementData) BMCs(context.Context) ([]store.BMC, error) { return d.bindings, nil }

func managementLab() *managementData {
	st := &diff.State{
		Devices: []diff.Device{
			{Device: model.Device{ID: "host", Kind: model.KindServer, Vendor: "HPE", Model: "ProLiant DL360p Gen8"}, Present: true},
			{Device: model.Device{ID: "ctl", Kind: model.KindOther}, Present: true},
			{Device: model.Device{ID: "sw", Name: "Switch", Kind: model.KindSwitch}, Present: true},
		},
		Interfaces: []model.Interface{
			{DeviceID: "sw", Name: "Port 3", Kind: model.IfRJ45, SpeedMbps: 1000, OperUp: true},
			{DeviceID: "sw", Name: "Port 4", Kind: model.IfRJ45, SpeedMbps: 1000, OperUp: true},
			{DeviceID: "ctl", MAC: "02:00:00:00:00:01"},
		},
		Links: []diff.Link{
			{ID: "mgmt", Status: diff.LinkUp, Link: model.Link{Source: model.LinkFDB,
				A: model.Endpoint{DeviceID: "ctl"}, B: model.Endpoint{DeviceID: "sw", Interface: "Port 3"}}},
			{ID: "lan", Status: diff.LinkUp, Link: model.Link{Source: model.LinkLLDP,
				A: model.Endpoint{DeviceID: "sw", Interface: "Port 4"}, B: model.Endpoint{DeviceID: "host", Interface: "eno1"}}},
		},
	}
	for i, name := range []string{"eno1", "eno2", "eno3", "eno4"} {
		st.Interfaces = append(st.Interfaces, model.Interface{DeviceID: "host", Name: name, Kind: model.IfEthernet, PortIndex: i + 1})
	}
	return &managementData{wifiData: wifiData{st: st}, bindings: []store.BMC{{DeviceID: "ctl", HostDeviceID: "host"}}}
}

func TestManagementPort(t *testing.T) {
	lib, err := gear.Load(gearfiles.FS)
	if err != nil {
		t.Fatal(err)
	}
	fp, err := faceplate.New(faceplate.Options{Gear: lib})
	if err != nil {
		t.Fatal(err)
	}
	d := managementLab()
	handler := New(Deps{Log: slog.New(slog.DiscardHandler), Data: d, Faceplates: fp, Gear: lib, Auth: AuthConfig{Mode: AuthNone}})
	get := func(t *testing.T, path string) string {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/"+path, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	ports := func(t *testing.T, id string) PortsDTO { return decode[PortsDTO](t, get(t, "devices/"+id+"/ports")) }
	detail := func(t *testing.T, id string) DeviceDetail { return decode[DeviceDetail](t, get(t, "devices/"+id)) }
	topo := func(t *testing.T) Topology { return decode[Topology](t, get(t, "topology")) }

	for _, source := range []string{faceplate.SourceCatalog, faceplate.SourceGear} {
		t.Run(source, func(t *testing.T) {
			*d = *managementLab()
			if source == faceplate.SourceGear {
				d.st.Devices[0].Model += " (8 SFF)"
				l := &d.st.Links[0]
				l.A, l.B = l.B, l.A
			}
			host := ports(t, "host")
			p := host.ManagementPort
			if len(host.Ports) != 4 || len(host.Unattached) != 0 || p == nil || p.Name != "iLO" || p.Display != "iLO" ||
				p.ControllerID != "ctl" || p.Slot != 5 || p.Source != source || !p.Physical || p.Kind != model.IfRJ45 ||
				!p.OperUp || p.SpeedMbps != 1000 || len(p.Links) != 1 {
				t.Fatalf("ports: %+v, management: %+v, slots: %+v", host.Ports, p, host.Faceplate.Groups)
			}
			l := p.Links[0]
			if l.ID != "mgmt" || l.Local.DeviceID != "ctl" || l.Local.Label != "iLO" || l.Local.Interface != "" ||
				l.Remote.Label != "Port 3" || l.RemoteName != "Switch" || l.Source != model.LinkFDB {
				t.Fatalf("controller cable: %+v", l)
			}
			m := topo(t)
			if len(m.Links) != 2 || m.Links[0].A.Label != l.A.Label || m.Links[0].B.Label != l.B.Label ||
				m.Links[1].A.Label != "Port 4" || m.Links[1].B.Label != "eno1" {
				t.Fatalf("map: %+v", m.Links)
			}
			if h := detail(t, "host"); len(h.Interfaces) != 4 || len(h.Links) != 1 || h.Links[0].ID != "lan" {
				t.Fatalf("host inventory changed: %+v", h)
			}
			if c := ports(t, "ctl"); c.ManagementPort != nil || len(c.Ports) != 0 || len(c.Unattached) != 1 ||
				c.Unattached[0].Local.Label != "iLO" || detail(t, "ctl").Links[0].Local.Label != "iLO" {
				t.Fatalf("controller: %+v", c)
			}
			if sw := ports(t, "sw"); sw.ManagementPort != nil || sw.Ports[0].Links[0].Remote.Label != "iLO" ||
				detail(t, "sw").Links[0].Remote.Label != "iLO" {
				t.Fatalf("switch: %+v", sw)
			}
		})
	}

	for _, tc := range []struct{ vendor, model, name string }{
		{"HPE", "ProLiant DL360p Gen8", "iLO"},
		{"Dell", "PowerEdge R730", "iDRAC"},
	} {
		t.Run(tc.name+" follows association", func(t *testing.T) {
			*d = *managementLab()
			d.st.Devices[0].Vendor, d.st.Devices[0].Model = tc.vendor, tc.model
			bindings := d.bindings
			for _, name := range []string{"", tc.name, ""} {
				d.bindings = nil
				if name != "" {
					d.bindings = bindings
				}
				p := ports(t, "host").ManagementPort
				if (p == nil) != (name == "") || p != nil && (p.Name != name || len(p.Links) != 1) {
					t.Fatalf("%s, expected %q, got %+v", tc.model, name, p)
				}
				links := topo(t).Links
				if len(links) != 2 || links[0].ID != "mgmt" || links[0].A.Label != name ||
					links[0].A.Interface != "" || detail(t, "sw").Links[0].Remote.Label != name {
					t.Fatalf("expected %q on the same cable: %+v", name, links)
				}
				if !reflect.DeepEqual(d.st.Links, managementLab().st.Links) {
					t.Fatalf("changed stored cables: %+v", d.st.Links)
				}
			}
		})
	}

	t.Run("reported interface wins", func(t *testing.T) {
		*d = *managementLab()
		d.st.Links[0].A.Interface = "eth0"
		d.st.Links[0].Status = diff.LinkDown
		d.st.Interfaces[2].Name, d.st.Interfaces[2].Label = "eth0", "Admin"
		p := ports(t, "host").ManagementPort
		if p == nil || p.OperUp || len(p.Links) != 1 || p.Links[0].Local.Label != "eth0 (Admin)" || topo(t).Links[0].A.Label != "eth0 (Admin)" {
			t.Fatalf("reported controller interface: %+v", p)
		}
	})
	for _, tc := range []struct {
		name   string
		setup  func(*managementData)
		socket bool
	}{
		{"unlinked controller", func(d *managementData) { d.bindings = nil }, false},
		{"non-server", func(d *managementData) { d.st.Devices[0].Kind = model.KindNAS }, false},
		{"name collision", func(d *managementData) { d.st.Interfaces[6].Name = "ilo" }, false},
		{"no cable", func(d *managementData) { d.st.Links = d.st.Links[1:] }, true},
		{"two cables", func(d *managementData) { d.st.Links[1].B = model.Endpoint{DeviceID: "ctl"} }, true},
		{"controller to host", func(d *managementData) { d.st.Links[0].B = d.st.Links[1].B }, true},
		{"bond", func(d *managementData) { d.st.Interfaces[0].Kind = model.IfBond }, true},
		{"bond member", func(d *managementData) { d.st.Interfaces[0].BondParent = "lag" }, true},
		{"LACP", func(d *managementData) { d.st.Links[0].Source = model.LinkLACP }, true},
		{"wireless", func(d *managementData) { d.st.ManualWiFi = []diff.ManualWiFi{{DeviceID: "ctl", APID: "sw"}} }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			*d = *managementLab()
			tc.setup(d)
			p := ports(t, "host").ManagementPort
			if (p != nil) != tc.socket || p != nil && (p.Links == nil || len(p.Links) != 0 || p.OperUp || p.SpeedMbps != 0) {
				t.Fatalf("unexpected management port: %+v", p)
			}
			for _, l := range topo(t).Links {
				if l.A.Label == "iLO" || l.B.Label == "iLO" {
					t.Fatalf("ambiguous attribution: %+v", l)
				}
			}
		})
	}
}

func TestManagementJack(t *testing.T) {
	slot := faceplate.Slot{Slot: 1, Kind: "rj45", Name: "BMC-A", MgmtOnly: true}
	plate := func(slots ...faceplate.Slot) *faceplate.Faceplate {
		return &faceplate.Faceplate{Source: faceplate.SourceCatalog, Groups: []faceplate.Block{{Ports: slots}}}
	}
	if p := managementJack(plate(slot), nil); p == nil || p.Name != "BMC-A" {
		t.Fatalf("catalog name: %+v", p)
	}
	pinned, live, borrowed, console := slot, slot, slot, slot
	pinned.Pinned, live.Interface, borrowed.MgmtOnly, console.Kind = "eth0", "eth0", false, faceplate.Console
	for _, fp := range []*faceplate.Faceplate{plate(slot, slot), plate(pinned), plate(live), plate(borrowed), plate(console)} {
		if p := managementJack(fp, nil); p != nil {
			t.Errorf("not a free dedicated socket: %+v", fp.Groups)
		}
	}
}
