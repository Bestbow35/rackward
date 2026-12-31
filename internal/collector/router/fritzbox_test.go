package router

import (
	"context"
	"crypto/md5" //nolint:gosec // the fake box speaks digest auth like the real one
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func TestParseFritzBox(t *testing.T) {
	snap, err := ParseFritzBox("fritz", load(t, "fritzbox/synthetic-7.57"))
	if err != nil {
		t.Fatal(err)
	}
	r := device(snap, deviceKey)
	if r == nil || r.Model != "FRITZ!Box 7590" || r.OS != "FRITZ!OS" || r.OSVersion != "7.57" || r.MgmtIP != "10.0.0.1" ||
		len(r.MACs) != 1 || r.MACs[0] != "02:00:00:fb:00:01" {
		t.Fatalf("router = %+v", r)
	}
	// Online hosts are clients; the offline tablet isn't.
	for mac, name := range map[string]string{"02:00:00:fb:10:01": "desktop-01", "02:00:00:fb:10:02": "phone-01",
		"02:00:00:fb:10:03": "nas-01", "02:00:00:fb:10:05": "tv-01"} {
		if d := device(snap, "client:"+mac); d == nil || d.Name != name || !d.Observed {
			t.Errorf("client %s = %+v", mac, d)
		}
	}
	if device(snap, "client:02:00:00:fb:10:04") != nil {
		t.Error("an offline host is on the map")
	}
	ri := snap.Routers[0]
	if ri.Kind != KindFritzBox || len(ri.Leases) != 4 { // every DHCP host, the static one left out
		t.Fatalf("router info = %+v", ri)
	}
	for _, l := range ri.Leases {
		if l.IP == "10.0.0.22" && (l.Expires == nil || !l.Expires.Equal(time.Date(2026, 12, 12, 12, 10, 0, 0, time.UTC))) {
			t.Errorf("lease time: %+v", l)
		}
	}
	if n := network(ri, "WAN"); n == nil || n.Role != model.RoleWAN || !n.Up || n.Address != "203.0.113.7" {
		t.Errorf("WAN = %+v", n)
	}
	if g := health(snap, "WAN"); g == nil || g.Status != model.HealthOK {
		t.Errorf("WAN health = %+v", g)
	}
	if len(snap.Updates) != 1 || snap.Updates[0].Current != "7.57" || snap.Updates[0].Latest != "8.20" ||
		snap.Updates[0].DeviceKey != deviceKey || snap.Updates[0].Product != "FRITZ!OS" {
		t.Errorf("updates = %+v", snap.Updates)
	}
}

// Without the WAN part (UPnP status off) and with no update on offer.
func TestParseFritzBoxParts(t *testing.T) {
	raw := load(t, "fritzbox/synthetic-7.57")
	delete(raw, FritzWAN)
	raw[FritzUpdate] = []byte(`{"available": false, "latest": "", "current": "154.07.57"}`)
	raw[FileMissing] = []byte("wan: turn on UPnP status\n")
	snap, err := ParseFritzBox("fritz", raw)
	if err != nil {
		t.Fatal(err)
	}
	if network(snap.Routers[0], "WAN") != nil || health(snap, "WAN") != nil || len(snap.HealthRead) != 0 {
		t.Error("a WAN without its read")
	}
	if len(snap.Updates) != 1 || snap.Updates[0].Latest != "" {
		t.Errorf("updates = %+v", snap.Updates)
	}
	if len(snap.Routers[0].Missing) != 1 {
		t.Errorf("missing = %v", snap.Routers[0].Missing)
	}
}

func TestFritzCallsAreReads(t *testing.T) {
	for c := range fritzCalls {
		_, action, _ := strings.Cut(c, "#")
		if !strings.HasPrefix(action, "Get") && !strings.HasPrefix(action, "X_AVM-DE_Get") {
			t.Errorf("%s isn't a read", c)
		}
		if strings.Contains(action, "CheckUpdate") {
			t.Errorf("%s starts an update check", c)
		}
	}
	fb := &FritzBox{base: "http://127.0.0.1:1", hc: http.DefaultClient}
	if _, err := fb.call(context.Background(), "/upnp/control/hosts", tr64Service+"Hosts:1", "X_AVM-DE_WakeOnLANByMACAddress"); err == nil ||
		!strings.Contains(err.Error(), "not one of the reads") {
		t.Errorf("a write was sent: %v", err)
	}
}

func TestFritzOS(t *testing.T) {
	for in, want := range map[string]string{"154.07.57": "7.57", "164.08.20": "8.20", "8.20": "8.20", "": ""} {
		if got := fritzOS(in); got != want {
			t.Errorf("%q: got %q", in, got)
		}
	}
	if got := udnMAC("uuid:739f2409-bccb-40e7-8e6c-0200000000c3"); got != "02:00:00:00:00:c3" {
		t.Errorf("udnMAC = %q", got)
	}
}

// fakeFritz is a FRITZ!Box: tr64desc.xml without a login, TR-064 SOAP with
// digest auth, the IGD without one.
func fakeFritz(t *testing.T, user, pass string, upnp bool) (*httptest.Server, *[]string) {
	t.Helper()
	const realm, nonce = "F!Box SOAP-Auth", "F758BE72FB999CEA"
	paramRE := regexp.MustCompile(`(\w+)=("[^"]*"|[^,\s]+)`)
	md := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) } //nolint:gosec // digest
	var mu sync.Mutex
	var actions []string
	hosts := [][3]string{{"02:00:00:fb:10:01", "10.0.0.20", "desktop-01"}, {"02:00:00:fb:10:02", "10.0.0.21", "phone-01"}}
	soap := func(w http.ResponseWriter, action, inner string) {
		fmt.Fprintf(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body>`+
			`<u:%sResponse xmlns:u="x">%s</u:%sResponse></s:Body></s:Envelope>`, action, inner, action)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tr64desc.xml" {
			fmt.Fprint(w, `<?xml version="1.0"?><root xmlns="urn:dslforum-org:device-1-0"><systemVersion><Display>154.07.57</Display></systemVersion>`+
				`<device><modelName>FRITZ!Box 7590</modelName><UDN>uuid:739f2409-bccb-40e7-8e6c-0200000000c3</UDN><serviceList>`+
				`<service><serviceType>urn:dslforum-org:service:UserInterface:1</serviceType><controlURL>/upnp/control/userif</controlURL></service>`+
				`</serviceList><deviceList><device><serviceList>`+
				`<service><serviceType>urn:dslforum-org:service:Hosts:1</serviceType><controlURL>/upnp/control/hosts</controlURL></service>`+
				`</serviceList></device></deviceList></device></root>`)
			return
		}
		if r.Method != http.MethodPost {
			t.Errorf("%s %s", r.Method, r.URL.Path)
			return
		}
		body, _ := io.ReadAll(r.Body)
		_, action, _ := strings.Cut(strings.Trim(r.Header.Get("SOAPACTION"), `"`), "#")
		if !strings.Contains(string(body), "<u:"+action) {
			t.Errorf("%s: body %s", action, body)
		}
		if strings.HasPrefix(r.URL.Path, "/igdupnp/") {
			if !upnp {
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError><errorCode>401</errorCode><errorDescription>Invalid Action</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
				return
			}
			mu.Lock()
			actions = append(actions, action)
			mu.Unlock()
			switch action {
			case "GetStatusInfo":
				soap(w, action, `<NewConnectionStatus>Disconnected</NewConnectionStatus><NewUptime>0</NewUptime>`)
			case "GetExternalIPAddress":
				soap(w, action, `<NewExternalIPAddress></NewExternalIPAddress>`)
			}
			return
		}
		h := r.Header.Get("Authorization")
		p := map[string]string{}
		for _, m := range paramRE.FindAllStringSubmatch(h, -1) {
			p[m[1]] = strings.Trim(m[2], `"`)
		}
		ha1, ha2 := md(user+":"+realm+":"+pass), md(r.Method+":"+p["uri"])
		if !strings.HasPrefix(h, "Digest ") || p["response"] != md(ha1+":"+nonce+":"+p["nc"]+":"+p["cnonce"]+":auth:"+ha2) {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm=%q, nonce=%q, algorithm=MD5, qop="auth"`, realm, nonce))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		actions = append(actions, action)
		mu.Unlock()
		switch action {
		case "GetHostNumberOfEntries":
			soap(w, action, fmt.Sprintf(`<NewHostNumberOfEntries>%d</NewHostNumberOfEntries>`, len(hosts)))
		case "GetGenericHostEntry":
			var i int
			_, _ = fmt.Sscanf(string(body[strings.Index(string(body), "<NewIndex>")+10:]), "%d", &i)
			x := hosts[i]
			soap(w, action, `<NewIPAddress>`+x[1]+`</NewIPAddress><NewAddressSource>DHCP</NewAddressSource>`+
				`<NewLeaseTimeRemaining>60</NewLeaseTimeRemaining><NewMACAddress>`+x[0]+`</NewMACAddress>`+
				`<NewInterfaceType>Ethernet</NewInterfaceType><NewActive>1</NewActive><NewHostName>`+x[2]+`</NewHostName>`)
		case "GetInfo":
			soap(w, action, `<NewUpgradeAvailable>0</NewUpgradeAvailable><NewX_AVM-DE_Version></NewX_AVM-DE_Version>`)
		case "X_AVM-DE_GetInfo":
			soap(w, action, `<NewX_AVM-DE_CurrentFwVersion>154.07.57</NewX_AVM-DE_CurrentFwVersion>`)
		default:
			t.Errorf("unexpected action %s", action)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &actions
}

func TestFritzBoxFetch(t *testing.T) {
	srv, actions := fakeFritz(t, "rackward", "s3cret", true)
	fb, err := NewFritzBox(config.FritzBox{Common: config.Common{Name: "fritz", URL: srv.URL}, Username: "rackward", Password: "s3cret"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := fb.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if r := device(snap, deviceKey); r == nil || r.OSVersion != "7.57" || len(r.MACs) != 1 {
		t.Errorf("router = %+v", r)
	}
	if device(snap, "client:02:00:00:fb:10:02") == nil || len(snap.Routers[0].Leases) != 2 {
		t.Errorf("hosts: %+v", snap.Devices)
	}
	if g := health(snap, "WAN"); g == nil || g.Status != model.HealthDegraded {
		t.Errorf("a disconnected WAN = %+v", g)
	}
	want := "GetHostNumberOfEntries GetGenericHostEntry GetGenericHostEntry GetInfo X_AVM-DE_GetInfo GetStatusInfo GetExternalIPAddress"
	if got := strings.Join(*actions, " "); got != want {
		t.Errorf("actions = %s", got)
	}

	// UPnP status off: the rest is read, the WAN is a missing part.
	srv2, _ := fakeFritz(t, "rackward", "s3cret", false)
	fb2, _ := NewFritzBox(config.FritzBox{Common: config.Common{Name: "fritz", URL: srv2.URL}, Username: "rackward", Password: "s3cret"}, nil)
	raw, err := fb2.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := raw[FritzWAN]; ok || !strings.Contains(string(raw[FileMissing]), "Transmit status information over UPnP") {
		t.Errorf("wan without UPnP: %q", raw[FileMissing])
	}

	// A wrong password fails the run, saying so.
	fb3, _ := NewFritzBox(config.FritzBox{Common: config.Common{Name: "fritz", URL: srv.URL}, Username: "rackward", Password: "wrong"}, nil)
	if _, err := fb3.Fetch(context.Background()); err == nil || !strings.Contains(err.Error(), "refused the login") {
		t.Errorf("wrong password: %v", err)
	}
}

func TestTR64Base(t *testing.T) {
	for in, want := range map[string]string{"http://10.0.0.1": "http://10.0.0.1:49000", "https://10.0.0.1": "https://10.0.0.1:49443",
		"http://10.0.0.1:80": "http://10.0.0.1:49000", "http://10.0.0.1:49000": "http://10.0.0.1:49000", "http://10.0.0.1:8080": "http://10.0.0.1:8080"} {
		u, _ := parseBase(in)
		if got := TR064Base(u); got != want {
			t.Errorf("%s: got %s", in, got)
		}
	}
}
