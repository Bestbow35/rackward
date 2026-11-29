package secret

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSealOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "secret.key")
	b, err := Load(path, "")
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", fi, err)
	}
	s, err := b.Seal("0123456789abcdef", "media:sonarr")
	if err != nil || strings.Contains(s, "0123456789abcdef") || !strings.HasPrefix(s, "v1:") {
		t.Fatalf("sealed = %q (%v)", s, err)
	}
	if p, err := b.Open(s, "media:sonarr"); err != nil || p != "0123456789abcdef" {
		t.Fatalf("open = %q (%v)", p, err)
	}
	// Bound to its row: another context doesn't decrypt.
	if _, err := b.Open(s, "media:radarr"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("other context: %v", err)
	}
	// The same file gives the same key; a new file doesn't.
	b2, _ := Load(path, "")
	if p, err := b2.Open(s, "media:sonarr"); err != nil || p != "0123456789abcdef" {
		t.Fatalf("reloaded key: %q %v", p, err)
	}
	b3, _ := Load(filepath.Join(t.TempDir(), "other.key"), "")
	if _, err := b3.Open(s, "media:sonarr"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("other key: %v", err)
	}
	// Two seals of the same value differ (random nonce).
	s2, _ := b.Seal("0123456789abcdef", "media:sonarr")
	if s2 == s {
		t.Fatal("nonce reused")
	}
}

func TestEnvKey(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	path := filepath.Join(t.TempDir(), "secret.key")
	if _, err := Load(path, key); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a key file was written although the env var is set")
	}
	if _, err := Load(path, "not base64!"); err == nil {
		t.Fatal("bad env value accepted")
	}
}
