package showcase

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"regexp"
	"strings"
	"testing"
	"time"
)

// testLab is a lab whose names, addresses and serials must never show.
func testLab() Lab {
	return Lab{
		Devices: []LabDevice{
			{ID: "dev_aaaaaaaaaaaa", Names: []string{"core-sw.smith-family.net"}, Kind: "switch", Vendor: "MikroTik", Model: "CRS317", X: 400, Placed: true},
			{ID: "dev_bbbbbbbbbbbb", Names: []string{"Janes NAS", "janenas"}, Kind: "nas", Y: 200, Placed: true},
			{ID: "dev_cccccccccccc", Names: []string{"hildegard"}, Kind: "server"},
			{ID: "dev_dddddddddddd", Names: []string{"attic"}, Kind: "switch", Placed: true},
			{ID: "dev_eeeeeeeeeeee", Names: []string{"radarr"}, Kind: "server", Guest: "lxc", App: "Radarr"},
			{ID: "dev_ffffffffffff", Names: []string{"Janes iPhone"}, Kind: "client"},
			{ID: "dev_abababababab", Names: []string{"hildegard-r730"}, Kind: "server"},
		},
		Own:      []OwnNames{{Noun: "Rack", Names: []string{"Smith basement"}}, {Noun: "pool", Names: []string{"SSD_FAST", "janepool"}}},
		Domains:  []string{"media.smith-family.net"},
		Serials:  []string{"S3Z9NB0K123456"},
		IPs:      []string{"10.9.1.2", "10.9.1.20", "10.9.7.5"},
		MACs:     []string{"02:00:00:aa:bb:01"},
		Products: []string{"Radarr", "Proxmox VE"},
		Words:    []string{"PowerEdge R730"},
		Sources:  [][2]string{{"jane-unifi", "unifi"}, {"proxmox", "proxmox"}},
	}
}

// realThings are the texts that give testLab away.
var realThings = regexp.MustCompile(`(?i)smith|jane|hildegard|attic|core-sw|S3Z9NB0K|10\.9\.|aa:bb:01|dev_(aaaa|bbbb|cccc|dddd|eeee|ffff|abab)`)

func testNames() *Names {
	n := NewNames(nil)
	n.Learn(testLab())
	return n
}

func clean(t *testing.T, n *Names, route, body string, o Options) (map[string]any, string) {
	t.Helper()
	c, err := n.Clean(route, []byte(body), o)
	if err != nil {
		t.Fatal(err)
	}
	if m := realThings.FindString(string(c.Body)); m != "" {
		t.Errorf("%s still shows %q: %s", route, m, c.Body)
	}
	var v map[string]any
	if err := json.Unmarshal(c.Body, &v); err != nil {
		t.Fatal(err)
	}
	return v, string(c.Body)
}

const testTopology = `{"nodes":[
 {"id":"dev_aaaaaaaaaaaa","name":"core-sw.smith-family.net","kind":"switch","vendor":"MikroTik","model":"CRS317","mgmt_ip":"10.9.1.2"},
 {"id":"dev_dddddddddddd","name":"attic","kind":"switch"},
 {"id":"dev_abababababab","name":"hildegard-r730","kind":"server","mgmt_ip":"10.9.7.5"},
 {"id":"dev_bbbbbbbbbbbb","name":"Janes NAS","kind":"nas","serial":"S3Z9NB0K123456","mgmt_ip":"10.9.1.20","macs":["02:00:00:aa:bb:01"]}]}`

func TestCleanReplacesNamesByKind(t *testing.T) {
	n := testNames()
	v, first := clean(t, n, "topology", testTopology, Options{Models: true, Addresses: true})
	var names []string
	ips := map[string]string{}
	for _, x := range v["nodes"].([]any) {
		node := x.(map[string]any)
		name := node["name"].(string)
		names = append(names, name)
		if ip, ok := node["mgmt_ip"].(string); ok {
			ips[name] = ip
		}
	}
	// By place on the map: top row first, left to right.
	if got := strings.Join(names, " "); got != "switch-02 switch-01 server-01 nas-01" {
		t.Errorf("names %q", got)
	}
	net := func(ip string) string { return ip[:strings.LastIndex(ip, ".")] }
	if sw, nas, srv := ips["switch-02"], ips["nas-01"], ips["server-01"]; !strings.HasPrefix(sw, "10.") || net(sw) != net(nas) || net(sw) == net(srv) {
		t.Errorf("made-up addresses keep the networks apart: %v", ips)
	}
	if !strings.Contains(first, "CRS317") {
		t.Error("makers and models stay")
	}
	// The racks draw a server by the model in its name.
	if !strings.Contains(first, `"hardware":"r730"`) {
		t.Errorf("the hardware a name holds is lost: %s", first)
	}
	// The same everywhere, also after learning the lab again.
	n.Learn(testLab())
	if _, second := clean(t, n, "topology", testTopology, Options{Models: true, Addresses: true}); second != first {
		t.Errorf("the names changed:\n%s\n%s", first, second)
	}
}

// Home names a card with no known app after its device and port, also when the
// device's name is only ordinary words ("media-01").
func TestACardWithoutAnAppIsNamedLikeItsDevice(t *testing.T) {
	n := testNames()
	lab := testLab()
	lab.Devices = append(lab.Devices, LabDevice{ID: "dev_cdcdcdcdcdcd", Names: []string{"media-01"}, Kind: "server", Guest: "vm"})
	n.Learn(lab)
	v, body := clean(t, n, "home", `{"tiles":[{"name":"media-01 · :8181","device_name":"media-01"},{"name":"hildegard · :80","device_name":"hildegard"}]}`, Options{})
	for _, x := range v["tiles"].([]any) {
		if tile := x.(map[string]any); !strings.HasPrefix(tile["name"].(string), tile["device_name"].(string)+" · :8") {
			t.Errorf("card %v on %v", tile["name"], tile["device_name"])
		}
	}
	if strings.Contains(body, "media-01") {
		t.Errorf("the device's name shows: %s", body)
	}
}

func TestCleanOptions(t *testing.T) {
	n := testNames()
	_, body := clean(t, n, "topology", testTopology, Options{HideNames: true})
	for _, no := range []string{"switch-0", "CRS317", "MikroTik", "10."} {
		if strings.Contains(body, no) {
			t.Errorf("no names, models or addresses asked for, but %q shows: %s", no, body)
		}
	}
	if !strings.Contains(body, `"name":"Switch"`) || !strings.Contains(body, `"name":"NAS"`) {
		t.Errorf("a device goes by its kind: %s", body)
	}
	// A page about addresses is nothing without them: made-up ones, always.
	if _, body := clean(t, n, "ipam", `{"subnets":[{"cidr":"10.9.1.0/24","name":"Janes net"}]}`, Options{}); !strings.Contains(body, `.0/24"`) {
		t.Errorf("ipam without networks: %s", body)
	}
}

func TestCleanLooksInsideSentences(t *testing.T) {
	n := testNames()
	_, body := clean(t, n, "events", `{"events":[
	 {"kind":"moved","summary":"Janes iPhone moved from attic to core-sw (10.9.1.2)"},
	 {"kind":"x","summary":"hildegard: https://media.smith-family.net:8443/janes answers again"}]}`, Options{Addresses: true})
	for _, want := range []string{"phone-01 moved from switch-01 to switch-02 (10.", "server-02: https://media.example.com:8443/ answers again"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
}

// What nobody decided about is left out, and said.
func TestAFieldWithoutARuleIsLeftOut(t *testing.T) {
	c, err := testNames().Clean("topology", []byte(`{"nodes":[{"name":"attic","brand_new_field":"anything at all"}]}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(c.Body), "anything") {
		t.Errorf("shown: %s", c.Body)
	}
	if len(c.Undecided) != 1 || !strings.Contains(c.Undecided[0], "topology: nodes.brand_new_field") {
		t.Errorf("undecided %v", c.Undecided)
	}
}

func TestWhatIdentifiesNobodyStays(t *testing.T) {
	n := testNames()
	_, body := clean(t, n, "home", `{"tiles":[{"name":"Radarr","app_name":"Radarr","device_name":"radarr"}]}`, Options{})
	if !strings.Contains(body, "Radarr") {
		t.Errorf("an app's own name is gone: %s", body)
	}
	if got := n.Find("Radarr · Proxmox VE · switch-01 · Rack 1 · 99.9 % · SSD_FAST"); len(got) > 0 {
		t.Errorf("false alarm: %v", got)
	}
}

func TestFind(t *testing.T) {
	n := testNames()
	for _, s := range []string{"Janes NAS", "at JANENAS today", "core-sw.smith-family.net", "see smith-family.net", "S3Z9NB0K123456",
		"02:00:00:aa:bb:01", "10.9.1.2", "hildegard"} {
		if len(n.Find("before "+s+" after")) == 0 {
			t.Errorf("%q isn't found", s)
		}
	}
}

func TestRackNames(t *testing.T) {
	n := testNames()
	if got := n.Rack("Smith basement"); got != "Rack 1" {
		t.Errorf("the first rack is %q", got)
	}
	if got := n.Rack("Smith garage"); got != "Rack 2" {
		t.Errorf("the next rack is %q", got)
	}
}

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPNG(t *testing.T) {
	b := testPNG(t, 30, 20)
	out, w, h, err := PNG(append(bytes.Clone(b), "something after the end"...))
	if err != nil || w != 30 || h != 20 || !bytes.Equal(out, b) {
		t.Fatalf("%d×%d, %d of %d bytes: %v", w, h, len(out), len(b), err)
	}
	for name, bad := range map[string][]byte{"nothing": nil, "text": []byte("<svg></svg>"), "cut off": b[:len(b)-6], "head only": b[:8]} {
		if _, _, _, err := PNG(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	broken := bytes.Clone(b)
	broken[20] ^= 1
	if _, _, _, err := PNG(broken); err == nil {
		t.Error("a wrong checksum is accepted")
	}
}

func TestCardAndFormats(t *testing.T) {
	up, w := 99.912, 180.4
	st := Stats{Devices: 14, Guests: 30, Services: 52, Links: 20, FastLinks: 3, Uptime: &up, Watts: &w}
	if got := Summary(st); got != "14 devices · 30 guests · 52 services · 99.91 % · 180 W" {
		t.Errorf("summary %q", got)
	}
	if got := Summary(Stats{Devices: 1, Services: 1}); got != "1 device · 1 service" {
		t.Errorf("summary %q", got)
	}
	svg := string(CardSVG(st, Options{Title: "Basement <lab>"}))
	for _, want := range []string{"Basement &lt;lab&gt;", "3 at 10G or faster", "180 W", "power draw"} {
		if !strings.Contains(svg, want) {
			t.Errorf("card lacks %q", want)
		}
	}
	if !strings.Contains(string(CardSVG(Stats{}, Options{})), DefaultTitle) {
		t.Error("default title")
	}
	for p, want := range map[float64]string{100: "100 %", 99.999: "100 %", 99.95: "99.95 %", 97.27: "97.2 %"} {
		if got := Percent(p); got != want {
			t.Errorf("Percent(%v) = %q", p, got)
		}
	}
	links := []Link{{A: "a", B: "b", SpeedMbps: 10000}, {A: "b", B: "a", SpeedMbps: 10000}, {A: "a", B: "c", SpeedMbps: 1000}}
	if n, fast := Cables(links); n != 2 || fast != 1 {
		t.Errorf("cables %d, fast %d: a bond is one", n, fast)
	}
}

func TestPage(t *testing.T) {
	page := string(Page("Lab <b>", []Part{{Name: "card", Title: "Stats", SVG: "<svg></svg>"}, {Name: "map", Title: "Network map", Width: 800, Height: 500}},
		time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC), "/share/tok"))
	for _, want := range []string{"Lab &lt;b&gt;", `href="/share/tok/1.svg"`, `<img src="/share/tok/2.png" width="800" height="500"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q: %s", want, page)
		}
	}
	if csp := PageCSP(); strings.Contains(page, "<script") || !strings.HasPrefix(csp, "default-src 'none'; style-src 'sha256-") || strings.Contains(csp, "unsafe") {
		t.Errorf("csp %s", csp)
	}
}

// What people called their cluster's Gateways stays out of pictures (decision 0192).
func TestGatewayNamesAreLeftOut(t *testing.T) {
	n := NewNames(nil)
	out, err := n.Clean("routes", []byte(`{"routes":[{"host":"a.example.internal","proxy":"gateway:net/zebrafish,net/quokka","proxy_label":"Gateway zebrafish + quokka",
		"chain":[{"kind":"proxy","label":"Gateway zebrafish + quokka on box"}]}]}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(out.Body); strings.Contains(s, "zebrafish") || strings.Contains(s, "quokka") || !strings.Contains(s, `"proxy_label":"Gateway"`) || !strings.Contains(s, `"label":"Gateway on box"`) {
		t.Errorf("%s", s)
	}
}

// A print queue and a printer's place are the owner's words.
func TestCleanAPrinter(t *testing.T) {
	_, body := clean(t, testNames(), "health", `{"items":[{"device_name":"Label printer","kind":"printer","name":"printer",
	 "detail":{"state":"idle","queues":["jane-printer","hall_queue"],"location":"Janes office"}}]}`, Options{})
	for _, no := range []string{"hall", "office"} {
		if strings.Contains(body, no) {
			t.Errorf("%q shows: %s", no, body)
		}
	}
	if !strings.Contains(body, "Queue 1") || !strings.Contains(body, `"state":"idle"`) {
		t.Errorf("got %s", body)
	}
}
