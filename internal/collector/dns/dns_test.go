package dns

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

const td = "../../../testdata/"

func load(t *testing.T, dir string) collector.Raw {
	t.Helper()
	raw, err := collector.ReadRaw(td + dir)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func leaseAt(x model.DNSServer, ip string) *model.Lease {
	for i := range x.Leases {
		if x.Leases[i].IP == ip {
			return &x.Leases[i]
		}
	}
	return nil
}

func hintNames(s *collector.Snapshot) []string {
	var out []string
	for _, h := range s.Names {
		out = append(out, h.MAC+"|"+h.IP+"="+h.Name)
	}
	return out
}

func TestParsePihole(t *testing.T) {
	snap, err := ParsePihole("pihole", load(t, "pihole/synthetic-v6"))
	if err != nil {
		t.Fatal(err)
	}
	// The server: observed, by its address, named as it calls itself.
	d := snap.Devices[0]
	if len(snap.Devices) != 1 || d.Name != "dns-01" || !d.Observed || d.MgmtIP != "10.0.0.5" {
		t.Errorf("server = %+v", snap.Devices)
	}
	// Port 53 and the web UI are checked (on bare metal too).
	var ports []int
	for _, v := range snap.Services {
		ports = append(ports, v.Port)
	}
	if !slices.Equal(ports, []int{53, 80}) {
		t.Errorf("ports = %v", ports)
	}
	x := snap.DNS[0]
	if x.Version != "v6.1.4 (FTL v6.2.3)" || !x.DNS || !x.DHCP || x.Blocking != "on" || len(x.Upstreams) != 2 {
		t.Errorf("server info = %+v", x)
	}
	if len(x.Records) != 6 || len(x.Pools) != 1 || x.Pools[0].Subnet != "10.0.0.0/24" || x.Pools[0].Gateway != "10.0.0.1" {
		t.Errorf("records = %+v, pools = %+v", x.Records, x.Pools)
	}
	// A reservation and its active lease are one; dnsmasq's other host forms are read.
	if l := leaseAt(x, "10.0.0.21"); l == nil || !l.Static || l.Hostname != "printer-office" || l.MAC != "02:00:00:00:00:21" {
		t.Errorf("reserved = %+v", l)
	}
	if l := leaseAt(x, "10.0.0.30"); l == nil || !l.Static || l.Hostname != "" {
		t.Errorf("lease time isn't a name: %+v", l)
	}
	if l := leaseAt(x, "10.0.0.101"); l == nil || l.Static || l.Expires == nil || !l.Expires.Equal(time.Date(2026, 11, 25, 13, 0, 0, 0, time.UTC)) {
		t.Errorf("lease = %+v", l)
	}
	// Names: reservations chosen, leases announced, one record per address
	// (proxy.lan and grafana.lan share one: neither names the machine).
	want := []string{"02:00:00:00:00:21|10.0.0.21=printer-office", "02:00:00:00:01:01|10.0.0.101=laptop-01",
		"02:00:00:00:01:02|10.0.0.102=phone-01", "|10.0.0.13=jellyfin.lan", "|10.0.0.20=nas.lan"}
	if got := hintNames(snap); !slices.Equal(got, want) {
		t.Errorf("names:\n got %v\nwant %v", got, want)
	}
	for _, h := range snap.Names {
		if lease := h.Name == "laptop-01" || h.Name == "phone-01"; lease != (h.Rank == model.NameLease) {
			t.Errorf("rank of %s = %d", h.Name, h.Rank)
		}
	}
	if len(snap.Health) != 1 || snap.Health[0].Name != "blocking" || snap.Health[0].Status != model.HealthOK {
		t.Errorf("health = %+v", snap.Health)
	}
}

func TestPiholeBlockingOff(t *testing.T) {
	raw := load(t, "pihole/synthetic-v6")
	raw[PiFileBlocking] = []byte(`{"blocking":"disabled","timer":300}`)
	snap, err := ParsePihole("pihole", raw)
	if err != nil {
		t.Fatal(err)
	}
	h := snap.Health[0]
	if h.Status != model.HealthWarning || !strings.Contains(h.Reasons[0], "until 2026-11-25T12:05:00Z") ||
		snap.DNS[0].Blocking != "off" || snap.DNS[0].BlockingUntil == nil {
		t.Errorf("health = %+v, server = %+v", h, snap.DNS[0])
	}
}

func TestParseAdGuard(t *testing.T) {
	snap, err := ParseAdGuard("adguard", load(t, "adguard/synthetic-0.107"))
	if err != nil {
		t.Fatal(err)
	}
	x := snap.DNS[0]
	if x.Version != "v0.107.63" || x.Blocking != "on" || len(x.Leases) != 2 || !x.DHCP {
		t.Errorf("server = %+v", x)
	}
	// "A" / "AAAA" answers keep the upstream's answer: not records. A domain answer is a CNAME.
	types := map[string]string{}
	for _, r := range x.Records {
		types[r.Name] = r.Type + "/" + r.Value
		if r.Name == "old.home.arpa" && r.Enabled {
			t.Error("a disabled rewrite is enabled")
		}
	}
	if len(x.Records) != 4 || types["git.home.arpa"] != "CNAME/proxy.home.arpa" || types["keep.home.arpa"] != "" {
		t.Errorf("records = %v", types)
	}
	// Named clients (by MAC or address; a CIDR isn't one device), reverse-DNS names, not WHOIS.
	got := hintNames(snap)
	for _, w := range []string{"02:00:00:00:02:01|=Kid laptop", "|10.0.1.50=nvr", "|10.0.1.36=printer.home.arpa"} {
		if !slices.Contains(got, w) {
			t.Errorf("missing hint %q in %v", w, got)
		}
	}
	for _, h := range got {
		if strings.Contains(h, "rack") || strings.Contains(h, "Some Org") || strings.Contains(h, "*.apps") {
			t.Errorf("hint %q", h)
		}
	}

	// The web UI answers but its DNS server doesn't run: degraded.
	raw := load(t, "adguard/synthetic-0.107")
	raw[AGFileStatus] = []byte(`{"version":"v0.107.63","running":false,"protection_enabled":false,"protection_disabled_duration":60000}`)
	snap, err = ParseAdGuard("adguard", raw)
	if err != nil {
		t.Fatal(err)
	}
	st := map[string]model.HealthStatus{}
	for _, h := range snap.Health {
		st[h.Name] = h.Status
	}
	if st["dns server"] != model.HealthDegraded || st["blocking"] != model.HealthWarning ||
		!snap.DNS[0].BlockingUntil.Equal(time.Date(2026, 11, 25, 12, 1, 0, 0, time.UTC)) {
		t.Errorf("health = %v, until = %v", st, snap.DNS[0].BlockingUntil)
	}
}

func TestParseTechnitium(t *testing.T) {
	snap, err := ParseTechnitium("technitium", load(t, "technitium/synthetic-13"))
	if err != nil {
		t.Fatal(err)
	}
	x := snap.DNS[0]
	if snap.Devices[0].Name != "dns-02" || x.Version != "13.6" || len(x.Records) != 3 || len(x.Pools) != 1 {
		t.Errorf("server = %+v, %+v", snap.Devices[0], x)
	}
	if l := leaseAt(x, "10.0.2.21"); l == nil || !l.Static || l.MAC != "02:00:00:00:03:02" || l.Network != "Default" {
		t.Errorf("reserved = %+v", l)
	}
	if !slices.Contains(hintNames(snap), "|10.0.2.20=nas.lan") || slices.Contains(hintNames(snap), "|10.0.2.40=old.lan") {
		t.Errorf("names = %v (a disabled record names nothing)", hintNames(snap))
	}
	raw := load(t, "technitium/synthetic-13")
	// A reservation in use is listed once; one that isn't comes from the scope (seen on 15.6).
	raw[TScopeDir+"1.json"] = []byte(`{"status":"ok","response":{"name":"Default","routerAddress":"10.0.2.1","reservedLeases":[
		{"hostName":"printer-02","hardwareAddress":"02-00-00-00-03-02","address":"10.0.2.21"},
		{"hostName":"scanner","hardwareAddress":"02-00-00-00-03-09","address":"10.0.2.22"}]}}`)
	snap, err = ParseTechnitium("technitium", raw)
	if err != nil {
		t.Fatal(err)
	}
	if x := snap.DNS[0]; len(x.Leases) != 3 || x.Pools[0].Gateway != "10.0.2.1" {
		t.Errorf("leases = %+v, pools = %+v", x.Leases, x.Pools)
	}
	if l := leaseAt(snap.DNS[0], "10.0.2.22"); l == nil || !l.Static || l.Hostname != "scanner" || l.MAC != "02:00:00:00:03:09" {
		t.Errorf("unused reservation = %+v", l)
	}
	raw[TFileSettings] = []byte(`{"status":"ok","response":{"version":"13.6","enableBlocking":true,"temporaryDisableBlockingTill":"2026-11-25T12:10:00Z"}}`)
	if snap, _ = ParseTechnitium("t", raw); snap.DNS[0].Blocking != "off" || snap.DNS[0].BlockingUntil == nil {
		t.Errorf("temporarily off = %+v", snap.DNS[0])
	}
	if !localZone("lan", "Primary", false, false) || localZone("2.0.10.in-addr.arpa", "Primary", false, false) ||
		localZone("corp.example", "Forwarder", false, false) || localZone("0.in-addr.arpa", "Primary", true, false) {
		t.Error("localZone")
	}
}

func TestParseTelltale(t *testing.T) {
	raw := load(t, "telltaledns/synthetic-0.14")
	snap, err := ParseTelltale("telltale", raw)
	if err != nil {
		t.Fatal(err)
	}
	x := snap.DNS[0]
	if d := snap.Devices[0]; len(snap.Devices) != 1 || d.Name != "dns-03" || d.MgmtIP != "10.0.0.9" || !d.Observed {
		t.Errorf("server = %+v", snap.Devices)
	}
	if x.Version != "0.14.0" || !x.DNS || len(x.Upstreams) != 2 || len(x.Records) != 3 {
		t.Errorf("server info = %+v", x)
	}
	// Its "leases" are the router's: they name devices, it isn't a DHCP server.
	if x.DHCP || len(x.Leases) != 0 || len(x.Pools) != 0 {
		t.Errorf("a DHCP server: %+v", x)
	}
	// A device matched by a network or a client ID isn't one device; a lease without a name names nothing.
	want := []string{"|10.0.0.20=nas.home.arpa", "|fd00::20=nas.home.arpa", "02:00:00:00:04:01|=Kid tablet", "|10.0.1.50=nvr",
		"02:00:00:00:04:02|10.0.0.102=laptop-02", "|10.0.0.104=speaker"}
	got := hintNames(snap)
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("names:\n got %v\nwant %v", got, want)
	}
	for _, h := range snap.Names {
		if lease := h.Name == "laptop-02" || h.Name == "speaker"; lease != (h.Rank == model.NameLease) {
			t.Errorf("rank of %s = %d", h.Name, h.Rank)
		}
	}

	if x.Blocking != "on" {
		t.Errorf("one group is paused: blocking = %q", x.Blocking)
	}
	// In a container it calls itself by the container's ID: that's no name (seen on 0.14.0).
	inDocker := load(t, "telltaledns/synthetic-0.14")
	inDocker[TTFileInfo] = []byte(`{"version":"0.14.0","node":"a92746847d8a"}`)
	if s, err := ParseTelltale("telltale", inDocker); err != nil || s.Devices[0].Name != "telltale" || s.Devices[0].Hostname != "" {
		t.Errorf("container ID as a name: %+v, %v", s, err)
	}
	// The first row is the node asked, the rest its cluster.
	for in, want := range map[string]string{
		`{"items":[{"pauses":[]}]}`:                                 "on",
		`{"items":[{"pauses":[{"until":"2026-12-28T12:30:00Z"}]}]}`: "off",
		`{"items":[{"node":"a","pauses":[]},{"node":"b","pauses":[{"group":null,"until":"2026-12-28T12:30:00Z"}]}]}`: "on",
		`{"items":[]}`: "",
	} {
		raw[TTFileBlocking] = []byte(in)
		snap, err := ParseTelltale("t", raw)
		if err != nil {
			t.Fatal(err)
		}
		x := snap.DNS[0]
		if x.Blocking != want || (x.BlockingUntil != nil) != (want == "off") {
			t.Errorf("%s: blocking %q until %v, want %q", in, x.Blocking, x.BlockingUntil, want)
		}
	}
}

func TestParseKea(t *testing.T) {
	snap, err := ParseKea("kea", load(t, "kea/synthetic-2.6"))
	if err != nil {
		t.Fatal(err)
	}
	x := snap.DNS[0]
	if x.DNS || !x.DHCP || len(x.Pools) != 2 || x.Pools[1].Start != "10.0.4.128" || x.Pools[1].End != "10.0.4.255" ||
		x.Pools[0].Gateway != "10.0.3.1" {
		t.Errorf("server = %+v", x)
	}
	// The expired lease is left out; the reservation with its active lease is one; the trailing dot goes.
	if len(x.Leases) != 3 || leaseAt(x, "10.0.3.102") != nil {
		t.Errorf("leases = %+v", x.Leases)
	}
	if l := leaseAt(x, "10.0.3.21"); l == nil || !l.Static || l.Hostname != "nvr-01" || l.Expires == nil {
		t.Errorf("reserved = %+v", l)
	}
	if l := leaseAt(x, "10.0.3.101"); l.Hostname != "cam-01" {
		t.Errorf("lease = %+v", l)
	}
	// No DNS: no port 53; no web UI either.
	if len(snap.Services) != 0 || len(snap.Health) != 1 || snap.Health[0].Status != model.HealthOK {
		t.Errorf("services = %+v, health = %+v", snap.Services, snap.Health)
	}
}

func TestDnsmasqHost(t *testing.T) {
	for in, want := range map[string]string{
		"02:00:00:00:00:21,10.0.0.21,printer":     "02:00:00:00:00:21|10.0.0.21|printer",
		"10.0.0.22,02:00:00:00:00:22,cam,12h":     "02:00:00:00:00:22|10.0.0.22|cam",
		"id:client,set:iot,10.0.0.23,infinite":    "|10.0.0.23|",
		"02:00:00:00:00:24,[fd00::24],10.0.0.24,": "02:00:00:00:00:24|10.0.0.24|",
	} {
		l, ok := dnsmasqHost(in)
		if got := l.MAC + "|" + l.IP + "|" + l.Hostname; !ok || got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
	if _, ok := dnsmasqHost("02:00:00:00:00:25,name-only"); ok {
		t.Error("a host without an address")
	}
}

// --- fetch over HTTP ---

type fake struct {
	mu   sync.Mutex
	reqs []string
	h    func(w http.ResponseWriter, r *http.Request, body []byte)
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
	f.mu.Unlock()
	f.h(w, r, b)
}

func TestPiholeFetch(t *testing.T) {
	raw := load(t, "pihole/synthetic-v6")
	files := map[string]string{"/api/info/version": PiFileVersion, "/api/info/host": PiFileHost, "/api/config/dns": PiFileDNS,
		"/api/config/dhcp": PiFileDHCP, "/api/dhcp/leases": PiFileLeases, "/api/dns/blocking": PiFileBlocking}
	sids := 0
	valid := ""
	f := &fake{}
	f.h = func(w http.ResponseWriter, r *http.Request, body []byte) {
		if r.URL.Path == "/api/auth" && r.Method == http.MethodPost {
			var p struct{ Password string }
			_ = json.Unmarshal(body, &p)
			if p.Password != "app-pass" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"session":{"valid":false}}`))
				return
			}
			sids++
			valid = "sid" + string(rune('0'+sids))
			_, _ = w.Write([]byte(`{"session":{"valid":true,"sid":"` + valid + `","validity":1800}}`))
			return
		}
		if r.Method != http.MethodGet || r.Header.Get("X-FTL-SID") != valid {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/config/dhcp" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		// Pi-hole's full config answer carries more than Rackward reads.
		b := raw[files[r.URL.Path]]
		if r.URL.Path == "/api/config/dns" {
			b = []byte(`{"config":{"dns":{"upstreams":["10.0.0.1"],"hosts":[],"cnameRecords":[],"revServers":["true,10.0.0.0/8,10.0.0.1,lan"],"secret":"hunter2"}}}`)
		}
		_, _ = w.Write(b)
	}
	srv := httptest.NewServer(f)
	defer srv.Close()
	p, err := NewPihole(config.Pihole{Common: config.Common{Name: "pihole", URL: srv.URL}, Password: "app-pass"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got[FileMissing]), "dhcp settings") || strings.Contains(string(got[PiFileDNS]), "hunter2") {
		t.Errorf("missing = %q, dns = %s", got[FileMissing], got[PiFileDNS])
	}
	// The session is kept; when Pi-hole drops it, one new login.
	if _, err := p.Fetch(context.Background()); err != nil || sids != 1 {
		t.Fatalf("second fetch: %v, logins %d", err, sids)
	}
	valid = "expired"
	if _, err := p.Fetch(context.Background()); err != nil || sids != 2 {
		t.Fatalf("after expiry: %v, logins %d", err, sids)
	}
	for _, r := range f.reqs {
		if !strings.HasPrefix(r, "GET ") && r != "POST /api/auth" {
			t.Errorf("sent %s", r)
		}
	}
	if _, err := p.Parse(got); err != nil {
		t.Fatal(err)
	}
	bad, _ := NewPihole(config.Pihole{Common: config.Common{Name: "pihole", URL: srv.URL}, Password: "nope"}, nil)
	if _, err := bad.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "login refused") {
		t.Errorf("wrong password: %v", err)
	}
	none, _ := NewPihole(config.Pihole{Common: config.Common{Name: "pihole", URL: srv.URL}}, nil)
	if _, err := none.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "has a password") {
		t.Errorf("no password: %v", err)
	}
}

func TestAdGuardFetch(t *testing.T) {
	raw := load(t, "adguard/synthetic-0.107")
	files := map[string]string{"/control/status": AGFileStatus, "/control/dns_info": AGFileDNSInfo,
		"/control/rewrite/list": AGFileRewrites, "/control/dhcp/status": AGFileDHCP, "/control/clients": AGFileClients}
	f := &fake{h: func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if u, p, ok := r.BasicAuth(); !ok || u != "rackward" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write(raw[files[r.URL.Path]])
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, _ := NewAdGuard(config.AdGuard{Common: config.Common{Name: "ag", URL: srv.URL}, Username: "rackward", Password: "pw"}, nil)
	got, err := a.Fetch(context.Background())
	if err != nil || len(f.reqs) != 5 || got[FileMissing] != nil {
		t.Fatalf("fetch: %v, %v, %q", err, f.reqs, got[FileMissing])
	}
	for _, r := range f.reqs {
		if !strings.HasPrefix(r, "GET ") {
			t.Errorf("sent %s", r)
		}
	}
	bad, _ := NewAdGuard(config.AdGuard{Common: config.Common{Name: "ag", URL: srv.URL}, Username: "rackward", Password: "x"}, nil)
	if _, err := bad.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "username and password") {
		t.Errorf("wrong password: %v", err)
	}
}

func TestTechnitiumFetch(t *testing.T) {
	raw := load(t, "technitium/synthetic-13")
	f := &fake{}
	f.h = func(w http.ResponseWriter, r *http.Request, _ []byte) {
		q := r.URL.Query()
		if q.Get("token") != "tok" {
			_, _ = w.Write([]byte(`{"status":"invalid-token","errorMessage":"Invalid token or session expired."}`))
			return
		}
		switch r.URL.Path {
		case "/api/settings/get":
			// The real answer carries secrets Rackward never reads.
			_, _ = w.Write([]byte(`{"status":"ok","response":{"version":"13.6","forwarders":[],"enableBlocking":true,"tsigKeys":[{"sharedSecret":"hunter2"}],"proxy":{"password":"hunter3"}}}`))
		case "/api/zones/list":
			_, _ = w.Write(raw[TFileZones])
		case "/api/zones/records/get":
			if q.Get("zone") != "lan" || q.Get("listZone") != "true" {
				t.Errorf("records of %v", q)
			}
			_, _ = w.Write(raw[TZoneDir+"1.json"])
		case "/api/dhcp/scopes/list", "/api/dhcp/leases/list":
			_, _ = w.Write([]byte(`{"status":"error","errorMessage":"Access was denied."}`))
		}
	}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c, _ := NewTechnitium(config.Technitium{Common: config.Common{Name: "t", URL: srv.URL}, Token: "tok"}, nil)
	got, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Only the local zone's records are read; DHCP without permission is listed, not fatal.
	var zones []string
	for k := range got {
		if strings.HasPrefix(k, TZoneDir) {
			zones = append(zones, k)
		}
	}
	if !slices.Equal(zones, []string{"zones/1.json"}) || !strings.Contains(string(got[FileMissing]), "Access was denied") {
		t.Errorf("zones = %v, missing = %q", zones, got[FileMissing])
	}
	for f, b := range got {
		if strings.Contains(string(b), "hunter") {
			t.Errorf("%s keeps a secret", f)
		}
	}
	bad, _ := NewTechnitium(config.Technitium{Common: config.Common{Name: "t", URL: srv.URL}, Token: "old"}, nil)
	if _, err := bad.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "token refused") ||
		strings.Contains(err.Error(), "old") {
		t.Errorf("bad token: %v", err)
	}
}

func TestTelltaleFetch(t *testing.T) {
	raw := load(t, "telltaledns/synthetic-0.14")
	f := &fake{}
	f.h = func(w http.ResponseWriter, r *http.Request, _ []byte) {
		if r.Header.Get("Authorization") != "Bearer tt_1_good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/system/info":
			_, _ = w.Write([]byte(`{"version":"0.14.0","node":"dns-03","cluster":{"clusterId":"hunter1"}}`))
		case "/api/v1/records":
			// A TXT record can hold a secret: only addresses and aliases are kept.
			_, _ = w.Write([]byte(`{"items":[{"name":"a.lan","records":[{"type":"TXT","value":"hunter2"},{"type":"A","value":"10.0.0.20"}]}]}`))
		case "/api/v1/clients":
			if r.URL.Query().Get("lastSeen") != "false" {
				t.Errorf("clients query %q: asks the whole cluster", r.URL.RawQuery)
			}
			_, _ = w.Write(raw[TTFileClients])
		case "/api/v1/blocking":
			_, _ = w.Write(raw[TTFileBlocking])
		case "/api/v1/upstreams":
			_, _ = w.Write(raw[TTFileUpstreams])
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}
	srv := httptest.NewServer(f)
	defer srv.Close()
	c, err := NewTelltale(config.TelltaleDNS{Common: config.Common{Name: "t", URL: srv.URL}, Token: "tt_1_good"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for f, b := range got {
		if strings.Contains(string(b), "hunter") || strings.Contains(string(b), "tt_1") {
			t.Errorf("%s keeps a secret", f)
		}
	}
	// A part that isn't allowed is listed, not fatal.
	if !strings.Contains(string(got[FileMissing]), "device names") {
		t.Errorf("missing = %q", got[FileMissing])
	}
	snap, err := c.Parse(got)
	if err != nil || len(snap.DNS[0].Records) != 1 {
		t.Errorf("records = %+v, %v", snap, err)
	}
	for _, r := range f.reqs {
		if !strings.HasPrefix(r, "GET ") {
			t.Errorf("sent %s", r)
		}
	}
	bad, _ := NewTelltale(config.TelltaleDNS{Common: config.Common{Name: "t", URL: srv.URL}, Token: "tt_1_old"}, nil)
	if _, err := bad.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "check credentials") ||
		strings.Contains(err.Error(), "tt_1") {
		t.Errorf("bad token: %v", err)
	}
}

func TestKeaFetch(t *testing.T) {
	raw := load(t, "kea/synthetic-2.6")
	offline, noHook := false, false
	f := &fake{}
	f.h = func(w http.ResponseWriter, r *http.Request, body []byte) {
		var c struct {
			Command string   `json:"command"`
			Service []string `json:"service"`
		}
		_ = json.Unmarshal(body, &c)
		if r.Method != http.MethodPost || r.URL.Path != "/" || !slices.Equal(c.Service, []string{"dhcp4"}) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		ans := func(result int, text string, args []byte) {
			out := map[string]any{"result": result, "text": text}
			if args != nil {
				out["arguments"] = json.RawMessage(args)
			}
			b, _ := json.Marshal([]any{out})
			_, _ = w.Write(b)
		}
		switch {
		case offline:
			ans(1, "forwarding socket is not configured for the server type dhcp4 or the server is likely to be offline", nil)
		case c.Command == "config-get":
			// The real answer has the lease database's password in it.
			cfg := strings.Replace(string(raw[KeaFileConfig]), `{"Dhcp4": {`, `{"Dhcp4": {"lease-database": {"type": "mysql", "password": "hunter2"}, `, 1)
			ans(0, "", []byte(cfg))
		case c.Command == "lease4-get-all" && noHook:
			ans(2, "'lease4-get-all' command not supported.", nil)
		case c.Command == "lease4-get-all":
			ans(0, "3 IPv4 lease(s) found.", raw[KeaFileLeases])
		default:
			ans(2, "unknown", nil)
		}
	}
	srv := httptest.NewServer(f)
	defer srv.Close()
	k, _ := NewKea(config.Kea{Common: config.Common{Name: "kea", URL: srv.URL}}, nil)
	got, err := k.Fetch(context.Background())
	if err != nil || got[KeaFileLeases] == nil || strings.Contains(string(got[KeaFileConfig]), "hunter2") {
		t.Fatalf("fetch: %v, files %v", err, got.Files())
	}

	noHook = true
	got, err = k.Fetch(context.Background())
	if err != nil || !strings.Contains(string(got[FileMissing]), "lease_cmds") {
		t.Errorf("no hook: %v, missing %q", err, got[FileMissing])
	}

	// The agent answers, dhcp4 doesn't: a read with the server degraded, so it alerts.
	offline = true
	got, err = k.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	snap, err := k.Parse(got)
	if err != nil || len(snap.Health) != 1 || snap.Health[0].Status != model.HealthDegraded {
		t.Fatalf("offline: %+v, %v", snap.Health, err)
	}
	if keaAllowed("config-set") || keaAllowed("lease4-del") || !keaAllowed("config-get") {
		t.Error("allow-list")
	}
}

// Every fixture file decodes through its wire type (the scrubber relies on it).
func TestWireTypes(t *testing.T) {
	for kind, x := range map[string]struct {
		dir string
		wt  func(string) any
	}{
		KindPihole: {"pihole/synthetic-v6", PiholeWireType}, KindAdGuard: {"adguard/synthetic-0.107", AdGuardWireType},
		KindTechnitium: {"technitium/synthetic-13", TechnitiumWireType}, KindKea: {"kea/synthetic-2.6", KeaWireType},
		KindTelltale: {"telltaledns/synthetic-0.14", TelltaleWireType},
	} {
		for f, b := range load(t, x.dir) {
			if strings.HasPrefix(f, "_") {
				continue
			}
			v := x.wt(f)
			if v == nil {
				t.Errorf("%s %s: no wire type", kind, f)
				continue
			}
			if err := json.Unmarshal(b, v); err != nil {
				t.Errorf("%s %s: %v", kind, f, err)
			}
		}
	}
}
