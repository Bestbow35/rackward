package sources

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/collector/router"
)

// Every source that reads an https address keeps to its remembered
// certificate: it reads the server that has it, and sends nothing to one that
// presents another (decision 0204).
func TestEverySourceKeepsToItsRememberedCertificate(t *testing.T) {
	var asked atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		http.Error(w, "{}", http.StatusTeapot)
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the refused handshakes
	srv.StartTLS()
	t.Cleanup(srv.Close)
	own, other := httpx.Fingerprint(srv.Certificate().Raw), httpx.Fingerprint([]byte("another certificate"))
	c, _ := newCat(t, nil)
	n := 0
	for _, k := range Kinds() {
		has := func(name string) bool {
			return slices.ContainsFunc(k.Fields, func(f Field) bool { return f.Name == name })
		}
		if has("insecure") != has("cert_sha256") {
			t.Errorf("%s: a source that can skip the check can remember the certificate too", k.Kind)
		}
		if !has("cert_sha256") {
			continue
		}
		n++
		for _, pin := range []string{own, other} {
			in := Input{Name: "x", Kind: k.Kind, Fields: map[string]any{}, Secrets: map[string]*string{}}
			for _, f := range k.Fields {
				switch {
				case f.Name == "url":
					in.Fields[f.Name] = srv.URL
					if k.Kind == "backup_status" {
						in.Fields[f.Name] = srv.URL + "/status.json"
					}
				case f.Name == "cert_sha256":
					in.Fields[f.Name] = pin
				case f.Name == "username":
					in.Fields[f.Name] = "rackward"
				case f.Name == "token_id":
					in.Fields[f.Name] = f.Placeholder
				case f.Secret:
					in.Secrets[f.Name] = s("secret-0123456789")
				case f.Default != nil:
					in.Fields[f.Name] = f.Default
				case f.Required:
					in.Fields[f.Name] = "x"
				}
			}
			asked.Store(0)
			r := c.Test(context.Background(), in)
			if len(r.Problems) > 0 {
				t.Errorf("%s: %+v", k.Kind, r.Problems)
				break
			}
			if pin == own && asked.Load() == 0 {
				t.Errorf("%s: didn't read the server with the remembered certificate: %s", k.Kind, r.Error)
			}
			if pin == other && asked.Load() != 0 {
				t.Errorf("%s: sent a request to a server with another certificate", k.Kind)
			}
			if pin == other && !strings.Contains(r.Error+strings.Join(r.Warnings, " "), "isn't the remembered one") {
				t.Errorf("%s: doesn't say why: %q %q", k.Kind, r.Error, r.Warnings)
			}
		}
	}
	if n < 30 {
		t.Errorf("only %d kinds were tried", n)
	}
}

// The certificate is read where the source reads: a FRITZ!Box answers on
// another port than its web page.
func TestCertificateIsReadWhereTheSourceReads(t *testing.T) {
	for address, want := range map[string]string{
		"https://10.0.0.1": ":49443", "https://10.0.0.1:443": ":49443", "https://10.0.0.1:8443": ":8443",
	} {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if got := router.TR064Base(u); !strings.HasSuffix(got, want) {
			t.Errorf("%s is read at %s", address, got)
		}
	}
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	for _, kind := range []string{"mikrotik", router.KindFritzBox} {
		if got := CheckCertificate(context.Background(), kind, srv.URL); got.SHA256 != httpx.Fingerprint(srv.Certificate().Raw) || !got.Remember {
			t.Errorf("%s: %+v", kind, got)
		}
	}
}
