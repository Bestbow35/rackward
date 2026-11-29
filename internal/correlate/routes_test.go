package correlate

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// A proxy's own record (observed, by its address) merges with the guest it
// runs on, so its routes and certificates land on that guest (M11).
func TestProxyRoutesLandOnTheGuest(t *testing.T) {
	pve := collector.NewSnapshot("pve", "proxmox")
	pve.Devices = append(pve.Devices, model.Device{Key: "node", Kind: model.KindServer, Name: "pve-01", Serial: "S1"})
	pve.Guests = append(pve.Guests, model.Device{Key: "ct-130", Kind: model.KindServer, Name: "caddy", GuestKind: model.GuestLXC,
		ParentKey: "node", GuestID: "130", MACs: []string{"02:00:00:00:01:30"}})
	pve.Addresses = append(pve.Addresses, model.Address{DeviceKey: "ct-130", IP: "10.0.2.30"})

	cad := collector.NewSnapshot("caddy-01", "caddy")
	cad.Devices = append(cad.Devices, model.Device{Key: "proxy", Kind: model.KindOther, Name: "caddy-01", Observed: true, MgmtIP: "10.0.2.30"})
	cad.Routes = append(cad.Routes, model.Route{DeviceKey: "proxy", Proxy: "caddy", Host: "a.lab.example.com",
		Backend: "http://10.0.2.15:3000", TLS: true, Enabled: true, Source: "caddy-01"})
	cad.Health = append(cad.Health, model.Health{DeviceKey: "proxy", Kind: model.HealthCert, Name: "a.lab.example.com", Status: model.HealthOK, Source: "caddy"})
	cad.HealthRead = []string{"proxy"}

	cf := collector.NewSnapshot("cf", "cloudflare")
	cf.Routes = append(cf.Routes, model.Route{Proxy: "cloudflare", Host: "b.example.com", Backend: "http://10.0.2.15:3000", Source: "cf"})

	res := Correlate([]*collector.Snapshot{pve, cad, cf})
	var guest string
	for _, d := range res.Devices {
		if d.GuestID == "130" {
			guest = d.ID
		}
	}
	if guest == "" || len(res.Devices) != 2 {
		t.Fatalf("the proxy should merge into its guest: %+v", res.Devices)
	}
	if len(res.Routes) != 2 {
		t.Fatalf("routes %+v", res.Routes)
	}
	for _, r := range res.Routes {
		want := ""
		if r.Proxy == "caddy" {
			want = guest
		}
		if r.DeviceID != want || r.DeviceKey != "" {
			t.Errorf("%s: device %q, want %q", r.Host, r.DeviceID, want)
		}
	}
	if len(res.Health) != 1 || res.Health[0].DeviceID != guest {
		t.Errorf("certificate on the guest: %+v", res.Health)
	}
}
