package api

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/exposure"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

func TestBuildExposure(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	st := &diff.State{
		Devices: []diff.Device{
			dev("gw", "gw-01", model.KindRouter, "", ""), dev("pve", "pve-01", model.KindServer, "", ""),
			dev("plex", "media-01", model.KindServer, "pve", model.GuestLXC), dev("npm", "proxy-01", model.KindServer, "pve", model.GuestLXC),
		},
		Addresses: []model.Address{{DeviceID: "plex", IP: "10.0.1.24"}, {DeviceID: "npm", IP: "10.0.1.23"}, {DeviceID: "pve", IP: "10.0.1.19"}},
		Routers: []model.RouterInfo{{Source: "gw-01", DeviceID: "gw", Kind: "unifi",
			Forwards: []model.Forward{
				{Name: "plex", Protocol: "tcp", ExtPort: "32400", IntIP: "10.0.1.24", Enabled: true},
				{Name: "https", Protocol: "tcp", ExtPort: "443", IntIP: "10.0.1.23", Enabled: true},
				{Name: "pve", Protocol: "tcp", ExtPort: "8006", IntIP: "10.0.1.19", Enabled: true},
				{Name: "old", Protocol: "udp", ExtPort: "27015", IntIP: "10.0.1.71", Enabled: false},
			},
			VPNServers: []model.VPNServer{{Kind: "wireguard", Name: "wg0", Protocol: "udp", Port: "51820", Enabled: true}},
			UPnP:       &model.UPnP{Enabled: true, Mappings: []model.UPnPMapping{}, MappingsUnknown: true}}},
		Routes: []model.Route{{Proxy: "npm", Source: "npm", DeviceID: "npm", Host: "app.example.com", Backend: "http://10.0.1.24:32400",
			TLS: true, Enabled: true}},
		Exposures: []diff.Exposure{{Key: "vpn|gw-01|wireguard|wg0", Since: now.Add(-time.Hour)}},
	}
	svcs := []store.Service{{ID: 3, DeviceID: "plex", Name: "Plex", Port: 32400, Protocol: "http"},
		{ID: 4, DeviceID: "pve", Name: "Proxmox", Port: 8006, Protocol: "https"}}
	idents := map[string]store.WebIdent{"service:3": {App: "plex", Status: 401}, "service:4": {App: "proxmox", Status: 200}}
	rep := buildExposure(st, svcs, idents, now)
	if rep.Counts.Danger != 1 || len(rep.Items) != 5 || rep.Have.Routers != 1 || rep.Have.Proxies != 1 {
		t.Fatalf("counts %+v have %+v items %d", rep.Counts, rep.Have, len(rep.Items))
	}
	first := rep.Items[0]
	if first.Level != "danger" || first.DeviceName != "pve-01" || !strings.Contains(strings.Join(first.Reasons, " "), "Proxmox VE") {
		t.Errorf("worst first: %+v", first)
	}
	byKey := map[string]ExposureDTO{}
	for _, x := range rep.Items {
		byKey[x.Kind+" "+x.Label] = x
	}
	p := byKey["forward TCP 32400 → 10.0.1.24:32400 (plex)"]
	if p.ServiceID != 3 || p.App != "plex" || p.DeviceName != "media-01" || len(p.Chain) < 3 || p.Chain[0].Kind != "forward" {
		t.Errorf("plex %+v", p)
	}
	d := byKey["domain app.example.com"]
	if d.Level != "ok" || d.Chain[0].Kind != "forward" || d.ServiceID != 3 {
		t.Errorf("proxied name %+v", d)
	}
	if v := byKey["vpn WireGuard wg0 (UDP 51820)"]; v.Since == nil || v.Level != "ok" {
		t.Errorf("vpn %+v", v)
	}
	// Accepted (decision 0141): not counted and sorted with what is fine, until it leads elsewhere or is graded worse.
	pve := byKey["forward TCP 8006 → 10.0.1.19:8006 (pve)"]
	word := exposure.Accepted{Level: "danger", Target: "10.0.1.19:8006", Note: "only from work", By: "admin", At: now}
	for name, c := range map[string]struct {
		change func(*exposure.Accepted)
		holds  bool
	}{
		"holds":           {func(*exposure.Accepted) {}, true},
		"leads elsewhere": {func(a *exposure.Accepted) { a.Target = "10.0.1.20:8006" }, false},
		"graded worse":    {func(a *exposure.Accepted) { a.Level = "warning" }, false},
	} {
		w := word
		c.change(&w)
		st.AcceptedExposures = map[string]exposure.Accepted{pve.Key: w}
		r := buildExposure(st, svcs, idents, now)
		i := slices.IndexFunc(r.Items, func(x ExposureDTO) bool { return x.Key == pve.Key })
		x := r.Items[i]
		if x.Accepted == nil || x.Accepted.Note != "only from work" || x.Accepted.Lapsed == c.holds || x.Level != "danger" {
			t.Errorf("%s: %+v", name, x.Accepted)
		}
		if c.holds != (r.Counts.Accepted == 1) || c.holds == (r.Counts.Danger == 1) || c.holds == (i == 0) {
			t.Errorf("%s: counts %+v, place %d", name, r.Counts, i)
		}
	}
	st.AcceptedExposures = nil
	if len(rep.Off) != 1 || len(rep.UPnP) != 1 || !rep.UPnP[0].MappingsUnknown {
		t.Errorf("off %v upnp %+v", rep.Off, rep.UPnP)
	}
}

// TestAcceptedOverTheAPI: accept, change the comment, take it back; and which guests may be off (decision 0141).
func TestAcceptedOverTheAPI(t *testing.T) {
	st, state := labStore(t)
	ctx := context.Background()
	guest := ""
	for _, d := range state.Devices {
		if d.IsGuest() {
			guest = d.ID
		}
	}
	host := state.Devices[slices.IndexFunc(state.Devices, func(d diff.Device) bool { return !d.IsGuest() })].ID
	sw := state.Devices[slices.IndexFunc(state.Devices, func(d diff.Device) bool { return d.Kind == model.KindSwitch })].ID
	state.Routers = []model.RouterInfo{{Source: "gw", DeviceID: host, Forwards: []model.Forward{
		{Name: "ssh", Protocol: "tcp", ExtPort: "22", IntIP: "10.0.9.9", Enabled: true}}}}
	if _, err := st.SaveCycle(ctx, state, nil, nil); err != nil {
		t.Fatal(err)
	}
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone}})
	put := func(path, body string, want int) {
		t.Helper()
		if resp, got := do(t, nil, "PUT", srv.URL+path, body); resp.StatusCode != want {
			t.Fatalf("%s %s: %d, want %d: %s", path, body, resp.StatusCode, want, got)
		}
	}
	page := func() string { t.Helper(); _, b := do(t, nil, "GET", srv.URL+"/api/exposure", ""); return b }
	now, err := st.LoadState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	key := jsonText(buildExposure(now, nil, nil, time.Now()).Items[0].Key)
	const accept = "/api/exposure/accepted"
	put(accept, `{"key":"forward|gone","accepted":true}`, 404)
	put(accept, `{"key":`+key+`,"accepted":true,"note":"`+strings.Repeat("x", 501)+`"}`, 400)
	put(accept, `{"key":`+key+`,"accepted":true,"note":" key only "}`, 204)
	if b := page(); !strings.Contains(b, `"note":"key only"`) || !strings.Contains(b, `"accepted":1`) || !strings.Contains(b, `"danger":0`) {
		t.Errorf("accepted: %s", b)
	}
	if _, b := do(t, nil, "GET", srv.URL+"/api/summary", ""); !strings.Contains(b, `"exposures":{"fix":0,"check":0}`) || !strings.Contains(b, `"assets":{"eol_soon":0`) {
		t.Errorf("summary: %s", b)
	}
	put(accept, `{"key":`+key+`,"accepted":false}`, 204)
	if b := page(); strings.Contains(b, "key only") || !strings.Contains(b, `"danger":1`) {
		t.Errorf("taken back: %s", b)
	}

	const off = "/api/guests/fine-off"
	put(off, `{"devices":[],"fine":true}`, 400)
	put(off, `{"devices":["`+sw+`"],"fine":true}`, 404)
	put(off, `{"devices":["`+guest+`"],"fine":true}`, 204)
	if _, b := do(t, nil, "GET", srv.URL+"/api/devices/"+guest, ""); !strings.Contains(b, `"fine_off":true`) {
		t.Errorf("guest: %s", b)
	}
	put(off, `{"devices":["`+guest+`"],"fine":false}`, 204)
	if _, b := do(t, nil, "GET", srv.URL+"/api/devices/"+guest, ""); strings.Contains(b, "fine_off") {
		t.Errorf("guest after: %s", b)
	}
}

func jsonText(s string) string { b, _ := json.Marshal(s); return string(b) }
