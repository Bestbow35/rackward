package httpx

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestGuardRefusesWrites(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer srv.Close()
	c, err := New(Options{AllowWrite: []string{"POST /login"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		method, path string
		ok           bool
	}{
		{"GET", "/x", true},
		{"POST", "/login", true},
		{"POST", "/rest/system/identity", false},
		{"PATCH", "/login", false},
		{"DELETE", "/x", false},
	} {
		req, _ := http.NewRequestWithContext(ctx, tc.method, srv.URL+tc.path, nil)
		_, _, err := Do(c, req)
		if tc.ok && err != nil {
			t.Errorf("%s %s: %v", tc.method, tc.path, err)
		}
		if !tc.ok && !errors.Is(err, ErrWriteRefused) {
			t.Errorf("%s %s: want refusal, got %v", tc.method, tc.path, err)
		}
	}
	if hits != 2 {
		t.Errorf("server saw %d requests, want 2 (refused writes must never leave the process)", hits)
	}
}

func TestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	c, _ := New(Options{Timeout: 100 * time.Millisecond})
	start := time.Now()
	if _, err := Get(context.Background(), c, srv.URL); err == nil {
		t.Fatal("want timeout error")
	}
	if time.Since(start) > time.Second {
		t.Errorf("timeout not honoured: %s", time.Since(start))
	}
}

func TestStatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	}))
	defer srv.Close()
	c, _ := New(Options{})
	_, err := Get(context.Background(), c, srv.URL+"/a")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 403 || !strings.Contains(err.Error(), "privilege") {
		t.Fatalf("got %v", err)
	}
}

// A minimal RFC 7616 server (MD5, qop=auth), like SwitchOS.
func TestDigest(t *testing.T) {
	const user, pass, realm, nonce = "admin", "s3cret", "CRS", "abc123"
	paramRE := regexp.MustCompile(`(\w+)=("[^"]*"|[^,\s]+)`)
	md := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		h := r.Header.Get("Authorization")
		if !strings.HasPrefix(h, "Digest ") {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm=%q, qop="auth", nonce=%q`, realm, nonce))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		p := map[string]string{}
		for _, m := range paramRE.FindAllStringSubmatch(h, -1) {
			p[m[1]] = strings.Trim(m[2], `"`)
		}
		ha1 := md(user + ":" + realm + ":" + pass)
		ha2 := md(r.Method + ":" + p["uri"])
		want := md(ha1 + ":" + nonce + ":" + p["nc"] + ":" + p["cnonce"] + ":auth:" + ha2)
		if p["response"] != want || p["username"] != user {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, "{ok:0x01}")
	}))
	defer srv.Close()

	c, _ := New(Options{Digest: &Credentials{Username: user, Password: pass}})
	for i := range 3 {
		body, err := Get(context.Background(), c, srv.URL+"/sys.b")
		if err != nil || string(body) != "{ok:0x01}" {
			t.Fatalf("request %d: %q %v", i, body, err)
		}
	}
	// First request: challenge + answer; later ones pre-authorised.
	if calls != 4 {
		t.Errorf("server calls = %d, want 4", calls)
	}

	bad, _ := New(Options{Digest: &Credentials{Username: user, Password: "wrong"}})
	if _, err := Get(context.Background(), bad, srv.URL+"/sys.b"); err == nil {
		t.Error("wrong password accepted")
	}
}
