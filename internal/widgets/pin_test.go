package widgets

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// A widget that borrows a source's login keeps to the source's remembered
// certificate, and gets a new client when that changes (decision 0204).
func TestBorrowedLoginKeepsToTheRememberedCertificate(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = io.WriteString(w, "[]")
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshake
	srv.StartTLS()
	t.Cleanup(srv.Close)
	lent := Lent{Kind: "prowlarr", URL: srv.URL, CertSHA256: httpx.Fingerprint(srv.Certificate().Raw), Fields: map[string]string{"api_key": "LENT-KEY"}}
	src := lender{"media/prowlarr": lent}
	m := &Manager{Store: &memStore{}, Lender: src}
	d, ok := Get("prowlarr")
	if !ok {
		t.Fatal("no prowlarr widget")
	}
	get := func() error {
		conf, err := m.conf(context.Background(), d, Config{Slug: "prowlarr", Borrow: &BorrowRef{From: "media", Name: "prowlarr"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		c, err := m.client(1, d, conf)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.HC.Get(srv.URL)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	if err := get(); err != nil || asked.Load() != 1 {
		t.Fatalf("the remembered certificate: %v", err)
	}
	lent.CertSHA256 = httpx.Fingerprint([]byte("another certificate"))
	src["media/prowlarr"] = lent
	if err := get(); err == nil || asked.Load() != 1 {
		t.Errorf("another certificate: %v, %d requests", err, asked.Load())
	}
}
