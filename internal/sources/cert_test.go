package sources

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCheckCertificate(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	key := func() *ecdsa.PrivateKey {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	caKey := key()
	caTmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"},
		NotBefore: now.AddDate(-5, 0, 0), NotAfter: now.AddDate(5, 0, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)

	// serve answers with a leaf signed by the test CA, or by itself.
	serve := func(byCA bool, notAfter time.Time, ip string) string {
		k := key()
		leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "nas-01.lab.example"},
			NotBefore: now.AddDate(-1, 0, 0), NotAfter: notAfter, DNSNames: []string{"nas-01.lab.example"},
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		if ip != "" {
			leaf.IPAddresses = []net.IP{net.ParseIP(ip)}
		}
		parent, signer := leaf, k
		if byCA {
			parent, signer = ca, caKey
		}
		der, err := x509.CreateCertificate(rand.Reader, leaf, parent, &k.PublicKey, signer)
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewUnstartedServer(http.NotFoundHandler())
		srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: k}}, MinVersion: tls.VersionTLS12}
		srv.StartTLS()
		t.Cleanup(srv.Close)
		return srv.URL
	}
	plain := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(plain.Close)
	later, earlier := now.AddDate(1, 0, 0), now.AddDate(0, -1, 0)

	no := false
	for _, c := range []struct {
		name, url, state string
		insecure         *bool
		says             string
	}{
		{"trusted", serve(true, later, "127.0.0.1"), CertTrusted, &no, "trusted"},
		{"self-signed", serve(false, later, "127.0.0.1"), CertUntrusted, &no, "compare the fingerprint"},
		{"self-signed, other name", serve(false, later, ""), CertUntrusted, &no, "Self-signed"},
		{"self-signed, expired", serve(false, earlier, "127.0.0.1"), CertUntrusted, &no, "Self-signed"},
		{"trusted, other name", serve(true, later, ""), CertWrongName, &no, "nas-01.lab.example"},
		{"trusted, expired", serve(true, earlier, "127.0.0.1"), CertExpired, &no, "2026-05-01"},
		{"http", "http://10.0.0.5", CertNone, &no, "no certificate"},
		{"socket proxy", "tcp://10.0.0.30:2375", CertNone, &no, "no certificate"},
		{"no scheme", "10.0.0.5:8006", CertUnreachable, nil, "https://"},
		{"https on a plain port", strings.Replace(plain.URL, "http://", "https://", 1), CertUnreachable, nil, "Couldn't check"},
		{"empty", "", CertUnreachable, nil, "https://"},
	} {
		got := checkCertificate(context.Background(), c.url, roots, now)
		same := (got.Insecure == nil) == (c.insecure == nil) && (got.Insecure == nil || *got.Insecure == *c.insecure)
		if got.State != c.state || !same || !strings.Contains(got.Message, c.says) {
			t.Errorf("%s: state %q, insecure %v, message %q; want %q, %v, …%q…",
				c.name, got.State, got.Insecure, got.Message, c.state, c.insecure, c.says)
		}
		// Only a certificate this host can't trust is remembered unasked; whatever was read can be.
		if got.Remember != (c.state == CertUntrusted) {
			t.Errorf("%s: remember = %v", c.name, got.Remember)
		}
		if read := c.state != CertNone && c.state != CertUnreachable; read != (got.SHA256 != "") {
			t.Errorf("%s: fingerprint %q", c.name, got.SHA256)
		}
	}
}
