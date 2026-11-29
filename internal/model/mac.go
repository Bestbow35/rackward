package model

import (
	"encoding/hex"
	"strings"
)

// NormalizeMAC accepts aa:bb:cc:dd:ee:ff, AA-BB-CC-DD-EE-FF, aabb.ccdd.eeff and
// aabbccddeeff and returns lowercase aa:bb:cc:dd:ee:ff. ok is false for
// anything that is not exactly six bytes.
func NormalizeMAC(s string) (mac string, ok bool) {
	s = strings.TrimSpace(s)
	r := strings.NewReplacer(":", "", "-", "", ".", "")
	h := r.Replace(s)
	if len(h) != 12 {
		return "", false
	}
	// Separators, if any, must split the string into 2-digit or 4-digit groups.
	if len(s) != 12 && len(s) != 17 && len(s) != 14 {
		return "", false
	}
	b, err := hex.DecodeString(h)
	if err != nil {
		return "", false
	}
	return FormatMAC(b), true
}

// FormatMAC formats six raw bytes as aa:bb:cc:dd:ee:ff.
func FormatMAC(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, 17)
	for i, x := range b {
		if i > 0 {
			out = append(out, ':')
		}
		out = append(out, digits[x>>4], digits[x&0x0f])
	}
	return string(out)
}

// MustMAC normalises s, returning "" when it is not a MAC.
func MustMAC(s string) string {
	m, _ := NormalizeMAC(s)
	return m
}

// UsableMAC reports whether a normalised MAC can identify a device:
// not all-zero, not broadcast/multicast, not a well-known shared virtual MAC
// (VRRP 00:00:5e:00:01:xx / 00:00:5e:00:02:xx).
func UsableMAC(mac string) bool {
	if len(mac) != 17 {
		return false
	}
	if mac == "00:00:00:00:00:00" {
		return false
	}
	b, err := hex.DecodeString(mac[0:2])
	if err != nil || b[0]&0x01 != 0 { // multicast / broadcast bit
		return false
	}
	if strings.HasPrefix(mac, "00:00:5e:00:01:") || strings.HasPrefix(mac, "00:00:5e:00:02:") {
		return false
	}
	return true
}
