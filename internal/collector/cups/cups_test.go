package cups

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
)

func parse(t *testing.T, raw collector.Raw) *collector.Snapshot {
	t.Helper()
	snap, err := Parse("print", raw)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// of is the snapshot of a server at 10.0.0.5 with these queues.
func of(t *testing.T, f printersFile) *collector.Snapshot {
	t.Helper()
	f.ServerIP = "10.0.0.5"
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, collector.Raw{filePrinters: b})
}

func usb(queue string) printerWire {
	return printerWire{Queue: queue, State: 3, USB: true, Serial: "X0X000000", Key: "usb/X0X000000"}
}

func TestParse(t *testing.T) {
	raw, err := collector.ReadRaw("../../../testdata/cups/synthetic-2.4")
	if err != nil {
		t.Fatal(err)
	}
	snap := parse(t, raw)
	if len(snap.Devices) != 2 {
		t.Fatalf("devices = %+v", snap.Devices)
	}
	var keys []string
	for _, d := range snap.Devices {
		keys = append(keys, d.Key)
		if d.Kind != model.KindOther || d.AttachedIP != "10.0.0.5" || d.MgmtIP != "" {
			t.Errorf("device = %+v", d)
		}
	}
	if !slices.Equal(keys, []string{"ipp://Example%20(USB)._ipp._tcp.local/", "usb/X0X000000"}) {
		t.Errorf("keys = %v", keys)
	}
	// No info: the queue's name. No model in the address: the queue's.
	if d := snap.Devices[0]; d.Name != "Inkjet" || d.Model != "Example Inkjet" {
		t.Errorf("ipp-usb = %+v", d)
	}
	if d := snap.Devices[1]; d.Name != "Desk printer" || d.Serial != "X0X000000" || d.Vendor != "Brother" || d.Model != "HL-0000 series" {
		t.Errorf("usb = %+v", d)
	}
	if want := []model.NameHint{{IP: "10.0.0.9", Name: "Hall printer", Rank: model.NameLease, Source: "print"}}; !reflect.DeepEqual(snap.Names, want) {
		t.Errorf("names = %+v", snap.Names)
	}
	if !slices.Equal(snap.HealthRead, keys) {
		t.Errorf("health read = %v", snap.HealthRead)
	}
	if len(snap.Warnings) != 0 {
		t.Errorf("warnings = %v", snap.Warnings)
	}
}

func TestStatus(t *testing.T) {
	for _, tc := range []struct {
		state  int
		reason string
		want   model.Status
	}{
		{3, "none", model.StatusUnknown},
		{4, "none", model.StatusUnknown},
		{5, "paused", model.StatusUnknown},
		{3, "offline", model.StatusDown},
		{3, "offline-report", model.StatusDown},
		{3, "offline-error", model.StatusDown},
	} {
		p := usb("one")
		p.State, p.Reasons = tc.state, []string{tc.reason}
		if got := of(t, printersFile{Printers: []printerWire{p}}).Devices[0].Status; got != tc.want {
			t.Errorf("state %d, %s: %s, want %s", tc.state, tc.reason, got, tc.want)
		}
	}
}

func TestHealth(t *testing.T) {
	toner := func(level, low int) []supply {
		return []supply{{Name: "Black toner", Type: "toner", Level: level, Low: low}}
	}
	for name, tc := range map[string]struct {
		state    int
		reasons  []string
		supplies []supply
		want     []string // no reasons = ok
	}{
		"idle":             {state: 3},
		"offline":          {state: 3, reasons: []string{"offline"}, want: []string{"offline"}},
		"offline report":   {state: 3, reasons: []string{"offline-report"}, want: []string{"offline"}},
		"offline error":    {state: 3, reasons: []string{"offline-error", "offline-report"}, want: []string{"offline"}},
		"stopped":          {state: 5, want: []string{"queue is stopped"}},
		"error":            {state: 3, reasons: []string{"media-jam-error"}, want: []string{"media jam"}},
		"warning":          {state: 3, reasons: []string{"toner-low-warning"}, want: []string{"toner low"}},
		"not a problem":    {state: 3, reasons: []string{"toner-low-report", "none", "paused", "connecting-to-device", "cups-waiting-for-job-completed"}},
		"low":              {state: 3, supplies: toner(5, 10), want: []string{"Black toner is low"}},
		"at the low level": {state: 3, supplies: toner(10, 10), want: []string{"Black toner is low"}},
		"not known -1":     {state: 3, supplies: toner(-1, 10)},
		"not known -2":     {state: 3, supplies: toner(-2, 10)},
		"not known -3":     {state: 3, supplies: toner(-3, 10)},
		"empty waste box":  {state: 3, supplies: []supply{{Name: "Waste box", Type: "waste-toner"}}},
	} {
		p := usb("one")
		p.State, p.Reasons, p.Supplies = tc.state, tc.reasons, tc.supplies
		snap := of(t, printersFile{Printers: []printerWire{p}})
		if len(snap.Health) != 1 {
			t.Fatalf("%s: health = %+v", name, snap.Health)
		}
		h := snap.Health[0]
		status := model.HealthOK
		if len(tc.want) > 0 {
			status = model.HealthWarning
		}
		if h.Kind != model.HealthPrinter || h.DeviceKey != "usb/X0X000000" || h.Name != "printer" || h.Status != status || !slices.Equal(h.Reasons, tc.want) {
			t.Errorf("%s: %+v, want %s %q", name, h, status, tc.want)
		}
	}
}

func TestDetail(t *testing.T) {
	for state, want := range map[int]string{3: "idle", 4: "printing", 5: "stopped"} {
		a, b := usb("a"), usb("b")
		a.Queue, b.State, b.Location = "a", state, "Office"
		b.Supplies = []supply{{Name: "Black toner", Type: "toner", Level: 60, Low: 10}}
		got := of(t, printersFile{Printers: []printerWire{b, a}}).Health[0].Detail
		w := map[string]any{"state": want, "server": "10.0.0.5", "queues": []string{"a", "b"}, "supplies": b.Supplies, "location": "Office"}
		if !reflect.DeepEqual(got, w) {
			t.Errorf("detail = %v, want %v", got, w)
		}
	}
}

// The first queue by name that has a location says where the printer is.
func TestLocation(t *testing.T) {
	a, b, c := usb("a"), usb("b"), usb("c")
	b.Location, c.Location = "Office", "Hall"
	if got := of(t, printersFile{Printers: []printerWire{c, b, a}}).Health[0].Detail["location"]; got != "Office" {
		t.Errorf("location = %v", got)
	}
	if got, ok := of(t, printersFile{Printers: []printerWire{a}}).Health[0].Detail["location"]; ok {
		t.Errorf("no location: %v", got)
	}
}

func TestSameModelNoSerial(t *testing.T) {
	q := func(queue string) printerWire {
		return printerWire{Queue: queue, State: 3, USB: true, Key: "usb://Brother/HL-0000%20series"}
	}
	for _, ps := range [][]printerWire{{q("a"), q("b")}, {q("b"), q("a")}} {
		snap := of(t, printersFile{Printers: ps})
		if len(snap.Devices) != 1 || snap.Devices[0].Key != "usb://Brother/HL-0000%20series" || snap.Devices[0].Name != "a" {
			t.Errorf("devices = %+v", snap.Devices)
		}
	}
}

func warned(snap *collector.Snapshot, text string) bool {
	return slices.ContainsFunc(snap.Warnings, func(w string) bool { return strings.Contains(w, text) })
}

func TestHidden(t *testing.T) {
	if snap := of(t, printersFile{Hidden: 2}); !warned(snap, "doesn't say how its printers are connected") {
		t.Errorf("warnings = %v", snap.Warnings)
	}
}

func TestLoopback(t *testing.T) {
	snap := of(t, printersFile{Loopback: true, Printers: []printerWire{usb("one")}})
	if !warned(snap, "LAN address") {
		t.Errorf("warnings = %v", snap.Warnings)
	}
	if len(snap.Devices) != 1 || snap.Devices[0].AttachedIP != "" {
		t.Errorf("devices = %+v", snap.Devices)
	}
}

// ipp builds an answer with one group per queue.
func ippQueue(queue, uri string, more ...[]byte) []byte {
	a := [][]byte{attr(0x42, "printer-name", queue), attr(0x23, "printer-state", "\x00\x00\x00\x03")}
	if uri != "" {
		a = append(a, attr(0x45, "device-uri", uri))
	}
	return group(0x04, append(a, more...)...)
}

func collectorFor(t *testing.T, url, user string) *Collector {
	t.Helper()
	c, err := New(config.CUPS{Common: config.Common{Name: "print", URL: url}, Username: user, Password: "secret"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// literalOnly is a resolver that knows addresses and no names, without asking DNS.
func literalOnly(_ context.Context, _, host string) ([]netip.Addr, error) {
	a, err := netip.ParseAddr(host)
	if err != nil {
		return nil, err
	}
	return []netip.Addr{a}, nil
}

// A slow resolver must not use up the scan.
func TestLookupTimeout(t *testing.T) {
	c := collectorFor(t, "http://print.invalid", "")
	c.resolve = func(ctx context.Context, _, _ string) ([]netip.Addr, error) {
		if d, ok := ctx.Deadline(); !ok || time.Until(d) > 2*time.Second {
			t.Errorf("deadline = %v %v", d, ok)
		}
		return nil, context.DeadlineExceeded
	}
	if got := c.lookup(context.Background(), "print.invalid"); got != "" {
		t.Errorf("lookup = %q", got)
	}
}

func TestServerNotFound(t *testing.T) {
	b, err := json.Marshal(printersFile{Printers: []printerWire{usb("one")}})
	if err != nil {
		t.Fatal(err)
	}
	snap := parse(t, collector.Raw{filePrinters: b})
	if !warned(snap, "use its IP address") {
		t.Errorf("warnings = %v", snap.Warnings)
	}
	if len(snap.Devices) != 1 || snap.Devices[0].AttachedIP != "" {
		t.Errorf("devices = %+v", snap.Devices)
	}
}

// A queue that points at this machine or the server says nothing about another device's name.
func TestNoNameForTheServer(t *testing.T) {
	net := func(ip string) printerWire { return printerWire{Queue: ip, State: 3, Host: ip, IP: ip} }
	if snap := of(t, printersFile{Printers: []printerWire{net("127.0.0.1"), net("::1"), net("10.0.0.5")}}); len(snap.Names) != 0 {
		t.Errorf("names = %+v", snap.Names)
	}
}

// An implicit class (0x10000) is no printer of this server.
func TestImplicitClass(t *testing.T) {
	p := usb("one")
	p.Type = 0x10000
	if snap := of(t, printersFile{Printers: []printerWire{p}}); len(snap.Devices) != 0 {
		t.Errorf("devices = %+v", snap.Devices)
	}
}

func TestFetch(t *testing.T) {
	int4 := func(n byte) string { return string([]byte{0, 0, 0, n}) }
	for user, path := range map[string]string{"": "", "rackward": "/print"} {
		var requests int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
			body, _ := io.ReadAll(r.Body)
			u, p, auth := r.BasicAuth()
			if r.Method != "POST" || r.URL.Path != path+"/" || r.Header.Get("Content-Type") != "application/ipp" || !bytes.Equal(body, getPrinters) {
				t.Errorf("request = %s %s %q %q", r.Method, r.URL, r.Header.Get("Content-Type"), body)
			}
			if auth != (user != "") || (auth && (u != user || p != "secret")) {
				t.Errorf("auth = %q %q %v", u, p, auth)
			}
			_, _ = w.Write(answer(0,
				ippQueue("one", "usb://Brother/HL-0000%20series?serial=X0X000000",
					attr(0x41, "printer-info", "Desk printer"), attr(0x41, "printer-location", "Office"),
					attr(0x41, "printer-make-and-model", "Brother HL"), attr(0x23, "printer-type", int4(4)),
					attr(0x44, "printer-state-reasons", "none"),
					attr(0x42, "marker-names", "Black toner"), attr(0x42, "", "Drum"),
					attr(0x44, "marker-types", "toner"), attr(0x44, "", "opc"),
					attr(0x21, "marker-levels", int4(60)),
					attr(0x21, "marker-low-levels", int4(10))),
				ippQueue("hall", "socket://10.0.0.9:9100"),
				ippQueue("gone", "socket://printer.invalid:9100"),
				ippQueue("secret", ""),
				ippQueue("class", "", attr(0x23, "printer-type", int4(1))),
			))
		}))
		c := collectorFor(t, srv.URL+path, user)
		c.resolve = literalOnly
		raw, err := c.Fetch(context.Background())
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		if requests != 1 {
			t.Errorf("%d requests", requests)
		}
		var got printersFile
		if err := json.Unmarshal(raw[filePrinters], &got); err != nil {
			t.Fatal(err)
		}
		want := printersFile{ServerIP: "127.0.0.1", Loopback: true, Hidden: 1, Printers: []printerWire{
			{Queue: "one", Info: "Desk printer", Location: "Office", MakeModel: "Brother HL", Type: 4, State: 3, Reasons: []string{"none"},
				USB: true, Serial: "X0X000000", Vendor: "Brother", Model: "HL-0000 series", Key: "usb/X0X000000",
				Supplies: []supply{{Name: "Black toner", Type: "toner", Level: 60, Low: 10}, {Name: "Drum", Type: "opc", Level: -1}}},
			{Queue: "hall", State: 3, Host: "10.0.0.9", IP: "10.0.0.9"},
			{Queue: "gone", State: 3, Host: "printer.invalid"},
			{Queue: "secret", State: 3},
			{Queue: "class", Type: 1, State: 3},
		}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
		if names := parse(t, raw).Names; len(names) != 1 || names[0].IP != "10.0.0.9" {
			t.Errorf("names = %+v", names)
		}
	}
}

// "No value" (RFC 8010, 3.5.2) is absent, not 0, and doesn't move the values after it.
func TestQueueNoValue(t *testing.T) {
	int4 := func(n byte) string { return string([]byte{0, 0, 0, n}) }
	got, err := decode(answer(0, ippQueue("one", "usb://Brother/HL",
		attr(0x13, "printer-info", "?"), attr(0x12, "printer-state-reasons", ""),
		attr(0x42, "marker-names", "Black"), attr(0x13, "", ""), attr(0x42, "", "Cyan"), attr(0x42, "", "Drum"),
		attr(0x13, "marker-levels", ""), attr(0x21, "", int4(5)), attr(0x21, "", int4(60)), attr(0x10, "", ""),
		attr(0x21, "marker-low-levels", int4(10)), attr(0x13, "", ""), attr(0x13, "", ""), attr(0x21, "", int4(20)))))
	if err != nil {
		t.Fatal(err)
	}
	p := queue(got[0])
	want := []supply{{Name: "Black", Level: -1, Low: 10}, {Name: "Cyan", Level: 60}, {Name: "Drum", Level: -1, Low: 20}}
	if !reflect.DeepEqual(p.Supplies, want) || p.Info != "" || len(p.Reasons) != 0 {
		t.Errorf("supplies %+v, want %+v; info %q, reasons %q", p.Supplies, want, p.Info, p.Reasons)
	}
	if h := of(t, printersFile{Printers: []printerWire{p}}).Health[0]; h.Status != model.HealthOK {
		t.Errorf("health = %+v", h)
	}
}

func TestFetchRefused(t *testing.T) {
	for code, want := range map[int]string{400: "ServerAlias", 401: "password", 403: "allow", 426: "https"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		_, err := collectorFor(t, srv.URL, "").Fetch(context.Background())
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%d: %v, want %q", code, err, want)
		}
	}
}

func TestRefusesAnythingElse(t *testing.T) {
	c := collectorFor(t, "http://10.0.0.5:631", "")
	printJob := slices.Clone(getPrinters)
	printJob[2], printJob[3] = 0x00, 0x02
	for _, tc := range []struct {
		path string
		body []byte
	}{{"/", printJob}, {"/printers/x", getPrinters}, {"/admin/", getPrinters}} {
		req, err := http.NewRequest("POST", "http://10.0.0.5:631"+tc.path, bytes.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := httpx.Do(c.hc, req); !errors.Is(err, httpx.ErrWriteRefused) {
			t.Errorf("POST %s: %v", tc.path, err)
		}
	}
}
