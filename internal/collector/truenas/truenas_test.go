package truenas

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixtures = "../../../testdata/truenas/25.10"

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParse(t *testing.T) {
	snap, err := Parse("nas", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Devices) != 1 {
		t.Fatalf("devices = %d", len(snap.Devices))
	}
	d := snap.Devices[0]
	if d.Kind != model.KindNAS || d.Vendor != "Dell" || d.Model != "PowerEdge R740xd2" || d.OS != "TrueNAS" ||
		d.OSVersion != "25.10.3" || !strings.HasPrefix(d.Serial, "SN-FAKE-") || d.Hostname == "" {
		t.Errorf("device = %+v", d)
	}
	ifs := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		ifs[i.Name] = i
	}
	// Members carry their permanent MAC (ens2f1's current one is the bond's); the bond has none.
	if a, b := ifs["ens2f0"], ifs["ens2f1"]; a.BondParent != "bond0" || b.BondParent != "bond0" || a.MAC == "" || b.MAC == "" ||
		a.MAC == b.MAC || !a.OperUp || a.SpeedMbps != 10000 || a.Kind != model.IfEthernet {
		t.Errorf("members = %+v / %+v", a, b)
	}
	if b := ifs["bond0"]; b.Kind != model.IfBond || b.MAC != "" {
		t.Errorf("bond0 = %+v", b)
	}
	if v := ifs["vlan40"]; v.Kind != model.IfVLAN || v.NativeVLAN != 40 {
		t.Errorf("vlan40 = %+v", v)
	}
	if ifs["eno1"].OperUp {
		t.Error("eno1 is down in the recording")
	}
	if len(snap.Addresses) != 2 {
		t.Errorf("addresses = %+v (link-local dropped)", snap.Addresses)
	}

	if len(snap.HealthRead) != 1 {
		t.Fatalf("health read = %v", snap.HealthRead)
	}
	hs := map[string]model.Health{}
	n := map[model.HealthKind]int{}
	for _, h := range snap.Health {
		hs[h.Key()] = h
		n[h.Kind]++
		if h.Status != model.HealthOK {
			t.Errorf("%s: %s %v (the lab is healthy)", h.Key(), h.Status, h.Reasons)
		}
	}
	if n[model.HealthPool] != 4 || n[model.HealthDisk] != 26 {
		t.Errorf("counts = %v", n)
	}
	if p := hs["pool/boot-pool"]; p.LastScrub == nil || p.UsedPct == nil {
		t.Errorf("boot-pool = %+v", p)
	}
	if p := hs["pool/Home"]; p.LastScrub == nil || p.LastScrub.Year() != 2026 || p.UsedPct == nil || *p.UsedPct < 30 || *p.UsedPct > 40 {
		t.Errorf("Home = %+v", p)
	}
	if d := hs["disk/sdr"]; d.Detail["pool"] != "Home" || d.TempC == nil || d.Detail["state"] != "ONLINE" {
		t.Errorf("sdr = %+v", d)
	}
	for pool, want := range map[string]string{"Home": "raidz2", "ProxMox-Back-Up": "raidz1", "SSD_FAST": "6 × mirror"} {
		if got := hs["pool/"+pool].Detail["layout"]; got != want {
			t.Errorf("%s layout = %v, want %q", pool, got, want)
		}
	}
}

func TestParseProblems(t *testing.T) {
	raw := load(t)
	var pools []map[string]any
	if err := json.Unmarshal(raw[FilePools], &pools); err != nil {
		t.Fatal(err)
	}
	// Home: a disk pulled out of its RAIDZ2 and being resilvered onto a spare.
	p := pools[0]
	p["status"], p["healthy"] = "DEGRADED", false
	detail := "One or more devices has been removed"
	p["status_detail"] = detail
	p["scan"] = map[string]any{"function": "RESILVER", "state": "SCANNING", "percentage": 42.0, "errors": 0}
	leaf := p["topology"].(map[string]any)["data"].([]any)[0].(map[string]any)["children"].([]any)[0].(map[string]any)
	leaf["status"] = "REMOVED"
	pulled := leaf["disk"].(string)
	leaf2 := p["topology"].(map[string]any)["data"].([]any)[0].(map[string]any)["children"].([]any)[1].(map[string]any)
	leaf2["stats"].(map[string]any)["checksum_errors"] = 3
	b, _ := json.Marshal(pools)
	raw[FilePools] = b
	raw[FileAlerts] = []byte(`[{"klass":"SMARTSpareBlockCount","level":"CRITICAL","formatted":"Device: /dev/sdj, spare block count below threshold","dismissed":false},
		{"klass":"HasUpdate","level":"INFO","formatted":"update at 10.9.9.9","dismissed":false},
		{"klass":"SMARTUncorrectedErrors","level":"WARNING","formatted":"Device /dev/sdjj has errors","dismissed":true}]`)

	snap, err := Parse("nas", raw)
	if err != nil {
		t.Fatal(err)
	}
	hs := map[string]model.Health{}
	for _, h := range snap.Health {
		hs[h.Key()] = h
	}
	home := hs["pool/Home"]
	why := strings.Join(home.Reasons, "; ")
	if home.Status != model.HealthDegraded || !strings.Contains(why, "pool DEGRADED") || !strings.Contains(why, detail) ||
		!strings.Contains(why, "resilvering (42%)") || !strings.Contains(why, pulled+" REMOVED") {
		t.Errorf("Home = %s %q", home.Status, why)
	}
	if home.LastScrub != nil {
		t.Error("a resilver isn't a scrub")
	}
	if d := hs["disk/"+pulled]; d.Status != model.HealthDegraded || d.Reasons[0] != "REMOVED in pool Home" {
		t.Errorf("pulled disk = %+v", d)
	}
	if d := hs["disk/"+leaf2["disk"].(string)]; d.Status != model.HealthWarning || !strings.Contains(d.Reasons[0], "3 checksum") {
		t.Errorf("disk with errors = %+v", d)
	}
	if d := hs["disk/sdj"]; d.Status != model.HealthDegraded || !strings.Contains(d.Reasons[len(d.Reasons)-1], "spare block") {
		t.Errorf("sdj with a critical SMART alert = %+v", d)
	}
}

func TestOnlyReadMethods(t *testing.T) {
	c := &rpcConn{}
	if _, err := c.Call(context.Background(), "pool.scrub.run", "Home"); !errors.Is(err, ErrNotRead) {
		t.Fatalf("a write method must be refused before sending, got %v", err)
	}
	if roles := writeRoles([]byte(`{"privilege":{"roles":{"$set":["READONLY_ADMIN","DATASET_READ","SHARING_WRITE"]}}}`)); !slices.Equal(roles, []string{"SHARING_WRITE"}) {
		t.Errorf("write roles = %v", roles)
	}
}

// A fake TrueNAS: /api/versions over HTTPS, JSON-RPC over the WebSocket.
func fakeNAS(t *testing.T, raw collector.Raw) (*httptest.Server, *[]string) {
	var mu sync.Mutex
	var methods []string
	byMethod := map[string]string{"system.info": FileSystemInfo, "interface.query": FileInterfaces, "pool.query": FilePools,
		"boot.get_state": FileBootPool, "disk.query": FileDisks, "disk.temperatures": FileTemps, "alert.list": FileAlerts,
		"app.query": FileApps, "docker.network.query": "networks"}
	up := websocket.Upgrader{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/versions" {
			_, _ = w.Write([]byte(`["v25.04.0","v25.10.2","v26.04.0"]`))
			return
		}
		if r.URL.Path != "/api/v25.10.2" {
			t.Errorf("connected to %s, want the newest known version", r.URL.Path)
		}
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = ws.Close() }()
		authed := false
		for {
			var req struct {
				ID     int64  `json:"id"`
				Method string `json:"method"`
				Params []any  `json:"params"`
			}
			if ws.ReadJSON(&req) != nil {
				return
			}
			mu.Lock()
			methods = append(methods, req.Method)
			mu.Unlock()
			_ = ws.WriteJSON(map[string]any{"jsonrpc": "2.0", "method": "collection_update", "params": map[string]any{}}) // noise
			var result any
			switch {
			case req.Method == "auth.login_with_api_key":
				authed = len(req.Params) == 1 && req.Params[0] == "key"
				result = authed
			case !authed:
				_ = ws.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32001, "message": "Not authenticated"}})
				continue
			case req.Method == "auth.me":
				result = map[string]any{"privilege": map[string]any{"roles": map[string]any{"$set": []string{"READONLY_ADMIN"}}}}
			default:
				result = json.RawMessage(raw[byMethod[req.Method]])
			}
			_ = ws.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		}
	}))
	return srv, &methods
}

func TestCollect(t *testing.T) {
	srv, methods := fakeNAS(t, load(t))
	defer srv.Close()
	c, err := New(config.TrueNAS{Common: config.Common{Name: "nas", URL: srv.URL, Insecure: true}, APIKey: "key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Health) != 0 || len(snap.Interfaces) != 6 || snap.Devices[0].MgmtIP != "127.0.0.1" {
		t.Errorf("not due: %d health, %d interfaces, mgmt %q", len(snap.Health), len(snap.Interfaces), snap.Devices[0].MgmtIP)
	}
	snap, err = c.Collect(collector.WithHealth(context.Background(), nil))
	if err != nil || len(snap.Health) != 30 {
		t.Fatalf("due: %v, %d health items", err, len(snap.Health))
	}
	for _, m := range *methods {
		if !slices.Contains(readMethods, m) {
			t.Errorf("sent %s", m)
		}
	}
	if n := strings.Count(strings.Join(*methods, " "), "auth.me"); n != 1 {
		t.Errorf("roles checked %d times, want once", n)
	}

	bad, err := New(config.TrueNAS{Common: config.Common{Name: "nas", URL: srv.URL, Insecure: true}, APIKey: "wrong"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.Collect(context.Background()); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Errorf("wrong key: %v", err)
	}
}

// What 25.10.8 does: the pinned older API version refuses interface.query, the
// newest served one answers.
func TestCollectBrokenPinnedVersion(t *testing.T) {
	raw := load(t)
	var asked []string
	var mu sync.Mutex
	up := websocket.Upgrader{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/versions" {
			_, _ = w.Write([]byte(`["v25.10.2","v25.10.9"]`))
			return
		}
		mu.Lock()
		asked = append(asked, r.URL.Path)
		mu.Unlock()
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = ws.Close() }()
		for {
			var req struct {
				ID     int64  `json:"id"`
				Method string `json:"method"`
			}
			if ws.ReadJSON(&req) != nil {
				return
			}
			reply := map[string]any{"jsonrpc": "2.0", "id": req.ID}
			switch req.Method {
			case "auth.login_with_api_key":
				reply["result"] = true
			case "system.info":
				reply["result"] = json.RawMessage(raw[FileSystemInfo])
			case "interface.query":
				if r.URL.Path == "/api/v25.10.2" {
					reply["error"] = map[string]any{"code": -32603, "message": "Failed to JSON serialize server message"}
				} else {
					reply["result"] = json.RawMessage(raw[FileInterfaces])
				}
			default:
				reply["result"] = map[string]any{}
			}
			_ = ws.WriteJSON(reply)
		}
	}))
	defer srv.Close()
	c, err := New(config.TrueNAS{Common: config.Common{Name: "nas", URL: srv.URL, Insecure: true}, APIKey: "key"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect(context.Background())
	if err != nil || len(snap.Interfaces) != 6 {
		t.Fatalf("collect: %v (%+v)", err, snap)
	}
	if !slices.Equal(asked, []string{"/api/v25.10.2", "/api/v25.10.9"}) {
		t.Errorf("asked %v", asked)
	}
}
