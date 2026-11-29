// Package configs is the pure part of config backups (M20, decision 0035):
// masking secrets, rendering configs as stable text, hashing, and the line
// diff the UI shows side by side. No I/O.
package configs

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"sync"
)

// MaskPrefix starts every masked value: "[masked]" or "[masked 3fa1]".
const MaskPrefix = "[masked"

var (
	keyMu   sync.RWMutex
	maskKey []byte
)

// SetMaskKey sets the key masked values are fingerprinted with (derived from
// the install's secret key, at start). Without one, every secret masks to
// "[masked]" and a changed secret doesn't show as a change.
func SetMaskKey(k []byte) {
	keyMu.Lock()
	defer keyMu.Unlock()
	maskKey = append([]byte(nil), k...)
}

// Mask replaces a secret. With a key it keeps a 4-hex-digit fingerprint
// (HMAC of the field name and value), so a changed secret shows as a changed
// line; 16 bits are too few to test guesses against. An empty value stays
// empty (there's nothing to hide, and "no password" is worth seeing).
func Mask(field, value string) string {
	if value == "" || strings.HasPrefix(value, MaskPrefix) {
		return value
	}
	keyMu.RLock()
	k := maskKey
	keyMu.RUnlock()
	if len(k) == 0 {
		return MaskPrefix + "]"
	}
	h := hmac.New(sha256.New, k)
	h.Write([]byte(field))
	h.Write([]byte{0})
	h.Write([]byte(value))
	return MaskPrefix + " " + hex.EncodeToString(h.Sum(nil)[:2]) + "]"
}

// secretName matches field names that hold secrets, in any source's
// spelling: password, passwd, pwd, passphrase, secret, psk, pre-shared-key,
// private-key / privkey, key (alone or as a suffix: wpa key, api key,
// x_authkey), token, community, x_* (UniFi's secret fields), hashes.
var secretName = regexp.MustCompile(`(?i)(^|[-_])(pass(word|wd|phrase)?|pwd|secret|psk|pre-?shared-?key|priv(ate)?-?key|prv|key|wpa-?key|auth-?key|api-?key|token|community|com|cipassword|bcrypt-hash|sha512-hash|authorizedkeys|x_[a-z0-9_]*)$|^x_`)

// notSecret are names the pattern would catch that hold no secret.
var notSecret = map[string]bool{
	"public_key": true, "publickey": true, "public-key": true, "pubkey": true, "key_exchange": true,
	"ipsec_key_exchange": true, "wireguard_public_key": true,
	"keyid": true, "key_id": true, "keytype": true, "key_type": true, "keylength": true, "key-size": true,
	"group_rekey": true, "rekey": true,
	// "key" alone names things more often than it holds a secret (UniFi's
	// settings sections); the renderers that know it's a secret (UCI wifi,
	// OPNsense API keys) mask it themselves.
	"key": true,
}

// IsSecret reports whether a field called name holds a secret.
func IsSecret(name string) bool {
	n := strings.ToLower(name)
	if v, ok := notSecret[n]; ok {
		return !v
	}
	if strings.Contains(n, "public") {
		return false
	}
	return secretName.MatchString(n)
}

// Hash is a config's identity: its content's SHA-256, hex.
func Hash(content string) string {
	s := sha256.Sum256([]byte(content))
	return hex.EncodeToString(s[:])
}
