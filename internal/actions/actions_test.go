package actions

import (
	"context"
	"encoding/json"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// fake records what reaches a system and answers from routes
// ("METHOD /path" → body, or a status code written as "!403").
type fake struct {
	*httptest.Server
	mu     sync.Mutex
	got    []string
	bodies map[string]string
	heads  map[string]http.Header
	routes map[string]string
}

func newFake(t *testing.T, routes map[string]string) *fake {
	t.Helper()
	f := &fake{routes: routes, bodies: map[string]string{}, heads: map[string]http.Header{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.got = append(f.got, key)
		f.bodies[key], f.heads[key] = string(b), r.Header.Clone()
		ans, ok := f.routes[key]
		f.mu.Unlock()
		switch {
		case !ok:
			http.NotFound(w, r)
		case strings.HasPrefix(ans, "!"):
			code, _ := strconv.Atoi(ans[1:])
			w.WriteHeader(code)
		default:
			w.Header().Set("X-Csrf-Token", "csrf-1")
			_, _ = io.WriteString(w, ans)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fake) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.got)
}

// writes are the requests that change something (logins aside).
func (f *fake) writes() []string {
	var out []string
	for _, r := range f.requests() {
		if strings.HasPrefix(r, "POST ") && !strings.Contains(r, "log") {
			out = append(out, r)
		}
	}
	return out
}

const (
	macPC    = "02:00:00:00:00:10"
	macGuest = "02:00:00:00:00:20"
	macAP    = "02:00:00:00:00:30"
	macSw    = "02:00:00:00:00:40"
)

func dev(id, name string, kind model.DeviceKind, status model.Status, mac string, sources ...string) diff.Device {
	d := diff.Device{Present: true}
	d.ID, d.Name, d.Hostname, d.Kind, d.Status, d.Sources = id, name, name, kind, status, sources
	if mac != "" {
		d.MACs = []string{mac}
	}
	return d
}

func guest(id, name, parent, gid string, kind model.GuestKind, status model.Status, source string) diff.Device {
	d := dev(id, name, model.KindOther, status, "", source)
	d.ParentID, d.GuestID, d.GuestKind = parent, gid, kind
	return d
}

// lab has one target for every kind of action.
func lab() Inventory {
	pc := dev("pc", "desk-pc", model.KindClient, model.StatusDown, macPC, "unifi")
	pc.Present = false
	vm := guest("vm", "web-01", "pve", "101", model.GuestVM, model.StatusUp, "pve")
	vm.MACs = []string{macGuest}
	web := dev("web", "app-01", model.KindServer, model.StatusUp, "02:00:00:00:00:50", "pve")
	web.MgmtIP = "10.0.0.50"
	return Inventory{
		Devices: []diff.Device{
			pc, vm, web,
			dev("pve", "pve-01", model.KindServer, model.StatusUp, "", "pve"),
			dev("dhost", "docker-01", model.KindServer, model.StatusUp, "", "dock"),
			guest("ct", "grafana", "dhost", "grafana", model.GuestContainer, model.StatusUp, "dock"),
			dev("ap", "ap-01", model.KindAP, model.StatusUp, macAP, "unifi"),
			dev("sw", "sw-01", model.KindSwitch, model.StatusUp, macSw, "unifi"),
		},
		Interfaces: []model.Interface{
			{DeviceID: "sw", Name: "Port 5", Kind: model.IfRJ45, PortIndex: 5, PoEWatts: 7.5},
			{DeviceID: "sw", Name: "Port 6", Kind: model.IfRJ45, PortIndex: 6}, // powers nothing
		},
		Addresses: []model.Address{{DeviceID: "pc", IP: "10.0.20.7", PrefixLen: 24}},
		Links: []diff.Link{{Link: model.Link{A: model.Endpoint{DeviceID: "sw", Interface: "Port 5"},
			B: model.Endpoint{DeviceID: "ap"}}}},
		Downloaders: []string{"qbit"},
		Latest:      "v1.1.0",
	}
}

var subjects = []string{"device:pc", "device:vm", "device:web", "device:pve", "device:dhost", "device:ct", "device:ap",
	"device:sw", "app:qbit"}

// fullConfig enables nothing yet has an entry, address and credential for
// every kind, all pointing at url.
func fullConfig(t *testing.T, url string) config.Actions {
	t.Helper()
	key, hostKey := sshKeys(t)
	at := config.ActionTarget{URL: url}
	return config.Actions{
		Proxmox:     map[string]config.ActionProxmox{"pve": {ActionTarget: at, TokenID: "a@pve!x", TokenSecret: "s3cret"}},
		Docker:      map[string]config.ActionDocker{"dock": {ActionTarget: at}},
		UniFi:       map[string]config.ActionUniFi{"unifi": {ActionTarget: at, Flavor: "unifi-os", Site: "default", Username: "act", Password: "pw"}},
		QBittorrent: map[string]config.ActionQBittorrent{"qbit": {ActionTarget: at, Username: "act", Password: "pw"}},
		SSH: map[string]config.ActionSSH{"web": {Address: "10.0.0.50:22", User: "rackward", KeyFile: key, HostKey: hostKey,
			Units: []string{"nginx.service"}}},
	}
}

// turnOn enables one kind in c.
func turnOn(c *config.Actions, kind string) {
	switch kind {
	case config.ActionKindWoL:
		c.WoL.Enabled = true
	case config.ActionKindGuestPower:
		e := c.Proxmox["pve"]
		e.Allow = []string{kind}
		c.Proxmox["pve"] = e
	case config.ActionKindContainerRestart:
		e := c.Docker["dock"]
		e.Allow = []string{kind}
		c.Docker["dock"] = e
	case config.ActionKindAPReboot, config.ActionKindPortCycle:
		e := c.UniFi["unifi"]
		e.Allow = []string{kind}
		c.UniFi["unifi"] = e
	case config.ActionKindDownloadPause:
		e := c.QBittorrent["qbit"]
		e.Allow = []string{kind}
		c.QBittorrent["qbit"] = e
	case config.ActionKindServiceRestart:
		e := c.SSH["web"]
		e.Allow = []string{kind}
		c.SSH["web"] = e
	}
}

// allKinds are the kinds config.yaml turns on. Upgrading Rackward isn't one: its
// helper is the switch (TestUpgrade).
var allKinds = []string{config.ActionKindWoL, config.ActionKindGuestPower, config.ActionKindContainerRestart,
	config.ActionKindServiceRestart, config.ActionKindAPReboot, config.ActionKindPortCycle,
	config.ActionKindDownloadPause}

func testRunner(t *testing.T, c config.Actions) *Runner {
	t.Helper()
	dir := t.TempDir()
	files := UpgradeFiles{Service: filepath.Join(dir, "u.service"), Unit: filepath.Join(dir, "u.path"),
		Request: filepath.Join(dir, "request"), Result: filepath.Join(dir, "result")}
	for _, f := range []string{files.Service, files.Unit} {
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := New(c, Options{Version: "v1.0.0", Upgrade: files})
	r.poll = time.Millisecond
	return r
}

func offeredKinds(r *Runner, inv Inventory) []string {
	var out []string
	for _, s := range subjects {
		for _, a := range r.Offer(s, inv) {
			if !slices.Contains(out, a.Kind) {
				out = append(out, a.Kind)
			}
		}
	}
	slices.Sort(out)
	return out
}

// M26's rule for every kind (decision 0023): nothing is offered, and nothing
// is sent anywhere, unless actions are on and that kind is allowed.
func TestDisabledByDefault(t *testing.T) {
	f := newFake(t, nil)
	if got := offeredKinds(testRunner(t, config.Actions{}), lab()); len(got) != 0 {
		t.Fatalf("a fresh config offers %v", got)
	}
	var nilRunner *Runner
	if nilRunner.Offer("device:pc", lab()) != nil || nilRunner.Enabled() {
		t.Fatal("no runner, no actions")
	}
	for _, kind := range allKinds {
		t.Run(kind, func(t *testing.T) {
			// Everything configured, actions off: not even this kind.
			c := fullConfig(t, f.URL)
			turnOn(&c, kind)
			off := testRunner(t, c)
			if got := offeredKinds(off, lab()); len(got) != 0 {
				t.Errorf("actions off, yet %v is offered", got)
			}
			// Actions on, this kind not allowed anywhere: not offered.
			c = fullConfig(t, f.URL)
			c.Enabled = true
			if got := offeredKinds(testRunner(t, c), lab()); len(got) != 0 {
				t.Errorf("no kind allowed, yet %v is offered", got)
			}
			for _, other := range allKinds {
				if other != kind {
					turnOn(&c, other)
				}
			}
			if kind == config.ActionKindAPReboot || kind == config.ActionKindPortCycle {
				e := c.UniFi["unifi"]
				e.Allow = []string{map[string]string{config.ActionKindAPReboot: config.ActionKindPortCycle,
					config.ActionKindPortCycle: config.ActionKindAPReboot}[kind]}
				c.UniFi["unifi"] = e
			}
			if got := offeredKinds(testRunner(t, c), lab()); slices.Contains(got, kind) {
				t.Errorf("%s offered with every other kind on: %v", kind, got)
			}
			// Only this kind on: exactly it.
			c = fullConfig(t, f.URL)
			c.Enabled = true
			turnOn(&c, kind)
			on := testRunner(t, c)
			if got := offeredKinds(on, lab()); !slices.Equal(got, []string{kind}) {
				t.Fatalf("only %s on, offered %v", kind, got)
			}
			// An action kept from when it was on doesn't run once off.
			for _, s := range subjects {
				for _, a := range on.Offer(s, lab()) {
					if _, err := off.Run(context.Background(), a); err == nil {
						t.Errorf("%s ran with actions off", a.Label)
					}
				}
			}
		})
	}
	if got := f.requests(); len(got) != 0 {
		t.Errorf("requests sent while only listing: %v", got)
	}
}

// find returns the one offered action.
func find(t *testing.T, r *Runner, subject, kind, verb string, inv Inventory) Action {
	t.Helper()
	for _, a := range r.Offer(subject, inv) {
		if a.Kind == kind && a.Verb == verb {
			return a
		}
	}
	t.Fatalf("%s: %s %s not offered: %+v", subject, kind, verb, r.Offer(subject, inv))
	return Action{}
}

func enabledRunner(t *testing.T, url string, kinds ...string) *Runner {
	t.Helper()
	c := fullConfig(t, url)
	c.Enabled = true
	for _, k := range kinds {
		turnOn(&c, k)
	}
	if slices.Contains(kinds, config.ActionKindAPReboot) && slices.Contains(kinds, config.ActionKindPortCycle) {
		e := c.UniFi["unifi"]
		e.Allow = []string{config.ActionKindAPReboot, config.ActionKindPortCycle}
		c.UniFi["unifi"] = e
	}
	return testRunner(t, c)
}

func TestGuestPower(t *testing.T) {
	const upid = "UPID:pve-01:00001234:0000ABCD:67000000:qmshutdown:101:a@pve!x:"
	routes := func(name, exit string) map[string]string {
		return map[string]string{
			"GET /api2/json/cluster/resources":                      `{"data":[{"type":"qemu","vmid":101,"node":"pve-01","name":"` + name + `"}]}`,
			"GET /api2/json/nodes/pve-01/qemu/101/config":           `{"data":{"net0":"virtio=02:00:00:00:00:20,bridge=vmbr0"}}`,
			"POST /api2/json/nodes/pve-01/qemu/101/status/shutdown": `{"data":"` + upid + `"}`,
			"GET /api2/json/nodes/pve-01/tasks/" + upid + "/status": `{"data":{"status":"stopped","exitstatus":"` + exit + `"}}`,
			"POST /api2/json/nodes/pve-01/qemu/101/status/stop":     `{"data":"` + upid + `"}`,
			"POST /api2/json/nodes/pve-01/qemu/101/status/reboot":   `!403`,
		}
	}
	run := func(t *testing.T, f *fake, verb string, inv Inventory) (Result, error) {
		r := enabledRunner(t, f.URL+"/api2/json", config.ActionKindGuestPower)
		a := find(t, r, "device:vm", config.ActionKindGuestPower, verb, inv)
		if !a.Dangerous || a.Target != "web-01" || !slices.Equal(a.Affects, []string{"vm"}) {
			t.Errorf("action: %+v", a)
		}
		return r.Run(context.Background(), a)
	}

	f := newFake(t, routes("web-01", "OK"))
	res, err := run(t, f, VerbShutdown, lab())
	if err != nil || res.Message != "done" || res.Pending {
		t.Fatalf("shutdown: %+v %v", res, err)
	}
	if w := f.writes(); !slices.Equal(w, []string{"POST /api2/json/nodes/pve-01/qemu/101/status/shutdown"}) {
		t.Errorf("writes: %v", w)
	}
	if got := f.heads["GET /api2/json/cluster/resources"].Get("Authorization"); got != "PVEAPIToken=a@pve!x=s3cret" {
		t.Errorf("auth: %q", got)
	}

	// The task failed: said so.
	f = newFake(t, routes("web-01", "VM quit/powerdown failed"))
	if _, err := run(t, f, VerbShutdown, lab()); err == nil || !strings.Contains(err.Error(), "powerdown failed") {
		t.Errorf("failed task: %v", err)
	}
	// A refusal names the privilege problem.
	if _, err := run(t, f, VerbReboot, lab()); err == nil || !strings.Contains(err.Error(), "may not do this") {
		t.Errorf("403: %v", err)
	}
	// The VMID now belongs to another guest: nothing is written.
	inv := lab()
	inv.Devices[1].MACs = []string{"02:00:00:00:00:99"}
	f = newFake(t, routes("jackett", "OK"))
	if _, err := run(t, f, VerbStop, inv); err == nil || !strings.Contains(err.Error(), "nothing was done") || len(f.writes()) != 0 {
		t.Errorf("reused VMID: %v, writes %v", err, f.writes())
	}
	// Renamed, but the same machine (its MAC): goes ahead.
	f = newFake(t, routes("renamed", "OK"))
	if _, err := run(t, f, VerbStop, lab()); err != nil {
		t.Errorf("same MAC: %v", err)
	}
	// A stopped guest is offered Start only.
	inv = lab()
	inv.Devices[1].Status = model.StatusDown
	off := enabledRunner(t, f.URL, config.ActionKindGuestPower).Offer("device:vm", inv)
	if len(off) != 1 || off[0].Verb != VerbStart || off[0].Dangerous {
		t.Errorf("stopped guest: %+v", off)
	}
}

func TestContainerRestart(t *testing.T) {
	routes := func(engine string, running bool) map[string]string {
		return map[string]string{
			"GET /info":                                               `{"Name":"` + engine + `"}`,
			"POST /containers/grafana/restart":                        ``,
			"GET /containers/grafana/json":                            `{"State":{"Status":"` + map[bool]string{true: "running", false: "exited"}[running] + `","Running":` + strconv.FormatBool(running) + `}}`,
			"GET /api/endpoints":                                      `[{"Id":1},{"Id":2},{"Id":3}]`,
			"GET /api/endpoints/1/docker/info":                        `!502`,
			"GET /api/endpoints/2/docker/info":                        `{"Name":"` + engine + `"}`,
			"GET /api/endpoints/3/docker/info":                        `{"Name":"other-host"}`,
			"POST /api/endpoints/2/docker/containers/grafana/restart": ``,
			"GET /api/endpoints/2/docker/containers/grafana/json":     `{"State":{"Status":"running","Running":true}}`,
		}
	}
	run := func(t *testing.T, r *Runner) (Result, error) {
		return r.Run(context.Background(), find(t, r, "device:ct", config.ActionKindContainerRestart, VerbRestart, lab()))
	}
	f := newFake(t, routes("docker-01.lan", true))
	res, err := run(t, enabledRunner(t, f.URL, config.ActionKindContainerRestart))
	if err != nil || res.Message != "restarted; it's running" {
		t.Fatalf("restart: %+v %v", res, err)
	}
	f = newFake(t, routes("docker-01", false))
	if _, err := run(t, enabledRunner(t, f.URL, config.ActionKindContainerRestart)); err == nil || !strings.Contains(err.Error(), "isn't running") {
		t.Errorf("crashed after restart: %v", err)
	}
	// Another host answers: nothing is restarted.
	f = newFake(t, routes("media-02", true))
	if _, err := run(t, enabledRunner(t, f.URL, config.ActionKindContainerRestart)); err == nil || len(f.writes()) != 0 {
		t.Errorf("wrong host: %v, writes %v", err, f.writes())
	}

	// The user's name for a host proves nothing about it; the one its source gives does (decision 0142).
	renamed := lab()
	renamed.Devices[4].Name, renamed.Devices[4].Hostname = "media-02", ""
	renamed.Devices[4].ReportedName, renamed.Devices[4].ManualFields = "docker-01", []string{"name"}
	for engine, ok := range map[string]bool{"docker-01": true, "media-02": false} {
		f = newFake(t, routes(engine, true))
		r := enabledRunner(t, f.URL, config.ActionKindContainerRestart)
		_, err := r.Run(context.Background(), find(t, r, "device:ct", config.ActionKindContainerRestart, VerbRestart, renamed))
		if (err == nil) != ok || (len(f.writes()) == 1) != ok {
			t.Errorf("renamed host, engine %s: %v, writes %v", engine, err, f.writes())
		}
	}

	// Portainer: the environment that calls itself the host, past one that's down.
	f = newFake(t, routes("docker-01", true))
	c := config.Actions{Enabled: true, Portainer: map[string]config.ActionPortainer{"dock": {
		ActionTarget: config.ActionTarget{URL: f.URL, Allow: []string{config.ActionKindContainerRestart}}, APIKey: "k1"}}}
	res, err = run(t, testRunner(t, c))
	if err != nil || res.Message != "restarted; it's running" {
		t.Fatalf("portainer: %+v %v", res, err)
	}
	if w := f.writes(); !slices.Equal(w, []string{"POST /api/endpoints/2/docker/containers/grafana/restart"}) {
		t.Errorf("writes: %v", w)
	}
	if f.heads["GET /api/endpoints"].Get("X-API-Key") != "k1" {
		t.Error("the action's token wasn't sent")
	}
}

func TestUniFi(t *testing.T) {
	const devs = `{"data":[{"mac":"02:00:00:00:00:30","type":"uap"},
		{"mac":"02:00:00:00:00:40","type":"usw","port_table":[{"port_idx":5,"port_poe":true,"poe_enable":true,"poe_mode":"auto"}]}]}`
	routes := map[string]string{
		"POST /api/auth/login":                         `{}`,
		"POST /api/auth/logout":                        `{}`,
		"GET /proxy/network/api/s/default/stat/device": devs,
		"POST /proxy/network/api/s/default/cmd/devmgr": `{"meta":{"rc":"ok"},"data":[]}`,
	}
	f := newFake(t, routes)
	r := enabledRunner(t, f.URL, config.ActionKindAPReboot, config.ActionKindPortCycle)

	reboot := find(t, r, "device:ap", config.ActionKindAPReboot, VerbReboot, lab())
	if !reboot.Dangerous || reboot.Target != "ap-01" {
		t.Errorf("reboot: %+v", reboot)
	}
	if _, err := r.Run(context.Background(), reboot); err != nil {
		t.Fatalf("reboot: %v", err)
	}
	const cmd = "POST /proxy/network/api/s/default/cmd/devmgr"
	var body map[string]any
	_ = json.Unmarshal([]byte(f.bodies[cmd]), &body)
	if body["cmd"] != "restart" || body["mac"] != macAP || f.heads[cmd].Get("X-Csrf-Token") != "csrf-1" {
		t.Errorf("restart command %v, csrf %q", body, f.heads[cmd].Get("X-Csrf-Token"))
	}

	// What the user calls it offers nothing and takes nothing away (decision 0209).
	called := lab()
	for i := range called.Devices {
		d := &called.Devices[i]
		switch d.ID {
		case "ap":
			d.ReportedKind, d.Kind, d.ManualFields = d.Kind, model.KindOther, []string{"kind"}
		case "sw":
			d.ReportedKind, d.Kind, d.ManualFields = d.Kind, model.KindAP, []string{"kind"}
		}
	}
	find(t, r, "device:ap", config.ActionKindAPReboot, VerbReboot, called)
	if offered := r.Offer("device:sw", called); len(offered) != 1 || offered[0].Kind != config.ActionKindPortCycle {
		t.Errorf("a switch called an access point: %+v", offered)
	}

	offered := r.Offer("device:sw", lab())
	if len(offered) != 1 || offered[0].Arg != "Port 5" || !offered[0].Dangerous || !slices.Equal(offered[0].Affects, []string{"ap"}) ||
		!strings.Contains(offered[0].Label, "ap-01") {
		t.Fatalf("port cycle offers: %+v", offered)
	}
	if _, err := r.Run(context.Background(), offered[0]); err != nil {
		t.Fatalf("cycle: %v", err)
	}
	body = nil
	_ = json.Unmarshal([]byte(f.bodies[cmd]), &body)
	if body["cmd"] != "power-cycle" || body["port_idx"] != float64(5) || body["mac"] != macSw {
		t.Errorf("cycle command %v", body)
	}
	if got := f.requests(); got[len(got)-1] != "POST /api/auth/logout" {
		t.Errorf("the session wasn't ended: %v", got)
	}

	// PoE turned off since, or the device isn't what we think: nothing sent.
	routes2 := map[string]string{}
	for k, v := range routes {
		routes2[k] = v
	}
	routes2["GET /proxy/network/api/s/default/stat/device"] = `{"data":[{"mac":"02:00:00:00:00:30","type":"usw"},
		{"mac":"02:00:00:00:00:40","type":"usw","port_table":[{"port_idx":5,"port_poe":true,"poe_enable":false}]}]}`
	f = newFake(t, routes2)
	r = enabledRunner(t, f.URL, config.ActionKindAPReboot, config.ActionKindPortCycle)
	if _, err := r.Run(context.Background(), find(t, r, "device:sw", config.ActionKindPortCycle, VerbCycle, lab())); err == nil {
		t.Error("cycled a port without PoE")
	}
	if _, err := r.Run(context.Background(), find(t, r, "device:ap", config.ActionKindAPReboot, VerbReboot, lab())); err == nil {
		t.Error("rebooted something that isn't an AP")
	}
	for _, w := range f.writes() {
		if strings.Contains(w, "devmgr") {
			t.Errorf("command sent: %v", f.writes())
		}
	}
}

func TestDownloadPause(t *testing.T) {
	f := newFake(t, map[string]string{
		"POST /api/v2/auth/login":     "Ok.",
		"POST /api/v2/auth/logout":    "",
		"POST /api/v2/torrents/pause": "", // qBittorrent 4: no /stop
		"POST /api/v2/torrents/start": "",
	})
	r := enabledRunner(t, f.URL, config.ActionKindDownloadPause)
	res, err := r.Run(context.Background(), find(t, r, "app:qbit", config.ActionKindDownloadPause, VerbPause, lab()))
	if err != nil || res.Message != "all torrents paused" {
		t.Fatalf("pause: %+v %v", res, err)
	}
	if f.bodies["POST /api/v2/torrents/pause"] != "hashes=all" || f.heads["POST /api/v2/auth/login"].Get("Referer") == "" {
		t.Errorf("pause body %q", f.bodies["POST /api/v2/torrents/pause"])
	}
	if _, err := r.Run(context.Background(), find(t, r, "app:qbit", config.ActionKindDownloadPause, VerbResume, lab())); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if got := r.Offer("app:other", lab()); got != nil {
		t.Errorf("an app without an entry: %+v", got)
	}
	f = newFake(t, map[string]string{"POST /api/v2/auth/login": "Fails."})
	r = enabledRunner(t, f.URL, config.ActionKindDownloadPause)
	if _, err := r.Run(context.Background(), find(t, r, "app:qbit", config.ActionKindDownloadPause, VerbPause, lab())); err == nil ||
		len(f.requests()) != 1 {
		t.Errorf("wrong password: %v %v", err, f.requests())
	}
}

// An action's client sends only its allow list and follows no redirect.
func TestAllowList(t *testing.T) {
	var other []string
	elsewhere := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		other = append(other, r.URL.Path)
	}))
	defer elsewhere.Close()
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer f.Close()
	h, err := newDocker(config.ActionDocker{ActionTarget: config.ActionTarget{URL: f.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, q := range []request{
		{method: http.MethodPost, path: "/containers/create"},
		{method: http.MethodDelete, path: "/containers/grafana"},
		{method: http.MethodPost, path: "/containers/grafana/exec"},
		{method: http.MethodPost, path: "/containers/grafana/restart/../kill"},
		{method: http.MethodGet, path: "/containers/json"},
	} {
		if _, _, err := h.c.do(ctx, q); err == nil || !strings.Contains(err.Error(), "allow list") {
			t.Errorf("%s %s: %v", q.method, q.path, err)
		}
	}
	if _, _, err := h.c.do(ctx, request{method: http.MethodPost, path: "/containers/grafana/restart"}); err == nil || len(other) != 0 {
		t.Errorf("redirect followed: %v %v", err, other)
	}
}

// Collectors stay read-only: none imports this package (decision 0023).
func TestCollectorsNeverImportActions(t *testing.T) {
	n := 0
	err := filepath.WalkDir("../collector", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		n++
		for _, i := range file.Imports {
			if strings.Contains(i.Path.Value, "internal/actions") {
				t.Errorf("%s imports internal/actions", path)
			}
		}
		return nil
	})
	if err != nil || n < 20 {
		t.Fatalf("walked %d files: %v", n, err)
	}
}
