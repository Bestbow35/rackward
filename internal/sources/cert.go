package sources

// What certificate does a source's address present, and is it to be verified or
// remembered (decisions 0049, 0204)? The add form asks, so people don't have to
// know. Only the TLS
// handshake is made: nothing is sent, and nothing read but the certificate.

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/collector/router"
)

// What CertificateCheck found.
const (
	CertNone        = "none"        // not an https address: there's nothing to verify
	CertTrusted     = "trusted"     // verifies
	CertUntrusted   = "untrusted"   // signed by itself or by an authority this host doesn't know
	CertWrongName   = "wrong_name"  // a trusted certificate, made for another name
	CertExpired     = "expired"     // a trusted certificate outside its dates
	CertUnreachable = "unreachable" // no certificate could be read
)

// CertificateCheck is what an address presents and what the checkbox should be.
type CertificateCheck struct {
	State string `json:"state"`
	// Insecure is what "Don't verify" should be; null = leave it alone.
	Insecure *bool `json:"insecure"`
	// SHA256 is the fingerprint of the certificate presented, to remember (decision
	// 0204); empty when none was read. Remember: the form should, unasked.
	SHA256   string `json:"sha256,omitempty"`
	Remember bool   `json:"remember,omitempty"`
	Message  string `json:"message"`
}

const certTimeout = 8 * time.Second

// CheckCertificate reads the certificate a source of that kind would get at an
// https address and verifies it
// the way a collector would (this host's trusted authorities, the address's
// name). A certificate this host has no way to trust is to be remembered, so
// that only that one is accepted from then on (decision 0204). A trusted one
// with the wrong name or past its date can be fixed, so that stays the
// person's choice.
func CheckCertificate(ctx context.Context, kind, address string) CertificateCheck {
	// A FRITZ!Box is read on another port than its web page's.
	if u, err := url.Parse(strings.TrimSpace(address)); err == nil && kind == router.KindFritzBox && u.Host != "" {
		address = router.TR064Base(u)
	}
	return checkCertificate(ctx, address, nil, time.Now())
}

// checkCertificate with the authorities (nil = the system's) and the time.
func checkCertificate(ctx context.Context, address string, roots *x509.CertPool, now time.Time) CertificateCheck {
	off := false
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Scheme == "" {
		return CertificateCheck{State: CertUnreachable, Message: "Write the address with https:// or http:// to check its certificate."}
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return CertificateCheck{State: CertNone, Insecure: &off, Message: "Not an https address, so there's no certificate to verify."}
	}
	host, port := u.Hostname(), u.Port()
	if host == "" {
		return CertificateCheck{State: CertUnreachable, Message: "The address has no host name."}
	}
	if port == "" {
		port = "443"
	}
	ctx, cancel := context.WithTimeout(ctx, certTimeout)
	defer cancel()
	cfg := &tls.Config{
		ServerName: host,
		// The certificate is inspected here, not trusted: nothing is sent over
		// this connection. It is verified below.
		InsecureSkipVerify: true, //nolint:gosec // reading the certificate is the point
		MinVersion:         tls.VersionTLS12,
	}
	httpx.AllowOldTLS(cfg) // an old device's certificate can be read too; its source decides what it accepts
	d := tls.Dialer{Config: cfg}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return CertificateCheck{State: CertUnreachable, Message: "Couldn't check the certificate: " + err.Error()}
	}
	defer func() { _ = conn.Close() }()
	tc, ok := conn.(*tls.Conn)
	if !ok || len(tc.ConnectionState().PeerCertificates) == 0 {
		return CertificateCheck{State: CertUnreachable, Message: "Couldn't check the certificate: none was presented."}
	}
	chain := tc.ConnectionState().PeerCertificates
	leaf := chain[0]
	sum := httpx.Fingerprint(leaf.Raw)
	inter := x509.NewCertPool()
	for _, c := range chain[1:] {
		inter.AddCert(c)
	}
	verify := func(name string, at time.Time) error {
		_, err := leaf.Verify(x509.VerifyOptions{DNSName: name, Roots: roots, Intermediates: inter, CurrentTime: at})
		return err
	}
	if verify(host, now) == nil {
		return CertificateCheck{State: CertTrusted, Insecure: &off, SHA256: sum, Message: "The certificate is trusted, so it will be verified."}
	}
	// Why not? Ask again without the name, at a time inside its dates.
	at := now
	if now.After(leaf.NotAfter) {
		at = leaf.NotAfter.Add(-time.Second)
	} else if now.Before(leaf.NotBefore) {
		at = leaf.NotBefore.Add(time.Second)
	}
	if verify("", at) != nil {
		return CertificateCheck{State: CertUntrusted, Insecure: &off, SHA256: sum, Remember: true,
			Message: "Self-signed (or from a private authority this host doesn't know), so Rackward remembers this certificate and accepts no other. " +
				"To be sure it's the right server, compare the fingerprint below with the one your browser shows for its certificate."}
	}
	if !at.Equal(now) {
		return CertificateCheck{State: CertExpired, Insecure: &off, SHA256: sum,
			Message: "The certificate is from a trusted authority but is only valid from " + leaf.NotBefore.UTC().Format(time.DateOnly) +
				" to " + leaf.NotAfter.UTC().Format(time.DateOnly) + ". Renew it (or check this host's clock). To connect anyway, remember this certificate."}
	}
	msg := "The certificate is trusted but isn't made for " + host + "."
	if names := leaf.DNSNames; len(names) > 0 {
		if len(names) > 3 {
			names = names[:3]
		}
		msg += " It's for " + strings.Join(names, ", ") + ": use that name in the address."
	}
	return CertificateCheck{State: CertWrongName, Insecure: &off, SHA256: sum, Message: msg + " To connect anyway, remember this certificate."}
}
