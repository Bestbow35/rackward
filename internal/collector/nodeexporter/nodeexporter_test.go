package nodeexporter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func fixture(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(filepath.Join("..", "..", "..", "testdata", "node_exporter", "synthetic-debian13"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func item(t *testing.T, s *collector.Snapshot, key string) model.Health {
	t.Helper()
	for _, h := range s.Health {
		if h.Key() == key {
			return h
		}
	}
	t.Fatalf("no health item %s", key)
	return model.Health{}
}

func TestParse(t *testing.T) {
	s, err := Parse("web-01", fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	d := s.Devices[0]
	if d.Name != "web-01" || d.Hostname != "web-01.example.com" || d.OS != "Debian GNU/Linux" || d.OSVersion != "13" ||
		d.Vendor != "LENOVO" || d.Model != "ThinkCentre M720q" || d.MgmtIP != "10.0.0.30" || !d.MayBeGuest || !d.Yields || d.Serial != "" {
		t.Errorf("device = %+v", d)
	}
	// docker0, lo and wg0 are left out; the bridge has the card's MAC, which stays the card's.
	want := map[string]string{"eno1": "02:00:00:00:30:01", "wlp2s0": "02:00:00:00:30:02", "br0": ""}
	if len(s.Interfaces) != len(want) {
		t.Errorf("interfaces = %+v", s.Interfaces)
	}
	for _, i := range s.Interfaces {
		if mac, ok := want[i.Name]; !ok || mac != i.MAC {
			t.Errorf("%s has MAC %q", i.Name, i.MAC)
		}
		if i.Name == "eno1" && (i.SpeedMbps != 1000 || !i.OperUp || i.Kind != model.IfEthernet) {
			t.Errorf("eno1 = %+v", i)
		}
	}
	u := s.Usage[0]
	if u.CPUs != 4 || u.CPUPct == nil || *u.CPUPct < 15.7 || *u.CPUPct > 15.9 || *u.MemUsed != 2<<30 || u.MemTotal != 8<<30 || u.UptimeS != 864000 || u.Outside {
		t.Errorf("usage = %+v", u)
	}
	// 100 GiB with 20 free, 15 of them for users: 80 of 95, as df says.
	if h := item(t, s, "filesystem//"); *h.UsedPct < 84.1 || *h.UsedPct > 84.3 || h.Status != model.HealthOK {
		t.Errorf("/ = %+v", h)
	}
	fs := 0
	for _, h := range s.Health {
		if !h.Yields {
			t.Errorf("%s doesn't yield", h.Key())
		}
		if h.Kind == model.HealthFilesystem {
			fs++
		}
	}
	if fs != 2 { // "/" and the pool; not the second mount, the share, the snap or /run
		t.Errorf("%d filesystems", fs)
	}
	item(t, s, "filesystem//tank")
	for key, w := range map[string]struct {
		status model.HealthStatus
		why    string
	}{
		"pool/md0":                {model.HealthDegraded, "1 of 2 disks missing or failed"},
		"pool/tank":               {model.HealthOK, ""},
		"disk/sda":                {model.HealthWarning, "8 pending sectors"},
		"disk/nvme0n1":            {model.HealthOK, ""},
		"sensor/Processor":        {model.HealthOK, ""},
		"sensor/NVMe drive nvme0": {model.HealthDegraded, "87 °C, critical at 85 °C"},
		"restart/system":          {model.HealthWarning, "a restart is needed to finish its updates"},
	} {
		if h := item(t, s, key); h.Status != w.status || strings.Join(h.Reasons, "; ") != w.why {
			t.Errorf("%s = %s %q", key, h.Status, h.Reasons)
		}
	}
	if h := item(t, s, "disk/nvme0n1"); *h.LifeLeftPct != 93 || *h.TempC != 41 {
		t.Errorf("nvme0n1 = %+v", h)
	}
	if up := s.Updates[0]; up.Packages != 14 || up.Notes != "3 of them close security holes" || up.Current != "" || up.Product != "Debian GNU/Linux" || up.Checked == nil {
		t.Errorf("updates = %+v", up)
	}
	if len(s.Warnings) != 0 {
		t.Errorf("warnings = %v", s.Warnings)
	}
}

// A container shows its host's hardware: none of it is the container's.
func TestInsideAContainer(t *testing.T) {
	raw := fixture(t)
	raw[FileMetrics] = []byte(strings.ReplaceAll(string(raw[FileMetrics]), "/dev/nvme0n1p2", "/dev/mapper/pve-vm--104--disk--0"))
	s, err := Parse("ct", raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range s.Health {
		if h.Kind != model.HealthFilesystem && h.Kind != model.HealthRestart {
			t.Errorf("%s is its host's", h.Key())
		}
	}
	if d := s.Devices[0]; d.Vendor != "" || d.Model != "" {
		t.Errorf("made by %s %s", d.Vendor, d.Model)
	}
	if u := s.Usage[0]; u.UptimeS != 0 || u.Load1 != nil {
		t.Errorf("usage = %+v", u)
	}
}

func TestDockerWithoutTheHostsNetwork(t *testing.T) {
	raw := fixture(t)
	raw[FileMetrics] = []byte(strings.ReplaceAll(string(raw[FileMetrics]), "web-01.example.com", "0123456789ab"))
	s, err := Parse("my-host", raw)
	if err != nil {
		t.Fatal(err)
	}
	if d := s.Devices[0]; d.Name != "my-host" || d.Hostname != "" || len(d.MACs) != 0 || len(s.Interfaces) != 0 || len(s.Warnings) != 1 {
		t.Errorf("device %+v, warnings %v", d, s.Warnings)
	}
}

func TestReadLine(t *testing.T) {
	for line, want := range map[string]sample{
		`a 1`:                       {name: "a", v: 1},
		`a{} 2.5e+03 1700000000000`: {name: "a", v: 2500},
		`a{b="c, d}",e="q\"\\",} 1`: {name: "a", v: 1, labels: map[string]string{"b": "c, d}", "e": `q"\`}},
		`# HELP a b`:                {}, `a{b="c} 1`: {}, `a NaN`: {}, `a{b=c} 1`: {}, `a`: {}, `{a="b"} 1`: {},
	} {
		got, ok := readLine(line)
		if ok != (want.name != "") || ok && (got.name != want.name || got.v != want.v) {
			t.Errorf("%s = %+v, %v", line, got, ok)
		}
		for k, v := range want.labels {
			if got.labels[k] != v {
				t.Errorf("%s: %s = %q", line, k, got.labels[k])
			}
		}
	}
}

func TestFetch(t *testing.T) {
	page := string(fixture(t)[FileMetrics])
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "me" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		asked = append(asked, r.Method+" "+r.URL.String())
		_, _ = w.Write([]byte("# HELP x\ngo_goroutines 8\n" + page))
	}))
	defer srv.Close()
	c, err := New(config.NodeExporter{Common: config.Common{Name: "x", URL: srv.URL}, Username: "me", Password: "pw"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.gap = 0
	raw, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw[FileMetrics]), "go_goroutines") {
		t.Error("a line nobody reads was kept")
	}
	if len(asked) != 2 || asked[0] != "GET /metrics?collect%5B%5D=cpu" || asked[1] != "GET /metrics" {
		t.Errorf("asked %v", asked)
	}
	if _, err := c.Parse(raw); err != nil {
		t.Error(err)
	}
	c, _ = New(config.NodeExporter{Common: config.Common{Name: "x", URL: srv.URL}}, nil)
	if _, err := c.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "login") {
		t.Errorf("without a login: %v", err)
	}
}

// A VM's virtual disk: the script says "not healthy" because there is no SMART at all (Debian 13, prometheus-node-exporter-collectors).
func TestVirtualDiskHasNoVerdict(t *testing.T) {
	metrics := func(available, enabled string) string {
		return `node_uname_info{nodename="vm-01",sysname="Linux",release="6.12",machine="x86_64"} 1
smartmon_device_info{disk="/dev/sda",type="scsi",vendor="QEMU",product="QEMU HARDDISK"} 1
smartmon_device_smart_available{disk="/dev/sda",type="scsi"} ` + available + `
smartmon_device_smart_enabled{disk="/dev/sda",type="scsi"} ` + enabled + `
smartmon_device_smart_healthy{disk="/dev/sda",type="scsi"} 0
`
	}
	for _, x := range []struct {
		available, enabled string
		want               int
	}{{"0", "0", 0}, {"1", "0", 0}, {"1", "1", 1}} {
		raw := fixture(t)
		raw[FileMetrics] = []byte(metrics(x.available, x.enabled))
		snap, err := Parse("vm-01", raw)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, h := range snap.Health {
			if h.Kind == model.HealthDisk {
				n++
			}
		}
		if n != x.want {
			t.Errorf("available %s, enabled %s: %d disks", x.available, x.enabled, n)
		}
	}
}
