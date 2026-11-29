// Package secret encrypts small secrets (API keys typed into the UI) for
// storage in the database (decision 0014). AES-256-GCM with a random nonce per
// value; the app name is bound in as associated data, so a ciphertext copied
// to another row doesn't decrypt.
//
// The key comes from RACKWARD_SECRET_KEY (base64, 32 bytes) or a key file
// (default: secret.key next to the database), created with mode 0600 on first
// use. A copy of the database alone doesn't reveal the secrets.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EnvKey names the environment variable that can hold the key.
const EnvKey = "RACKWARD_SECRET_KEY"

const prefix = "v1:"

// ErrUnreadable: a stored secret can't be decrypted (another key file).
var ErrUnreadable = errors.New("secret: can't decrypt (was the key file replaced?)")

// Box seals and opens secrets with one key.
type Box struct {
	aead cipher.AEAD
	key  []byte
}

// New builds a Box from a 32-byte key.
func New(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secret: key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead, key: append([]byte(nil), key...)}, nil
}

// Load returns a Box from envValue (base64) if set, else from the key file at
// path, creating it (0600, 32 random bytes) if it doesn't exist.
func Load(path, envValue string) (*Box, error) {
	if strings.TrimSpace(envValue) != "" {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(envValue))
		if err != nil {
			return nil, fmt.Errorf("secret: %s: not base64: %w", EnvKey, err)
		}
		return New(key)
	}
	b, err := os.ReadFile(path) //nolint:gosec // operator-controlled data dir
	switch {
	case err == nil:
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil {
			return nil, fmt.Errorf("secret: %s: not base64: %w", path, err)
		}
		return New(key)
	case !errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("secret: %w", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // see above
	if err != nil {
		return nil, fmt.Errorf("secret: create %s: %w", path, err)
	}
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(key) + "\n"); err != nil {
		_ = f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return New(key)
}

// Seal encrypts plain, bound to context (e.g. "media:sonarr").
func (b *Box) Seal(plain, context string) (string, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	out := b.aead.Seal(nonce, nonce, []byte(plain), []byte(context))
	return prefix + base64.StdEncoding.EncodeToString(out), nil
}

// Open decrypts a value made by Seal with the same context.
func (b *Box) Open(sealed, context string) (string, error) {
	if !strings.HasPrefix(sealed, prefix) {
		return "", ErrUnreadable
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(sealed, prefix))
	if err != nil || len(raw) < b.aead.NonceSize() {
		return "", ErrUnreadable
	}
	n := b.aead.NonceSize()
	plain, err := b.aead.Open(nil, raw[:n], raw[n:], []byte(context))
	if err != nil {
		return "", ErrUnreadable
	}
	return string(plain), nil
}

// Derive returns a 32-byte key for another use, named by label (HMAC-SHA256
// of the label under the box's key): the config mask's fingerprints (M20).
func (b *Box) Derive(label string) []byte {
	h := hmac.New(sha256.New, b.key)
	h.Write([]byte(label))
	return h.Sum(nil)
}
