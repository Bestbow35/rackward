package httpx

import (
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A remembered certificate is the only one accepted, and nothing is sent to a
// server that presents another (decision 0204).
func TestRememberedCertificate(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { asked.Add(1) }))
	srv.TLS = &tls.Config{MaxVersion: tls.VersionTLS12, MinVersion: tls.VersionTLS12}
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshakes
	srv.StartTLS()
	t.Cleanup(srv.Close)
	own := Fingerprint(srv.Certificate().Raw)
	other := Fingerprint([]byte("another certificate"))

	for _, c := range []struct {
		name string
		o    Options
		ok   bool
	}{
		{"as usual", Options{}, false},
		{"remembered", Options{CertSHA256: own}, true},
		{"written like a browser's", Options{CertSHA256: strings.ToLower(strings.ReplaceAll(own, ":", ""))}, true},
		{"another one", Options{CertSHA256: other}, false},
		// insecure doesn't loosen it.
		{"another one, and insecure", Options{CertSHA256: other, Insecure: true}, false},
		{"another one, old TLS", Options{CertSHA256: other, OldTLS: true}, false},
		{"remembered, old TLS", Options{CertSHA256: own, OldTLS: true}, true},
	} {
		asked.Store(0)
		c.o.Timeout = 5 * time.Second
		c.o.Auth = func(r *http.Request) { r.SetBasicAuth("rackward", "secret") }
		hc, err := New(c.o)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		for range 2 { // the second time the TLS session could be resumed
			resp, err := hc.Get(srv.URL)
			if err == nil {
				_ = resp.Body.Close()
			}
			if (err == nil) != c.ok {
				t.Errorf("%s: err = %v", c.name, err)
			}
			if c.o.CertSHA256 != "" && !c.ok && (!errors.Is(err, ErrCertChanged) || !strings.Contains(err.Error(), own)) {
				t.Errorf("%s: the error doesn't say which certificate was presented: %v", c.name, err)
			}
			hc.CloseIdleConnections()
		}
		if !c.ok && asked.Load() != 0 {
			t.Errorf("%s: a request was sent", c.name)
		}
	}
}

func TestParseFingerprint(t *testing.T) {
	want := Fingerprint([]byte("x"))
	for _, s := range []string{want, strings.ToLower(want), strings.ReplaceAll(want, ":", ""), " " + strings.ReplaceAll(want, ":", " ") + "\n"} {
		if got, err := ParseFingerprint(s); err != nil || got != want {
			t.Errorf("%q = %q, %v", s, got, err)
		}
	}
	// A SHA-1 fingerprint, which browsers show beside it, is another thing.
	for _, s := range []string{"", "AB:CD", want + ":00", want[:59], strings.Replace(want, want[:2], "zz", 1)} {
		if got, err := ParseFingerprint(s); err == nil {
			t.Errorf("%q was read as %q", s, got)
		}
	}
	if _, err := New(Options{CertSHA256: "AB:CD"}); err == nil {
		t.Error("a client was built with a fingerprint that isn't one")
	}
}
