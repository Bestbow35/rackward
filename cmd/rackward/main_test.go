package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/Bestbow35/rackward/internal/store"
)

func TestVersionAndUsage(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"version"}, &out, &errb); code != 0 {
		t.Fatalf("version exit %d", code)
	}
	if !strings.HasPrefix(out.String(), "rackward dev") {
		t.Errorf("version output %q", out.String())
	}
	if code := run(context.Background(), nil, &out, &errb); code != 2 {
		t.Errorf("no args exit %d, want 2", code)
	}
	if code := run(context.Background(), []string{"bogus"}, &out, &errb); code != 2 ||
		!strings.Contains(errb.String(), `unknown command "bogus"`) {
		t.Errorf("unknown command: exit %d, stderr %q", code, errb.String())
	}
}

func TestLicenses(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(context.Background(), []string{"licenses"}, &out, &errb); code != 0 {
		t.Fatalf("licenses exit %d, stderr %q", code, errb.String())
	}
	for _, want := range []string{
		"GNU AFFERO GENERAL PUBLIC LICENSE",
		"Go standard library and runtime",
		"github.com/gorilla/websocket",
		"react-dom",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q", want)
		}
	}
}

func TestServeReportsConfigErrors(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(cfg, []byte("log: { level: loud }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var errb bytes.Buffer
	if code := run(context.Background(), []string{"serve", "-config", cfg}, io.Discard, &errb); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "log.level") {
		t.Errorf("stderr should name the bad field: %q", errb.String())
	}
}

// End to end: serve starts, answers /healthz and /, and shuts down cleanly on cancel.
func TestServeStartsAndStops(t *testing.T) {
	port := freePort(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "c.yaml")
	body := fmt.Sprintf("server: { listen: \"127.0.0.1:%d\", auth: none }\nstorage: { path: %q }\n",
		port, filepath.Join(dir, "p.db"))
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	var logs bytes.Buffer
	go func() { done <- run(ctx, []string{"serve", "-config", cfg}, io.Discard, &logs) }()

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	waitFor(t, base+"/healthz")
	for _, p := range []string{"/healthz", "/", "/api/session", "/api/topology"} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+p, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Errorf("GET %s: %d", p, resp.StatusCode)
		}
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit %d; logs:\n%s", code, logs.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatal("server did not shut down")
	}
}

// A taken port ends serve at once with a message naming it, before the
// database is made or upgraded (decision 0131).
func TestServeOnATakenPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	dir := t.TempDir()
	cfg, db := filepath.Join(dir, "c.yaml"), filepath.Join(dir, "p.db")
	body := fmt.Sprintf("server: { listen: %q, auth: none }\nstorage: { path: %q }\n", ln.Addr().String(), db)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- run(context.Background(), []string{"serve", "-config", cfg}, io.Discard, &logs) }()
	select {
	case code := <-done:
		if code != 1 || !strings.Contains(logs.String(), "in use") {
			t.Errorf("exit %d: %s", code, logs.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatal("serve goes on without its port")
	}
	if _, err := os.Stat(db); !os.IsNotExist(err) {
		t.Errorf("the database was touched: %v", err)
	}
}

// M30: serve with services.checks: false runs no check loop. A service listed
// in the config is never connected to, the Services list says checks are off,
// and the log says why.
func TestServeChecksOff(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var accepted atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = c.Close()
		}
	}()
	port := freePort(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "c.yaml")
	body := fmt.Sprintf("server: { listen: \"127.0.0.1:%d\", auth: none }\nstorage: { path: %q }\n"+
		"services:\n  checks: false\n  manual:\n    - { name: app, kind: tcp, target: %q }\n",
		port, filepath.Join(dir, "p.db"), ln.Addr().String())
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	var logs bytes.Buffer
	go func() { done <- run(ctx, []string{"serve", "-config", cfg}, io.Discard, &logs) }()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	waitFor(t, base+"/healthz")
	// A running check loop syncs the listed service at once (and checks it on
	// its next tick): give it the time to show up.
	time.Sleep(1500 * time.Millisecond)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/services", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), `"checks_off":true`) || !strings.Contains(string(b), `"services":[]`) {
		t.Errorf("services: %s", b)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("exit %d: %s", code, logs.String())
	}
	if n := accepted.Load(); n != 0 {
		t.Errorf("the listed service was connected to %d times with checks off", n)
	}
	if !strings.Contains(logs.String(), "service checks are off") {
		t.Errorf("the log doesn't say checks are off:\n%s", logs.String())
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func waitFor(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("%s never came up", url)
}

// Password mode (the default) without a hash serves only the first-run
// setup: /api is closed until the admin account exists (decision 0027), and
// reset-login removes that account again.
func TestServeWithoutPasswordAsksForAccount(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "c.yaml")
	port := freePort(t)
	body := fmt.Sprintf("server: { listen: \"127.0.0.1:%d\" }\nstorage: { path: %q }\n", port, filepath.Join(dir, "p.db"))
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RACKWARD_SERVER_ADMIN_PASSWORD_HASH", "")
	ctx, cancel := context.WithCancel(context.Background())
	var errb bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- run(ctx, []string{"serve", "-config", cfg}, io.Discard, &errb) }()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	waitFor(t, base+"/healthz")

	get := func(path string) (int, string) {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, base+path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := get("/api/session"); code != 200 || !strings.Contains(body, `"setup":true`) {
		t.Errorf("session: %d %s", code, body)
	}
	if code, _ := get("/api/topology"); code != 401 {
		t.Errorf("topology before setup: %d, want 401", code)
	}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, base+"/api/setup",
		strings.NewReader(`{"username":"owner","password":"correct horse"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("setup: %d", resp.StatusCode)
	}
	if code, body := get("/api/session"); strings.Contains(body, `"setup":true`) {
		t.Errorf("session after setup: %d %s", code, body)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("serve exit %d: %s", code, errb.String())
	}
	if !strings.Contains(errb.String(), "no admin account yet") {
		t.Errorf("start-up log should say the account is missing: %s", errb.String())
	}

	var out bytes.Buffer
	if code := run(context.Background(), []string{"reset-login", "-config", cfg}, &out, &errb); code != 0 ||
		!strings.Contains(out.String(), "removed") {
		t.Errorf("reset-login: exit %d, %q %q", code, out.String(), errb.String())
	}

	// With a password in the config there's nothing to remove here, unless it
	// was changed in the app (decision 0044): then the config's applies again.
	t.Setenv("RACKWARD_SERVER_ADMIN_PASSWORD_HASH", "$2a$10$abcdefghijklmnopqrstuuVwK1yZ8c2m0Yb6uQ3n5f7h9j1l3n5pa")
	errb.Reset()
	if code := run(context.Background(), []string{"reset-login", "-config", cfg}, &out, &errb); code != 1 ||
		!strings.Contains(errb.String(), "config") {
		t.Errorf("reset-login with a config password: exit %d, %q", code, errb.String())
	}
	st, err := store.Open(context.Background(), filepath.Join(dir, "p.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	err = st.CreateAccount(context.Background(), store.Account{Username: "lab-owner", PasswordHash: "h", ReplacesConfig: "c"})
	_ = st.Close()
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := run(context.Background(), []string{"reset-login", "-config", cfg}, &out, &errb); code != 0 ||
		!strings.Contains(out.String(), "applies again with the username admin") {
		t.Errorf("reset-login over a replaced password: exit %d, %q %q", code, out.String(), errb.String())
	}
}

func TestHashPassword(t *testing.T) {
	in := filepath.Join(t.TempDir(), "pw")
	for _, c := range []struct {
		input string
		code  int
	}{{"correct horse battery\n", 0}, {"short\n", 1}} {
		if err := os.WriteFile(in, []byte(c.input), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(in)
		if err != nil {
			t.Fatal(err)
		}
		var out, errb bytes.Buffer
		code := hashPassword([]string{"-cost", "10"}, f, &out, &errb)
		f.Close()
		if code != c.code {
			t.Errorf("%q: exit %d (%s)", c.input, code, errb.String())
		}
		if code == 0 {
			if err := bcrypt.CompareHashAndPassword(bytes.TrimSpace(out.Bytes()), []byte("correct horse battery")); err != nil {
				t.Errorf("hash doesn't verify: %v (%q)", err, out.String())
			}
		}
	}
}
