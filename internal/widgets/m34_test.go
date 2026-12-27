package widgets

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector/backupapps"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/secret"
)

// TestInternetSwitch: with *Widgets that call internet services* off, an
// internet widget can't be added, tested or read, so no request leaves the
// LAN (M34); turned on, it reads.
func TestInternetSwitch(t *testing.T) {
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"status":"default","queries":5}]}`))
	}))
	defer srv.Close()
	var on atomic.Bool
	st := &memStore{}
	m := &Manager{Store: st, Box: box, Internet: func(context.Context) bool { return on.Load() },
		Transport: func(o httpx.Options) (*http.Client, error) {
			to, _ := url.Parse(srv.URL)
			o.Transport = rewrite{to: to}
			return httpx.New(o)
		}}
	ctx := context.Background()
	key := "NEXTDNS-KEY"
	conf := Config{Tile: "t", Slug: "nextdns", Settings: map[string]string{"profile": "abc"}, Secrets: map[string]*string{"key": &key}}
	if _, err := m.Add(ctx, conf); !errors.Is(err, ErrInternet) {
		t.Fatalf("added with the switch off: %v", err)
	}
	if res := m.Test(ctx, 0, conf); res.OK || !strings.Contains(res.Error, "internet") {
		t.Errorf("tested with the switch off: %+v", res)
	}
	on.Store(true)
	id, err := m.Add(ctx, conf)
	if err != nil {
		t.Fatal(err)
	}
	if vals, err := m.Read(ctx, st.ws[id]); err != nil || vals[0].Value != 5.0 {
		t.Fatalf("read with the switch on: %v %+v", err, vals)
	}
	on.Store(false)
	before := calls.Load()
	if _, err := m.Read(ctx, st.ws[id]); !errors.Is(err, ErrInternet) {
		t.Errorf("read with the switch off again: %v", err)
	}
	if calls.Load() != before {
		t.Error("a request left with the switch off")
	}
	var hosts []string
	for _, s := range InternetServices() {
		hosts = append(hosts, s.Calls...)
	}
	if got := strings.Join(hosts, " "); len(hosts) < 3 || !strings.Contains(got, "api.nextdns.io") {
		t.Errorf("InternetServices calls %v", got)
	}
}

// TestRowsInput: a "rows" setting is checked (columns, options, size), and
// fields of rows that aren't set are left off the card.
func TestRowsInput(t *testing.T) {
	d, _ := Get("prometheusmetric")
	in := d.input("metrics")
	if p := checkRows(in, `[{"label":"Load","query":"node_load1","format":"number"}]`); len(p) != 0 {
		t.Errorf("good rows refused: %v", p)
	}
	for _, bad := range []string{`{"a":1}`, `[{"nope":"x"}]`, `[{"format":"furlongs"}]`, `[{"query":5}]`,
		`[` + strings.Repeat(`{"label":"x"},`, 8) + `{"label":"x"}]`} {
		if p := checkRows(in, bad); len(p) == 0 {
			t.Errorf("bad rows accepted: %s", bad)
		}
	}
	cfg := Config{Slug: "prometheusmetric", Fields: nil}
	e := &Entry{Values: []Value{
		{Key: "m1", Label: "Load", Format: FNumber, Value: 0.5, Dynamic: true},
		{Key: "m2", Absent: true},
	}}
	e.At = fixedNow
	r := Render(cfg, e)
	if len(r.Blocks) != 1 || r.Blocks[0].Label != "Load" || r.Blocks[0].Format != FNumber {
		t.Errorf("render: %+v", r.Blocks)
	}
}

// TestM34GuardRefusals: the new allow-lists pass only their reads.
func TestM34GuardRefusals(t *testing.T) {
	var seen atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { seen.Add(1); _, _ = w.Write([]byte(`{}`)) }))
	defer srv.Close()
	ctx := context.Background()
	for _, tc := range []struct {
		slug, method, path, body string
	}{
		{"urbackup", "POST", "/x?a=start_backup", "ses=a"},
		{"urbackup", "POST", "/x?a=status", "ses=a&remove_client=1"},
		{"komodo", "POST", "/read", `{"type":"GetSecret","params":{}}`},
		{"komodo", "POST", "/execute", `{"type":"StopStack","params":{}}`},
		{"fritzbox", "POST", "/igdupnp/control/WANIPConn1", fritzBody("WANIPConnection", "ForceTermination")},
		{"openmediavault", "POST", "/rpc.php", `{"service":"system","method":"reboot","params":{}}`},
		{"zabbix", "POST", "/api_jsonrpc.php", `{"jsonrpc":"2.0","method":"host.delete","params":[1],"id":1}`},
		{"homeassistant", "POST", "/api/services/light/turn_on", `{}`},
		{"backrest", "POST", "/v1.Backrest/Backup", `{}`},
		{"uptimerobot", "POST", "/v2/deleteMonitor", `format=json&id=1`},
	} {
		d, _ := Get(tc.slug)
		c, err := NewClient(d, &Conf{URL: strings.Replace(srv.URL, "http", defaultStr(d.firstScheme(), "http"), 1), Inputs: map[string]string{}}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.Do(ctx, tc.method, tc.path, []byte(tc.body), nil, true); err == nil {
			t.Errorf("%s: %s %s %s was sent", tc.slug, tc.method, tc.path, tc.body)
		}
	}
	if seen.Load() != 0 {
		t.Errorf("the server saw %d requests, want none", seen.Load())
	}
}

// TestUrbackupHash matches UrBackup's web login (md5, PBKDF2-SHA256, md5),
// worked out independently.
func TestUrbackupHash(t *testing.T) {
	for _, tc := range []struct {
		rounds int
		want   string
	}{{1000, "cdf9194df35579c116c66a2ec9681ff8"}, {0, "a3ecb7f4f385735c60d71d9223e72005"}} {
		got, err := backupapps.UrBackupHash("s4lt", "r4nd", "hunter2", tc.rounds)
		if err != nil || got != tc.want {
			t.Errorf("rounds %d: %s %v, want %s", tc.rounds, got, err, tc.want)
		}
	}
}

// TestNISRead reads apcupsd's records up to the empty one.
func TestNISRead(t *testing.T) {
	var b []byte
	for _, l := range []string{"STATUS   : ONLINE \n", "LOADPCT  : 18.0 Percent\n", "END APC  : 2026-12-09\n", ""} {
		b = append(b, byte(len(l)>>8), byte(len(l)))
		b = append(b, l...)
	}
	m, err := readNIS(strings.NewReader(string(b)))
	if err != nil || m["STATUS"] != "ONLINE" || m["LOADPCT"] != "18.0 Percent" || len(m) != 2 {
		t.Errorf("readNIS = %v, %v", m, err)
	}
}
