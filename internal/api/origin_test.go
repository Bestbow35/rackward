package api

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/model"
)

// askAs sends a request to a server under another name.
func askAs(t *testing.T, srv *httptest.Server, host, method, path, body string, hdr ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// A website that points its own name at Rackward (DNS rebinding) gets
// nothing where no login stands in between (decision 0131).
func TestUnknownHostWithoutALogin(t *testing.T) {
	st, _ := labStore(t)
	srv := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone, Hosts: []string{"rackward.example.com"}}})
	for _, host := range []string{"10.0.0.5:8080", "[fd00::5]:8080", "127.0.0.1", "localhost:8080", "nas", "nas.lan:8080", "NAS.Local",
		"rackward.home.arpa", "rackward.example.com", "RACKWARD.example.com.:443"} {
		if code, body := askAs(t, srv, host, "GET", "/api/topology", ""); code != 200 {
			t.Errorf("%s: %d %s", host, code, body)
		}
	}
	for _, host := range []string{"evil.example.net:8080", "10-0-0-5.example.org", "rackward.example.com.example.net", "evillan"} {
		want := 403
		if host == "evillan" { // a name without a dot isn't a website's
			want = 200
		}
		code, body := askAs(t, srv, host, "GET", "/api/topology", "")
		if code != want || (want == 403 && !strings.Contains(body, "server.allowed_hosts")) {
			t.Errorf("%s: %d %s", host, code, body)
		}
	}
	if code, body := askAs(t, srv, "evil.example.net", "GET", "/", ""); code != 403 || !strings.Contains(body, "IP address") {
		t.Errorf("the page itself: %d %s", code, body)
	}
	if code, _ := askAs(t, srv, "evil.example.net", "GET", "/healthz", ""); code != 200 {
		t.Errorf("healthz under any name: %d", code)
	}

	demo := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthNone, Demo: true}})
	if code, _ := askAs(t, demo, "demo.example.net", "GET", "/api/topology", ""); code != 200 {
		t.Errorf("the demo under any name: %d", code)
	}

	// With a login every name works, except for creating the account.
	open := apiServer(t, Deps{Data: st, Auth: AuthConfig{Mode: AuthPassword, Accounts: &memAccounts{}}})
	if code, _ := askAs(t, open, "rackward.example.net", "GET", "/api/session", ""); code != 200 {
		t.Errorf("session: %d", code)
	}
	account := `{"username":"owner","password":"correct horse"}`
	if code, body := askAs(t, open, "evil.example.net", "POST", "/api/setup", account); code != 403 || !strings.Contains(body, "allowed_hosts") {
		t.Errorf("set-up under a website's name: %d %s", code, body)
	}
	if code, body := askAs(t, open, "nas.lan", "POST", "/api/setup", account); code != 200 {
		t.Errorf("set-up: %d %s", code, body)
	}
}

// The first visitor creates the account, but not one from the internet.
func TestSetupOnlyFromNearby(t *testing.T) {
	srv := apiServer(t, Deps{Auth: AuthConfig{Mode: AuthPassword, Accounts: &memAccounts{}}})
	account := `{"username":"owner","password":"correct horse"}`
	if code, body := askAs(t, srv, "10.0.0.5", "POST", "/api/setup", account, "X-Forwarded-For", "203.0.113.9"); code != 403 ||
		!strings.Contains(body, "admin_password_hash") {
		t.Errorf("from the internet: %d %s", code, body)
	}
	if code, body := askAs(t, srv, "10.0.0.5", "POST", "/api/setup", account, "X-Forwarded-For", "10.0.0.50"); code != 200 {
		t.Errorf("from the network: %d %s", code, body)
	}
	for addr, want := range map[string]bool{"127.0.0.1:1": true, "10.1.2.3:1": true, "[fd12::1]:1": true, "[fe80::1]:1": true,
		sharedRange.Addr().Next().String() + ":1": true, "203.0.113.9:1": false, "[2001:db8:ffff::1]:1": false, "nonsense": false} {
		r := httptest.NewRequest("POST", "/api/setup", nil)
		r.RemoteAddr = addr
		if got := fromNearby(r); got != want {
			t.Errorf("fromNearby(%s) = %v", addr, got)
		}
	}
}

// X-Forwarded-For counts from the right: what the client wrote itself stands
// on the left and is ignored, as is the whole header from an untrusted peer.
func TestClientAddr(t *testing.T) {
	a := newAuth(AuthConfig{Mode: AuthPassword, TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("10.0.0.2/32")}})
	for _, c := range []struct{ peer, header, want string }{
		{"10.0.0.9:5", "10.0.0.66", "10.0.0.9"},
		{"127.0.0.1:5", "", "127.0.0.1"},
		{"127.0.0.1:5", "10.0.0.50", "10.0.0.50"},
		{"127.0.0.1:5", "203.0.113.4, 10.0.0.50", "10.0.0.50"},
		{"127.0.0.1:5", "203.0.113.4, 10.0.0.50, 10.0.0.2", "10.0.0.50"},
		{"127.0.0.1:5", "10.0.0.50, nonsense", "127.0.0.1"},
		{"127.0.0.1:5", "10.0.0.2, 127.0.0.1", "10.0.0.2"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		if c.header != "" {
			r.Header.Set("X-Forwarded-For", c.header)
		}
		if got := a.clientAddr(r); got != c.want {
			t.Errorf("%s with %q: %s, want %s", c.peer, c.header, got, c.want)
		}
	}
}

// Guesses sent at once count like guesses sent one after the other, each
// client behind a proxy has its own, and the log says a block once.
func TestLoginLimitHolds(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct horse"), bcrypt.DefaultCost) // slow enough to overlap
	var log auditSink
	srv := apiServer(t, Deps{Auth: AuthConfig{Mode: AuthPassword, PasswordHash: hash,
		TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}, Audit: log.record})
	guess := func(from, password string) int {
		resp, _ := do(t, nil, "POST", srv.URL+"/api/login", `{"password":"`+password+`"}`, "X-Forwarded-For", from)
		return resp.StatusCode
	}
	var mu sync.Mutex
	got := map[int]int{}
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			code := guess("10.0.0.66", "nope")
			mu.Lock()
			got[code]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if got[401] != loginFailLimit || got[429] != 30-loginFailLimit {
		t.Errorf("30 guesses at once: %v, want %d checked", got, loginFailLimit)
	}
	if code := guess("10.0.0.50", "correct horse"); code != 200 {
		t.Errorf("another client behind the same proxy: %d", code)
	}
	blocked := 0
	for _, e := range log.all() {
		if e.Action == "login_blocked" {
			blocked++
		}
	}
	if blocked != 1 {
		t.Errorf("%d log entries about the block, want 1", blocked)
	}
	// Right passwords never use up the attempts.
	for i := range 2 * loginFailLimit {
		if code := guess("10.0.0.51", "correct horse"); code != 200 {
			t.Fatalf("right password %d: %d", i, code)
		}
	}
}

// A browser that stops reading doesn't hold its stream open (decision 0131).
func TestStreamLetsGoOfAStalledBrowser(t *testing.T) {
	old := writeWait
	writeWait = 300 * time.Millisecond
	b := NewBroker()
	h := New(Deps{Store: fakeStore{}, Web: site, Auth: AuthConfig{Mode: AuthNone}, Broker: b, Log: slog.New(slog.DiscardHandler)})
	ended := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		close(ended)
	}))
	defer func() { srv.CloseClientConnections(); srv.Close(); writeWait = old }()
	c, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = io.WriteString(c, "GET /api/stream HTTP/1.1\r\nHost: localhost\r\n\r\n") // and never reads
	big := []model.Event{{ID: 1, TS: t0, Kind: model.EventLinkDown, Summary: strings.Repeat("x", 1<<20)}}
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		b.PublishEvents(big)
		select {
		case <-ended:
			return
		default:
		}
	}
	t.Error("the stream is still open")
}
