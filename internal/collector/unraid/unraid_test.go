package unraid

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixtures = "../../../testdata/unraid/7.2"

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func healthBy(s *collector.Snapshot) map[string]model.Health {
	out := map[string]model.Health{}
	for _, h := range s.Health {
		out[h.Key()] = h
	}
	return out
}

func TestParse(t *testing.T) {
	snap, err := Parse("tower", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Devices) != 1 {
		t.Fatalf("devices = %d", len(snap.Devices))
	}
	d := snap.Devices[0]
	if d.Kind != model.KindNAS || d.Name != "tower" || d.OS != "Unraid" || d.OSVersion != "7.2.0" ||
		d.Vendor != "Micro-Star International" || d.Model != "MS-7C02" || d.Serial != "" {
		t.Errorf("device = %+v", d)
	}

	ifs := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		if i.DeviceKey == devKey {
			ifs[i.Name] = i
		}
	}
	for _, n := range []string{"lo", "docker0", "shim-br0", "vethb3c1f2a", "virbr0", "vnet0"} {
		if _, ok := ifs[n]; ok {
			t.Errorf("%s should be skipped", n)
		}
	}
	if e := ifs["eth0"]; e.Kind != model.IfEthernet || e.MAC != "02:00:00:00:21:01" || !e.OperUp || e.SpeedMbps != 2500 {
		t.Errorf("eth0 = %+v", e)
	}
	if e := ifs["eth1"]; e.OperUp || e.SpeedMbps != 0 {
		t.Errorf("eth1 = %+v", e)
	}
	// Only the physical NIC carries the MAC the bond and bridge share.
	if ifs["bond0"].Kind != model.IfBond || ifs["bond0"].MAC != "" || ifs["br0"].Kind != model.IfBridge || ifs["br0"].MAC != "" {
		t.Errorf("bond0 = %+v, br0 = %+v", ifs["bond0"], ifs["br0"])
	}
	if v := ifs["br0.20"]; v.Kind != model.IfVLAN || v.NativeVLAN != 20 {
		t.Errorf("br0.20 = %+v", v)
	}
	var hostIPs []string
	for _, a := range snap.Addresses {
		if a.DeviceKey == devKey {
			hostIPs = append(hostIPs, a.IP)
			if a.PrefixLen != 24 || a.Interface != "br0" {
				t.Errorf("address %+v", a)
			}
		}
	}
	if len(hostIPs) != 1 || hostIPs[0] != "10.0.0.21" {
		t.Errorf("host addresses %v (docker0, virbr0 and lo are skipped)", hostIPs)
	}

	guests := map[string]model.Device{}
	for _, g := range snap.Guests {
		guests[g.Key] = g
		if g.ParentKey != devKey {
			t.Errorf("guest %s parent %q", g.Key, g.ParentKey)
		}
	}
	if len(guests) != 7 {
		t.Fatalf("guests %v", guests)
	}
	if g := guests["ct:plex"]; g.GuestKind != model.GuestContainer || g.GuestID != "plex" || g.Status != model.StatusUp {
		t.Errorf("plex %+v", g)
	}
	if guests["ct:unifi-tool"].Status != model.StatusDown || guests["ct:qbittorrent"].Status != model.StatusDown {
		t.Error("exited / paused containers are down")
	}
	if g := guests["vm:3f2a9b1c-0000-4000-8000-000000000001"]; g.GuestKind != model.GuestVM || g.Name != "win11" || g.Status != model.StatusUp {
		t.Errorf("vm %+v", g)
	}
	if guests["vm:3f2a9b1c-0000-4000-8000-000000000002"].Status != model.StatusDown {
		t.Error("shut-off VM is down")
	}

	// A container on br0 (macvlan) has its own address and MAC; bridge ones don't.
	ownIP := map[string]string{}
	for _, a := range snap.Addresses {
		if a.DeviceKey != devKey {
			ownIP[a.DeviceKey] = a.IP
		}
	}
	if len(ownIP) != 1 || ownIP["ct:homeassistant"] != "10.0.0.60" {
		t.Errorf("container addresses %v", ownIP)
	}
	var haMAC string
	for _, i := range snap.Interfaces {
		if i.DeviceKey == "ct:homeassistant" {
			haMAC = i.MAC
		}
	}
	if haMAC != "02:00:00:00:21:60" {
		t.Errorf("homeassistant MAC %q", haMAC)
	}

	hints := map[string][]string{}
	for _, s := range snap.Services {
		hints[s.DeviceKey] = append(hints[s.DeviceKey], s.Protocol+":"+itoa(s.Port))
	}
	want := map[string]string{
		"ct:plex":          "http:32400", // WebUI only (host network)
		"ct:sonarr":        "http:8989",  // WebUI and published port: once
		"ct:homeassistant": ":8123",      // its own address: the container port
		"ct:unifi-tool":    "https:8443", // UDP left out
		"ct:qbittorrent":   "http:8085",  // the host port
	}
	for k, w := range want {
		if got := strings.Join(hints[k], ","); got != w {
			t.Errorf("hints %s = %q, want %q", k, got, w)
		}
	}

	h := healthBy(snap)
	arr := h["pool/array"]
	if arr.Status != model.HealthOK || arr.UsedPct == nil || int(*arr.UsedPct) != 75 {
		t.Errorf("array %+v", arr)
	}
	if pc, _ := arr.Detail["parity_check"].(map[string]any); pc["status"] != "COMPLETED" || pc["errors"] != 0.0 {
		t.Errorf("parity check %+v (the newest one)", arr.Detail["parity_check"])
	}
	if sh, _ := arr.Detail["shares"].([]map[string]any); len(sh) != 3 {
		t.Errorf("shares %+v", arr.Detail["shares"])
	}
	if p := h["disk/parity"]; p.Status != model.HealthOK || p.TempC == nil || *p.TempC != 34 || p.Detail["serial"] != "FAKE-HDD-0001" ||
		p.Detail["model"] != "Western Digital WDC WD120EFBX-68B0EN0" {
		t.Errorf("parity %+v", p)
	}
	if d2 := h["disk/disk2"]; d2.Status != model.HealthWarning || d2.TempC != nil || d2.Detail["spun_down"] != true ||
		!strings.Contains(strings.Join(d2.Reasons, ";"), "12 read/write errors") {
		t.Errorf("disk2 %+v", d2)
	}
	if _, ok := h["disk/disk3"]; ok {
		t.Error("an empty slot is not a disk")
	}
	if c := h["pool/cache"]; c.UsedPct == nil || int(*c.UsedPct) != 85 || c.Detail["fs"] != "btrfs" {
		t.Errorf("cache pool %+v", c)
	}
	if _, ok := h["pool/cache2"]; ok {
		t.Error("a pool's second member is not a pool")
	}
	if c := h["disk/cache"]; c.Detail["model"] != "Samsung SSD 980 1TB" {
		t.Errorf("vendor not repeated: %v", c.Detail["model"])
	}
	if u := h["disk/sde"]; u.Status != model.HealthOK || u.Detail["slot"] != "unassigned" || u.TempC == nil {
		t.Errorf("unassigned %+v", u)
	}
	if _, ok := h["disk/sda"]; ok {
		t.Error("the boot flash is not a data disk")
	}
	if len(snap.HealthRead) != 1 || snap.HealthRead[0] != devKey {
		t.Errorf("health read %v", snap.HealthRead)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// mutate rewrites one fixture file through a function on its decoded JSON.
func mutate(t *testing.T, raw collector.Raw, file string, f func(m map[string]any)) {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(raw[file], &m); err != nil {
		t.Fatal(err)
	}
	f(m)
	b, _ := json.Marshal(m)
	raw[file] = b
}

func TestParseTrouble(t *testing.T) {
	raw := load(t)
	mutate(t, raw, FileArray, func(m map[string]any) {
		a := m["data"].(map[string]any)["array"].(map[string]any)
		a["state"] = "STOPPED"
		a["disks"].([]any)[0].(map[string]any)["status"] = "DISK_DSBL"
	})
	mutate(t, raw, FileParity, func(m map[string]any) {
		m["data"].(map[string]any)["parityHistory"].([]any)[0].(map[string]any)["errors"] = 5
	})
	snap, err := Parse("tower", raw)
	if err != nil {
		t.Fatal(err)
	}
	h := healthBy(snap)
	arr := h["pool/array"]
	r := strings.Join(arr.Reasons, "; ")
	if arr.Status != model.HealthDegraded || !strings.Contains(r, "array stopped") ||
		!strings.Contains(r, "disk1 disabled") || !strings.Contains(r, "found 5 errors") {
		t.Errorf("array %+v", arr)
	}
	if d := h["disk/disk1"]; d.Status != model.HealthDegraded {
		t.Errorf("disk1 %+v", d)
	}
}

func TestParseMinimal(t *testing.T) {
	// Only the system: an older API, or a key that reads nothing else.
	raw := collector.Raw{FileInfo: load(t)[FileInfo], FileMissing: []byte("docker: Forbidden resource\n")}
	snap, err := Parse("tower", raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Devices) != 1 || len(snap.Guests) != 0 || len(snap.Health) != 0 || len(snap.HealthRead) != 0 {
		t.Errorf("%+v", snap)
	}
	if len(snap.Warnings) != 1 || !strings.Contains(snap.Warnings[0], "docker") {
		t.Errorf("warnings %v", snap.Warnings)
	}
	if _, err := Parse("tower", collector.Raw{}); err == nil {
		t.Error("no system info must fail")
	}
}

func TestQueriesAreReadOnly(t *testing.T) {
	for _, s := range sections {
		for _, q := range s.queries {
			if !readOnly(q) {
				t.Errorf("%s: %q", s.file, q)
			}
		}
	}
	if !readOnly(meQuery) {
		t.Error("me query")
	}
	if got := writeRoles([]byte(`{"data":{"me":{"name":"rackward","roles":["VIEWER","ADMIN"]}}}`)); len(got) != 1 || got[0] != "ADMIN" {
		t.Errorf("write roles %v", got)
	}
	if got := writeRoles([]byte(`{"data":{"me":{"roles":["VIEWER"]}}}`)); len(got) != 0 {
		t.Errorf("viewer %v", got)
	}
	if readOnly(`mutation { docker { stop(id: "x") { id } } }`) || readOnly(`query { a } mutation { b }`) {
		t.Error("mutations must be refused")
	}
}

// server answers each query from the fixtures by its root field; fail lists
// fields answered with a validation error (HTTP 400), the way an older API does.
func server(t *testing.T, fail map[string]bool) (*httptest.Server, *[]string) {
	t.Helper()
	raw := load(t)
	var mu sync.Mutex
	var seen []string
	files := map[string]string{"info": FileInfo, "docker": FileDocker, "vms": FileVMs, "array": FileArray,
		"disks": FileDisks, "shares": FileShares, "parityHistory": FileParity}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || r.Header.Get("x-api-key") != "k" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var body struct{ Query string }
		_ = json.Unmarshal(b, &body)
		mu.Lock()
		seen = append(seen, body.Query)
		mu.Unlock()
		for field, msg := range map[string]string{"webUiUrl": "Cannot query field \"webUiUrl\"", "versions": "Cannot query field \"versions\""} {
			if fail[field] && strings.Contains(body.Query, field) {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errors":[{"message":"` + strings.ReplaceAll(msg, `"`, `\"`) + `"}]}`))
				return
			}
		}
		if fail["vms"] && strings.Contains(body.Query, "vms") {
			_, _ = w.Write([]byte(`{"data":{"vms":null},"errors":[{"message":"VMs are not enabled","path":["vms"]}]}`))
			return
		}
		root := strings.Fields(strings.TrimPrefix(body.Query, "query {"))[0]
		if strings.Contains(body.Query, "networkInterfaces") {
			_, _ = w.Write(raw[FileNetwork])
			return
		}
		_, _ = w.Write(raw[files[root]])
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

func TestFetch(t *testing.T) {
	srv, seen := server(t, map[string]bool{"webUiUrl": true, "vms": true})
	c, err := New(config.Unraid{Common: config.Common{Name: "tower", URL: srv.URL}, APIKey: "k"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := collector.WithHealth(context.Background(), func(string) bool { return true })
	snap, err := c.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// docker: the first query was refused, the fallback without webUiUrl answered.
	n := 0
	for _, q := range *seen {
		if strings.Contains(q, "docker") {
			n++
		}
	}
	if n != 2 || len(snap.Guests) != 5 {
		t.Errorf("docker queries %d, guests %d", n, len(snap.Guests))
	}
	if len(snap.Health) == 0 || len(snap.HealthRead) != 1 {
		t.Errorf("health %d", len(snap.Health))
	}
	if !strings.Contains(strings.Join(snap.Warnings, "|"), "VMs are not enabled") {
		t.Errorf("warnings %v", snap.Warnings)
	}
	if snap.Devices[0].MgmtIP != "127.0.0.1" {
		t.Errorf("mgmt ip %q", snap.Devices[0].MgmtIP)
	}

	// Health not due: only the inventory queries.
	*seen = nil
	if _, err := c.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, q := range *seen {
		if strings.Contains(q, "array") || strings.Contains(q, "disks") {
			t.Errorf("health query sent when not due: %s", q)
		}
	}
}

func TestFetchBadKey(t *testing.T) {
	srv, _ := server(t, nil)
	c, _ := New(config.Unraid{Common: config.Common{Name: "tower", URL: srv.URL}, APIKey: "wrong"}, nil)
	_, err := c.Collect(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Viewer role") {
		t.Errorf("err = %v", err)
	}
}

// The array and cache pools have sizes; shares don't, but say which they're
// on (decision 0046).
func TestStorage(t *testing.T) {
	snap, err := parse("tower", load(t), "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]model.StorageArea{}
	for _, a := range snap.Storage {
		if a.Source != "tower" || a.DeviceKey != devKey {
			t.Errorf("area %+v", a)
		}
		got[a.Name] = a
	}
	if len(got) != 5 {
		t.Fatalf("storage %+v", snap.Storage)
	}
	if a := got["array"]; a.Kind != model.AreaArray || a.Used != 17578328064*1024 || a.Own != a.Used || a.Unsized {
		t.Errorf("array %+v", a)
	}
	if c := got["cache"]; c.Kind != model.AreaPool || c.Used != 835000000*1024 || c.Available != (976762532-835000000)*1024 {
		t.Errorf("cache %+v", c)
	}
	for name, on := range map[string]string{"appdata": "cache", "media": "array", "isos": "array"} {
		if s := got[name]; s.Kind != model.AreaShare || !s.Unsized || s.Used != 0 || s.In != on || s.Path != "/mnt/user/"+name {
			t.Errorf("share %+v", s)
		}
	}
	raw := load(t)
	delete(raw, FileShares)
	if snap, err = parse("tower", raw, ""); err != nil || len(snap.Storage) != 0 {
		t.Errorf("without shares: %+v %v", snap.Storage, err)
	}
}
