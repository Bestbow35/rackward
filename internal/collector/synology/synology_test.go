package synology

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixtures = "../../../testdata/synology/7.2"

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParse(t *testing.T) {
	snap, err := Parse("nas-02", load(t))
	if err != nil {
		t.Fatal(err)
	}
	d := snap.Devices[0]
	if len(snap.Devices) != 1 || d.Kind != model.KindNAS || d.Name != "nas-02" || d.Vendor != "Synology" || d.Model != "DS920+" ||
		d.OS != "DSM" || d.OSVersion != "7.2.1-69057 Update 5" || d.Serial != "FAKE-SYNO-0001" {
		t.Errorf("device %+v", d)
	}
	ifs := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		ifs[i.Name] = i
	}
	if e := ifs["eth0"]; e.MAC != "02:00:00:00:22:01" || !e.OperUp || e.Kind != model.IfEthernet || e.PortIndex != 1 || e.Label != "LAN 1" {
		t.Errorf("eth0 %+v", e)
	}
	if _, ok := ifs["tun1000"]; ok {
		t.Error("a VPN tunnel is not a NIC")
	}
	if len(snap.Addresses) != 1 || snap.Addresses[0].IP != "10.0.0.22" || snap.Addresses[0].PrefixLen != 24 {
		t.Errorf("addresses %+v (link-local left out)", snap.Addresses)
	}

	guests := map[string]model.Device{}
	for _, g := range snap.Guests {
		guests[g.Key] = g
	}
	// Apps: the owner's packages only; DSM's own are left out.
	for _, k := range []string{"pkg:FileStation", "pkg:SMBService"} {
		if _, ok := guests[k]; ok {
			t.Errorf("%s is part of DSM", k)
		}
	}
	if g := guests["pkg:PlexMediaServer"]; g.GuestKind != model.GuestApp || g.Name != "Plex Media Server" || g.Status != model.StatusDown {
		t.Errorf("plex %+v", g)
	}
	if guests["pkg:ContainerManager"].Status != model.StatusUp {
		t.Error("running package is up")
	}
	if g := guests["ct:jellyfin"]; g.GuestKind != model.GuestContainer || g.Status != model.StatusUp || g.ParentKey != devKey {
		t.Errorf("jellyfin %+v", g)
	}
	if guests["ct:old-test"].Status != model.StatusDown {
		t.Error("exited container is down")
	}
	if len(guests) != 7 {
		t.Errorf("guests %d: %v", len(guests), guests)
	}
	hints := map[string]int{}
	for _, s := range snap.Services {
		hints[s.DeviceKey] = s.Port
	}
	if len(snap.Services) != 2 || hints["ct:jellyfin"] != 8096 || hints["ct:adguard"] != 3001 {
		t.Errorf("hints %+v (TCP host ports, UDP left out)", snap.Services)
	}

	h := map[string]model.Health{}
	for _, x := range snap.Health {
		h[x.Key()] = x
	}
	if p := h["pool/pool1"]; p.Status != model.HealthOK || p.Detail["raid"] != "shr" {
		t.Errorf("pool %+v", p)
	}
	if v := h["storage/volume1"]; v.Status != model.HealthOK || v.UsedPct == nil || int(*v.UsedPct) != 90 || v.Detail["pool"] != "pool1" {
		t.Errorf("volume1 %+v", v)
	}
	if v := h["storage/volume2"]; v.Status != model.HealthWarning || v.Reasons[0] != "volume attention" {
		t.Errorf("volume2 %+v", v)
	}
	if d := h["disk/sata1"]; d.Status != model.HealthOK || d.TempC == nil || *d.TempC != 34 || d.Detail["model"] != "Seagate ST4000VN008-2DR166" ||
		d.Detail["slot"] != "Drive 1" || d.Detail["pool"] != "pool1" || d.LifeLeftPct != nil {
		t.Errorf("sata1 %+v", d)
	}
	if d := h["disk/sata3"]; d.Status != model.HealthWarning || !strings.Contains(strings.Join(d.Reasons, ";"), "8 uncorrectable errors") ||
		strings.Join(d.Reasons, ";") != "SMART warning;8 uncorrectable errors" {
		t.Errorf("sata3 %+v", d)
	}
	if d := h["disk/nvme0n1"]; d.LifeLeftPct == nil || *d.LifeLeftPct != 97 {
		t.Errorf("nvme %+v", d)
	}
	if b := h["backup/Photos to cloud"]; b.Status != model.HealthOK || b.LastSuccess == nil ||
		!b.LastSuccess.Equal(time.Date(2026, 11, 23, 3, 0, 0, 0, time.Local)) || b.Detail["target"] != "cloud_image" {
		t.Errorf("backup 1 %+v", b)
	}
	if b := h["backup/Docker configs to USB"]; b.Status != model.HealthDegraded || b.Reasons[0] != "last backup failed" {
		t.Errorf("backup 2 %+v", b)
	}
	if b := h["backup/New task"]; b.Status != model.HealthWarning || b.LastSuccess == nil || !b.LastSuccess.IsZero() {
		t.Errorf("never-run backup %+v", b)
	}
	if len(snap.HealthRead) != 1 {
		t.Errorf("health read %v", snap.HealthRead)
	}
	if len(snap.Warnings) != 1 || !strings.Contains(snap.Warnings[0], "105") {
		t.Errorf("warnings %v", snap.Warnings)
	}
}

func TestOnlyReads(t *testing.T) {
	for _, r := range append(reads, backupStatus) {
		if !allowed(r.api, r.method) {
			t.Errorf("%s %s", r.api, r.method)
		}
		for _, w := range []string{"set", "create", "delete", "start", "stop", "backup", "cancel", "update", "upgrade", "install"} {
			if strings.EqualFold(r.method, w) {
				t.Errorf("%s %s is not a read", r.api, r.method)
			}
		}
	}
	if allowed("SYNO.Docker.Container", "stop") || allowed("SYNO.Backup.Task", "backup") || allowed("SYNO.API.Auth", "token") {
		t.Error("writes must not be allowed")
	}
}

type fake struct {
	mu      sync.Mutex
	raw     collector.Raw
	posts   []string // api/method of every POST
	gets    []string
	logouts int
	deny    map[string]int // api → error code
	loginOK bool
	reply   func(http.ResponseWriter, string, int) bool // override a read for one session
}

func (f *fake) server(t *testing.T) *httptest.Server {
	t.Helper()
	raw := f.raw
	if raw == nil {
		raw = load(t)
	}
	files := map[string]string{"SYNO.DSM.Info": FileInfo, "SYNO.DSM.Network": FileNetwork, "SYNO.Core.Package": FilePackages,
		"SYNO.Docker.Container": FileContainers, "SYNO.Storage.CGI.Storage": FileStorage, "SYNO.Backup.Task": FileBackups,
		"SYNO.Core.Share": FileShares, "SYNO.Core.System": FileSystemNetwork, "SYNO.Core.Network.Bond": FileBonds}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		api, method := r.Form.Get("api"), r.Form.Get("method")
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method == http.MethodPost {
			f.posts = append(f.posts, api+" "+method)
			if f.logouts != len(f.posts)-1 {
				t.Error("new login before logout")
			}
			if r.URL.Query().Get("passwd") != "" {
				t.Error("password in the URL")
			}
			if api == apiAuth && method == "login" && r.PostForm.Get("account") == "rackward" && r.PostForm.Get("passwd") == "pw" && f.loginOK {
				fmt.Fprintf(w, `{"data":{"sid":"test-sid-%d"},"success":true}`, len(f.posts))
				return
			}
			_, _ = w.Write([]byte(`{"error":{"code":400},"success":false}`))
			return
		}
		f.gets = append(f.gets, api+" "+method)
		switch {
		case api == apiInfo:
			if !strings.Contains(r.Form.Get("query"), "SYNO.Core.System") || !strings.Contains(r.Form.Get("query"), "SYNO.Core.Network.Bond") {
				t.Error("network API missing from discovery request")
			}
			_, _ = w.Write(raw[FileAPIs])
			return
		case r.Form.Get("_sid") != "test-sid-"+itoa(len(f.posts)):
			t.Error("stale or absent SID")
			_, _ = w.Write([]byte(`{"error":{"code":119},"success":false}`))
			return
		case api == apiAuth && method == "logout":
			f.logouts++
		}
		if f.reply != nil && f.reply(w, api+" "+method, len(f.posts)) {
			return
		}
		if api == apiAuth && method == "logout" {
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		if api == "SYNO.Core.System" && (r.Method != http.MethodGet || method != "info" ||
			r.Form.Get("version") != "1" || r.Form.Get("type") != `"network"`) {
			t.Error("expected GET SYNO.Core.System info v1 with JSON-quoted network type")
		}
		if api == "SYNO.Core.Network.Bond" && (r.Method != http.MethodGet || method != "list" || r.Form.Get("version") != "1") {
			t.Error("expected GET SYNO.Core.Network.Bond list v1")
		}
		if c := f.deny[api]; c != 0 {
			_, _ = w.Write([]byte(`{"error":{"code":` + itoa(c) + `},"success":false}`))
			return
		}
		if api == "SYNO.Backup.Task" && method == "status" {
			_, _ = w.Write(raw[BackupStatusFile(atoi(r.Form.Get("task_id")))])
			return
		}
		if b, ok := raw[files[api]]; ok {
			_, _ = w.Write(b)
			return
		}
		_, _ = w.Write([]byte(`{"error":{"code":102},"success":false}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestReadSessionRetry(t *testing.T) {
	const info = "SYNO.DSM.Info getinfo"
	for _, tc := range []struct {
		name, read     string
		code, sessions int
		wantErr        bool
	}{
		{"first read", info, 119, 2, false},
		{"late read", "SYNO.Backup.Task status", 119, 2, false},
		{"persistent", info, 119, 2, true},
		{"cancelled", info, 119, 1, true},
		{"other DSM error", info, 106, 1, true},
		{"HTTP failure", info, 0, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(collector.WithHealth(context.Background(), nil))
			defer cancel()
			f := &fake{loginOK: true}
			f.reply = func(w http.ResponseWriter, read string, session int) bool {
				if tc.name == "cancelled" && read == "SYNO.API.Auth logout" {
					cancel() // the first 119 arrived but the scan budget is now gone
				}
				if tc.name == "late read" && session == 2 && read == "SYNO.Core.Package list" {
					_, _ = w.Write([]byte(`{"error":{"code":105},"success":false}`))
					return true
				}
				if read != tc.read || (session > 1 && tc.name != "persistent") {
					return false
				}
				if tc.code == 0 {
					w.WriteHeader(http.StatusBadGateway)
				} else {
					fmt.Fprintf(w, `{"error":{"code":%d},"success":false}`, tc.code)
				}
				return true
			}
			srv := f.server(t)
			c, err := New(config.Synology{Common: config.Common{Name: "nas-02", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := c.Fetch(ctx)
			if (err != nil) != tc.wantErr || len(f.posts) != tc.sessions || f.logouts != tc.sessions {
				t.Fatalf("fetch %v, posts %v, logouts %d", err, f.posts, f.logouts)
			}
			if err != nil {
				if raw != nil || strings.Contains(err.Error(), "test-sid-") || strings.Contains(err.Error(), "_sid") {
					t.Fatal("returned partial data or exposed a session")
				}
				return
			}
			if raw[FileInfo] == nil || raw[FileStorage] == nil || raw[FileBackups] == nil || raw[FileAPIs] == nil {
				t.Fatal("incomplete replay after retry")
			}
			if tc.name == "late read" && raw[FilePackages] != nil {
				t.Fatal("leaked packages from the rejected session")
			}
		})
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func TestFetch(t *testing.T) {
	f := &fake{loginOK: true, deny: map[string]int{"SYNO.Virtualization.Guest": 105}}
	srv := f.server(t)
	c, err := New(config.Synology{Common: config.Common{Name: "nas-02", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := collector.WithHealth(context.Background(), func(string) bool { return true })
	snap, err := c.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.posts) != 1 || f.posts[0] != "SYNO.API.Auth login" {
		t.Errorf("POSTs %v: the login is the only one", f.posts)
	}
	if f.logouts != 1 {
		t.Errorf("logouts %d", f.logouts)
	}
	if len(snap.Health) == 0 || len(snap.Guests) != 7 {
		t.Errorf("health %d, guests %d", len(snap.Health), len(snap.Guests))
	}
	n := 0
	for _, g := range f.gets {
		if g == "SYNO.Backup.Task status" {
			n++
		}
	}
	if n != 3 {
		t.Errorf("backup status reads %d", n)
	}
	if !strings.Contains(strings.Join(snap.Warnings, "|"), "Virtualization") {
		t.Errorf("warnings %v", snap.Warnings)
	}
}

func TestFetchNotAdmin(t *testing.T) {
	f := &fake{loginOK: true, deny: map[string]int{"SYNO.Storage.CGI.Storage": 105, "SYNO.Virtualization.Guest": 105}}
	srv := f.server(t)
	c, _ := New(config.Synology{Common: config.Common{Name: "nas-02", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
	snap, err := c.Collect(collector.WithHealth(context.Background(), func(string) bool { return true }))
	if err != nil {
		t.Fatal(err)
	}
	w := strings.Join(snap.Warnings, "|")
	if !strings.Contains(w, "administrators group") {
		t.Errorf("warnings %v", snap.Warnings)
	}
	// Backups still read: health is fresh for what the user can see.
	if len(snap.HealthRead) != 1 {
		t.Errorf("health read %v", snap.HealthRead)
	}
	for _, h := range snap.Health {
		if h.Kind != model.HealthBackup {
			t.Errorf("unexpected %s", h.Key())
		}
	}
}

func TestFetchHealthFlaky(t *testing.T) {
	f := &fake{loginOK: true, deny: map[string]int{"SYNO.Storage.CGI.Storage": 100}}
	srv := f.server(t)
	c, _ := New(config.Synology{Common: config.Common{Name: "nas-02", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
	snap, err := c.Collect(collector.WithHealth(context.Background(), func(string) bool { return true }))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Health) != 0 || len(snap.HealthRead) != 0 {
		t.Errorf("a failed health read keeps what's stored: %d items, read %v", len(snap.Health), snap.HealthRead)
	}
}

func TestFetchLoginRefused(t *testing.T) {
	f := &fake{}
	srv := f.server(t)
	c, _ := New(config.Synology{Common: config.Common{Name: "nas-02", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
	_, err := c.Collect(context.Background())
	if err == nil || !strings.Contains(err.Error(), "wrong username or password") {
		t.Errorf("err %v", err)
	}
	if len(f.posts) != 1 || f.logouts != 0 {
		t.Errorf("login refused: posts %v logouts %d", f.posts, f.logouts)
	}
}

// M18: Hyper Backup tasks are the NAS's backup jobs too.
func TestBackupJobs(t *testing.T) {
	snap, err := Parse("syn", load(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Backups) != 1 || len(snap.Backups[0].Jobs) != 3 {
		t.Fatalf("backups %+v", snap.Backups)
	}
	j := snap.Backups[0].Jobs
	if j[0].LastStatus != model.BackupOK || j[0].LastSuccess == nil || j[1].LastStatus != model.BackupFailed ||
		j[1].LastSuccess != nil || j[2].LastRun != nil || j[2].LastStatus != "" {
		t.Errorf("jobs %+v", j)
	}
}

// Data scrubbing is upkeep: DSM then says so in place of the pool's and the volume's state (issue 14). A failed drive
// still counts, and a paused scrub isn't one that runs.
func TestScrubbing(t *testing.T) {
	for _, x := range []struct {
		scrub  string
		failed int
		want   model.HealthStatus
		runs   bool
	}{{"manual_running", 0, model.HealthOK, true}, {"schedule_paused", 0, model.HealthOK, false}, {"manual_running", 1, model.HealthDegraded, true}} {
		snap := collector.NewSnapshot("nas-02", Kind)
		raw := collector.Raw{FileStorage: fmt.Appendf(nil, `{"data": {"storagePools": [{"id": "reuse_1", "num_id": 1, "status": "background_scrubbing",
			"scrubbingStatus": %q, "disk_failure_number": %d, "progress": {"step": "waiting", "percent": "42.25"}}],
			"volumes": [{"id": "volume_1", "vol_path": "/volume1", "pool_path": "reuse_1", "status": "background_scrubbing"}]}, "success": true}`, x.scrub, x.failed)}
		if err := parseStorage(snap, raw); err != nil {
			t.Fatal(err)
		}
		if len(snap.Health) != 2 || snap.Health[0].Status != x.want || (snap.Health[0].Detail["scrubbing"] != nil) != x.runs ||
			snap.Health[1].Status != model.HealthOK || len(snap.Health[1].Reasons) != 0 {
			t.Errorf("%s, %d failed: %+v", x.scrub, x.failed, snap.Health)
		}
	}
}

// Volumes have sizes; shared folders their own where DSM counts it (btrfs),
// and none otherwise (decision 0046).
func TestStorage(t *testing.T) {
	snap, err := parse("syn", load(t), "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]model.StorageArea{}
	for _, a := range snap.Storage {
		if a.Source != "syn" || a.DeviceKey != devKey {
			t.Errorf("area %+v", a)
		}
		got[a.Name] = a
	}
	if len(got) != 6 {
		t.Fatalf("storage %+v", snap.Storage)
	}
	v := got["volume1"]
	if v.Kind != model.AreaVolume || v.Used != 6905000000000 || v.Own != v.Used || v.Unsized {
		t.Errorf("volume %+v", v)
	}
	m := got["media"]
	if m.Kind != model.AreaShare || m.Unsized || m.Used != int64(5240000.5*(1<<20)) || m.In != "volume1" ||
		m.Path != "/volume1/media" || m.Available != 7672030584832-6905000000000 || m.Own != 0 {
		t.Errorf("media %+v", m)
	}
	if d := got["downloads"]; d.Used != 819200<<20 {
		t.Errorf("downloads %+v", d)
	}
	// No figure, so no size; an empty folder on btrfs really is empty.
	if s := got["surveillance"]; !s.Unsized || s.Used != 0 || s.In != "volume2" {
		t.Errorf("surveillance %+v", s)
	}
	if h := got["homes"]; h.Unsized || h.Used != 0 {
		t.Errorf("homes %+v", h)
	}
}

// A shared folder read that fails for now reports no storage (the last
// reading stays); one the user may not read leaves the volumes.
func TestStorageSharesFailed(t *testing.T) {
	raw := load(t)
	delete(raw, FileShares)
	snap, err := parse("syn", raw, "")
	if err != nil || len(snap.Storage) != 2 {
		t.Fatalf("denied: %+v %v", snap.Storage, err)
	}
	raw[FileSharesFailed] = []byte("timeout\n")
	if snap, err = parse("syn", raw, ""); err != nil || len(snap.Storage) != 0 || len(snap.Health) == 0 {
		t.Fatalf("failed: %+v %v", snap.Storage, err)
	}
}

// A drive that doesn't say everything, or a NAS that says nothing about its drives this time, is no reason to call a
// warning over (discussion 38).
func TestNotAllWasRead(t *testing.T) {
	disk := func(raw collector.Raw, name string) (*model.Health, *collector.Snapshot) {
		t.Helper()
		snap, err := Parse("nas-02", raw)
		if err != nil {
			t.Fatal(err)
		}
		for i := range snap.Health {
			if h := &snap.Health[i]; h.Kind == model.HealthDisk && h.Name == name {
				return h, snap
			}
		}
		return nil, snap
	}
	h, snap := disk(load(t), "sata3")
	if h == nil || h.Status != model.HealthWarning || h.Partial || len(snap.HealthPartly) != 0 {
		t.Fatalf("all of it was read: %+v, partly %v", h, snap.HealthPartly)
	}
	for _, field := range []string{"unc", "smart_status"} {
		raw := load(t)
		var v map[string]any
		if err := json.Unmarshal(raw[FileStorage], &v); err != nil {
			t.Fatal(err)
		}
		delete(v["data"].(map[string]any)["disks"].([]any)[2].(map[string]any), field)
		b, _ := json.Marshal(v)
		raw[FileStorage] = b
		if h, _ := disk(raw, "sata3"); h == nil || !h.Partial {
			t.Errorf("without %s: %+v", field, h)
		}
	}
	raw := load(t)
	delete(raw, FileStorage)
	if h, snap := disk(raw, "sata3"); h != nil || len(snap.HealthRead) != 1 || len(snap.HealthPartly) != 1 {
		t.Errorf("without the storage: %+v, read %v, partly %v", h, snap.HealthRead, snap.HealthPartly)
	}
}
