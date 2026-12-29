package qnap

import (
	"context"
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const fixtures = "../../../testdata/qnap/5.2"

func load(t *testing.T) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParse(t *testing.T) {
	snap, err := Parse("nas-03", load(t))
	if err != nil {
		t.Fatal(err)
	}
	d := snap.Devices[0]
	if len(snap.Devices) != 1 || d.Kind != model.KindNAS || d.Name != "nas-03" || d.Vendor != "QNAP" || d.Model != "TS-h886" ||
		d.OS != "QuTS hero" || d.OSVersion != "h5.2.10.3577 build 20260731" || d.Serial != "FAKE-QNAP-0001" {
		t.Errorf("device %+v", d)
	}
	if len(snap.Interfaces) != 2 || !snap.Interfaces[0].OperUp || snap.Interfaces[0].MAC != "02:00:00:00:24:01" || snap.Interfaces[1].OperUp {
		t.Errorf("interfaces %+v", snap.Interfaces)
	}
	if len(snap.Addresses) != 1 || snap.Addresses[0].IP != "10.0.0.24" || snap.Addresses[0].PrefixLen != 24 {
		t.Errorf("addresses %+v", snap.Addresses)
	}
	u := snap.Usage[0]
	if *u.CPUPct != 12.5 || u.MemTotal != 16<<30 || *u.MemUsed != 12<<30 || u.UptimeS != 176405 {
		t.Errorf("usage %+v", u)
	}
	if up := snap.Updates[0]; up.Product != "QNAP QuTS hero" || up.Latest != "h5.2.11.3661 build 20261023" {
		t.Errorf("update %+v", up)
	}

	health := map[string]model.Health{}
	for _, h := range snap.Health {
		health[string(h.Kind)+" "+h.Name] = h
	}
	if len(health) != 7 {
		t.Errorf("want 1 pool, 3 volumes, 3 drives (the empty bay left out), got %v", health)
	}
	if p := health["pool pool1"]; p.Status != model.HealthOK || *p.UsedPct != 75 {
		t.Errorf("pool %+v", p)
	}
	// 400 of 1000 GB used, but the pool has only 300 GB left.
	if v := health["storage media"]; v.Status != model.HealthOK || int(*v.UsedPct) != 57 {
		t.Errorf("volume media %+v %v", v, *v.UsedPct)
	}
	if v := health["storage DataVol"]; v.Status != model.HealthDegraded {
		t.Errorf("volume DataVol %+v", v)
	}
	if v := health["storage vault"]; v.UsedPct != nil { // locked: no size
		t.Errorf("volume vault %+v", v)
	}
	if h := health[`disk 3.5" SATA HDD 1`]; h.Status != model.HealthOK || *h.TempC != 34 || h.Detail["serial"] != "FAKE-DISK-0001" {
		t.Errorf("disk 1 %+v", h)
	}
	if h := health[`disk 3.5" SATA HDD 2`]; h.Status != model.HealthWarning {
		t.Errorf("disk 2 %+v", h)
	}
	if h := health[`disk 2.5" SATA SSD 1`]; h.Status != model.HealthDegraded || !h.Partial {
		t.Errorf("disk 3 %+v", h)
	}

	areas := map[string]model.StorageArea{}
	for _, a := range snap.Storage {
		areas[a.Name] = a
	}
	// "media" is a volume and its folder: listed once. DataVol holds two folders.
	if len(snap.Storage) != 4 || areas["media"].Kind != model.AreaShare || areas["media"].Used != 400<<30 ||
		areas["media"].Available != 300<<30 || areas["media"].In != "pool1" {
		t.Errorf("areas %+v", snap.Storage)
	}
	if areas["DataVol"].Kind != model.AreaVolume || areas["Public"].In != "DataVol" || areas["Web"].Used != 40<<30 {
		t.Errorf("areas %+v", snap.Storage)
	}
	if len(snap.HealthRead) != 1 || len(snap.HealthPartly) != 0 {
		t.Errorf("health read %v, partly %v", snap.HealthRead, snap.HealthPartly)
	}
}

// On QTS a pool is handed out to thick volumes: that isn't how full it is. One
// thin volume in it and it is again.
func TestPoolFill(t *testing.T) {
	for _, tc := range []struct {
		second string
		filled bool
	}{{"qnap_thick", false}, {"qnap_thin", true}} {
		raw := load(t)
		raw[FilePools] = []byte(`{"pools":[{"id":"1","status":"0","capacity":"1000","allocated":"1000","free":"0"}],
"volumes":[{"volume":"1","pool":"1","type":"qnap_thick"},{"volume":"2","pool":"1","type":"` + tc.second + `"}]}`)
		snap, err := Parse("nas-03", raw)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range snap.Health {
			if h.Kind == model.HealthPool && (h.UsedPct != nil) != tc.filled {
				t.Errorf("%s: pool %+v", tc.second, h)
			}
		}
	}
}

// A thick volume has its room already: a pool that is all handed out doesn't fill it.
func TestThickVolumeInFullPool(t *testing.T) {
	raw := load(t)
	raw[FilePools] = []byte(`{"pools":[{"id":"1","status":"0","capacity":"1000","allocated":"1000","free":"0"}],
"volumes":[{"volume":"1","pool":"1","thin":"no"}]}`)
	snap, err := Parse("nas-03", raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range snap.Health {
		if h.Kind == model.HealthStorage && h.Name == "media" && int(*h.UsedPct) != 40 {
			t.Errorf("media is %v%% full", *h.UsedPct)
		}
	}
}

func TestOnlyReads(t *testing.T) {
	for _, r := range []string{readSystem, readUpdate, readVolumes, readDisks, readPoolIndex, readVolumeIndex, readPool + "1"} {
		if !allowed(r) {
			t.Error(r)
		}
	}
	for _, r := range []string{readPool + "1&func=remove", readPool, "/cgi-bin/disk/disk_manage.cgi?func=remove",
		"/cgi-bin/sys/sysRequest.cgi?subfunc=power_mgmt&apply=restart", readSystem + "&apply=1"} {
		if allowed(r) {
			t.Error("must not be allowed: " + r)
		}
	}
}

// A trunk's members repeat its address: it is listed once, on the trunk.
func TestTrunk(t *testing.T) {
	s, err := systemFrom([]byte(`<QDocRoot><authPassed>1</authPassed><model><displayModelName>TS-864eU</displayModelName></model>
<func><ownContent><root><nic_cnt>2</nic_cnt>
<ifname1>eth0</ifname1><eth_status1>1</eth_status1><eth_ip1>10.0.0.24</eth_ip1><eth_mask1>255.255.255.0</eth_mask1>
<ifname2>eth1</ifname2><eth_status2>1</eth_status2><eth_ip2>10.0.0.24</eth_ip2><eth_mask2>255.255.255.0</eth_mask2>
<bonding_list><bonding_info><ifname>bond0</ifname><dname>Adapter 1+2</dname><if_status>1</if_status><if_ip>10.0.0.24</if_ip>
<if_mask>255.255.255.0</if_mask><if_member_info><if_member1>eth0</if_member1><if_member2>eth1</if_member2></if_member_info>
</bonding_info></bonding_list></root></ownContent></func></QDocRoot>`))
	if err != nil {
		t.Fatal(err)
	}
	raw := collector.Raw{}
	if raw[FileSystem], err = encode(s); err != nil {
		t.Fatal(err)
	}
	snap, err := Parse("nas-03", raw)
	if err != nil {
		t.Fatal(err)
	}
	ifs := map[string]model.Interface{}
	for _, i := range snap.Interfaces {
		ifs[i.Name] = i
	}
	if len(ifs) != 3 || ifs["bond0"].Kind != model.IfBond || ifs["eth0"].BondParent != "bond0" || ifs["eth1"].BondParent != "bond0" {
		t.Errorf("interfaces %+v", snap.Interfaces)
	}
	if len(snap.Addresses) != 1 || snap.Addresses[0].Interface != "bond0" {
		t.Errorf("addresses %+v", snap.Addresses)
	}
}

func TestSystemXML(t *testing.T) {
	s, err := systemFrom([]byte(`<?xml version="1.0"?><QDocRoot><authPassed><![CDATA[1]]></authPassed>
<model><displayModelName><![CDATA[TS-464]]></displayModelName></model><firmware><version><![CDATA[5.2.0]]></version></firmware>
<func><ownContent><root><server_name><![CDATA[nas-03]]></server_name><nic_cnt>2</nic_cnt><ifname1>eth0</ifname1>
<eth_status1>1</eth_status1><eth_mac1>02:00:00:00:24:01</eth_mac1></root></ownContent></func></QDocRoot>`))
	if err != nil {
		t.Fatal(err)
	}
	if s.Model != "TS-464" || s.OS != "" || s.Hostname != "nas-03" || len(s.NICs) != 1 || s.NICs[0].MAC != "02:00:00:00:24:01" {
		t.Errorf("%+v", s)
	}
}

// fake is a NAS that answers in XML; deny names reads it refuses, fail reads it breaks on.
type fake struct {
	mu         sync.Mutex
	gets       []string
	logouts    int
	deny, fail string
}

const root = `<?xml version="1.0"?><QDocRoot><authPassed><![CDATA[1]]></authPassed>`

func (f *fake) answer(query string) string {
	switch {
	case strings.Contains(query, "subfunc=sysinfo"):
		return `<model><displayModelName>TS-464</displayModelName></model><firmware><version>5.2.0</version></firmware>
<func><ownContent><root><server_name>nas-03</server_name></root></ownContent></func>`
	case strings.Contains(query, "disk_usage"):
		return `<volumeList><volume><volumeValue>1</volumeValue><volumeLabel>DataVol1</volumeLabel><volumeStatus>0</volumeStatus></volume></volumeList>
<volumeUseList><volumeUse><volumeValue>1</volumeValue><total_size>100</total_size><free_size>40</free_size>
<folder_element><sharename>Public</sharename><used_size>50</used_size></folder_element></volumeUse></volumeUseList>`
	case strings.Contains(query, "all_hd_data"):
		return `<Disk_Info><entry><HDNo>0:1</HDNo><Health>OK</Health><Model>X</Model><Temperature><oC>30</oC></Temperature></entry></Disk_Info>`
	case strings.Contains(query, "extra_pool_index"):
		return `<Pool_Index><row><poolID>1</poolID></row><row><poolID>288</poolID></row></Pool_Index>`
	case strings.Contains(query, "Pool_Info"):
		return `<Pool_Index><row><poolID>1</poolID><pool_status>0</pool_status><capacity_bytes>200</capacity_bytes></row></Pool_Index>`
	case strings.Contains(query, "extra_vol_index"):
		return `<Volume_Index><row><vol_no>1</vol_no><poolID>1</poolID></row></Volume_Index>`
	case strings.Contains(query, "firm_update"):
		return `<func><ownContent><newVersion></newVersion></ownContent></func>`
	}
	return ""
}

func (f *fake) server(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.URL.Path {
		case pathLogin:
			if r.Method != http.MethodPost || r.URL.RawQuery != "" {
				t.Error("login must be a POST with nothing in the URL")
			}
			if r.PostFormValue("pwd") != base64.StdEncoding.EncodeToString([]byte("secret")) {
				_, _ = w.Write([]byte(`<QDocRoot><authPassed>0</authPassed></QDocRoot>`))
				return
			}
			_, _ = w.Write([]byte(root + `<authSid>sid123</authSid></QDocRoot>`))
		case pathLogout:
			f.logouts++
		default:
			if r.Method != http.MethodGet || r.URL.Query().Get("sid") != "sid123" {
				t.Errorf("%s %s", r.Method, r.URL)
			}
			read := strings.TrimSuffix(r.URL.RequestURI(), "&sid=sid123")
			if !allowed(read) {
				t.Error("not allow-listed: " + read)
			}
			f.gets = append(f.gets, read)
			switch {
			case f.deny != "" && strings.Contains(read, f.deny):
				_, _ = w.Write([]byte(`<QDocRoot><authPassed>0</authPassed></QDocRoot>`))
			case f.fail != "" && strings.Contains(read, f.fail):
				http.Error(w, "busy", http.StatusInternalServerError)
			default:
				_, _ = w.Write([]byte(root + f.answer(read) + `</QDocRoot>`))
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fetch(t *testing.T, f *fake, password string, health bool) (*collector.Snapshot, error) {
	t.Helper()
	c, err := New(config.QNAP{Common: config.Common{Name: "nas-03", URL: f.server(t).URL}, Username: "rackward", Password: password},
		slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if health {
		ctx = collector.WithHealth(ctx, nil)
	}
	return c.Collect(ctx)
}

func TestFetch(t *testing.T) {
	f := &fake{}
	snap, err := fetch(t, f, "secret", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Health) != 3 || len(snap.Storage) != 2 || len(snap.Updates) != 1 || len(snap.Warnings) != 0 || f.logouts != 1 {
		t.Errorf("health %d, storage %d, updates %d, warnings %v, logouts %d", len(snap.Health), len(snap.Storage),
			len(snap.Updates), snap.Warnings, f.logouts)
	}
	for _, g := range f.gets {
		if strings.HasSuffix(g, "poolID=288") {
			t.Error("a static volume isn't a pool")
		}
	}

	f = &fake{}
	if _, err := fetch(t, f, "secret", false); err != nil || len(f.gets) != 1 {
		t.Errorf("between health reads only the system is read: %v %v", f.gets, err)
	}
}

func TestFetchDenied(t *testing.T) {
	snap, err := fetch(t, &fake{deny: "all_hd_data"}, "secret", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Health) != 2 || len(snap.HealthPartly) != 1 || len(snap.Warnings) != 1 {
		t.Errorf("health %v, partly %v, warnings %v", snap.Health, snap.HealthPartly, snap.Warnings)
	}
}

func TestFetchFailedForNow(t *testing.T) {
	snap, err := fetch(t, &fake{fail: "all_hd_data"}, "secret", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Health) != 0 || len(snap.HealthRead) != 0 || len(snap.Storage) != 0 {
		t.Errorf("stored health must stay: %v %v", snap.Health, snap.HealthRead)
	}
}

func TestFetchRefused(t *testing.T) {
	f := &fake{}
	if _, err := fetch(t, f, "wrong", true); err == nil || !strings.Contains(err.Error(), "wrong username or password") {
		t.Errorf("err %v", err)
	}
	if len(f.gets) != 0 {
		t.Error("nothing is read after a refused login")
	}
	if _, err := fetch(t, &fake{deny: "sysinfo"}, "secret", true); err == nil || !strings.Contains(err.Error(), "System Monitoring") {
		t.Errorf("err %v", err)
	}
}
