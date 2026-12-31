package httpx

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// ErrCertChanged is returned when a server presents another certificate than
// the remembered one (Options.CertSHA256). Nothing has been sent to it then.
var ErrCertChanged = errors.New("the server's certificate isn't the remembered one")

// Fingerprint is the SHA-256 of a certificate (DER), written the way browsers
// and openssl do: AB:CD:….
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return formatFingerprint(sum[:])
}

func formatFingerprint(sum []byte) string {
	parts := make([]string, len(sum))
	for i, b := range sum {
		parts[i] = fmt.Sprintf("%02X", b)
	}
	return strings.Join(parts, ":")
}

// ParseFingerprint reads a certificate's SHA-256 with or without colons or
// spaces, in either case, and returns it as Fingerprint writes it.
func ParseFingerprint(s string) (string, error) {
	b, err := hex.DecodeString(strings.NewReplacer(":", "", " ", "").Replace(strings.TrimSpace(s)))
	if err != nil || len(b) != sha256.Size {
		return "", errors.New("must be a certificate's SHA-256 fingerprint: 64 hex digits, with or without colons")
	}
	return formatFingerprint(b), nil
}

// pin makes c accept the certificate with that fingerprint and no other,
// whoever signed it and whatever its name and dates. The handshake still
// proves that the server holds the certificate's key.
func pin(c *tls.Config, fingerprint string) error {
	want, err := ParseFingerprint(fingerprint)
	if err != nil {
		return fmt.Errorf("cert_sha256: %w", err)
	}
	c.InsecureSkipVerify = true //nolint:gosec // VerifyConnection below takes its place
	c.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return ErrCertChanged
		}
		if got := Fingerprint(cs.PeerCertificates[0].Raw); got != want {
			return fmt.Errorf("%w (cert_sha256): it presents %s", ErrCertChanged, got)
		}
		return nil
	}
	return nil
}
