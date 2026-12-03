package model

import (
	"encoding/hex"
	"strings"
)

// NormalizeMAC accepts aa:bb:cc:dd:ee:ff, AA-BB-CC-DD-EE-FF, aabb.ccdd.eeff and
// aabbccddeeff and returns lowercase aa:bb:cc:dd:ee:ff. Leading zeros may be
// left out of a colon or dash group (2:c4:b5:0:1a:71, as BSD and macOS arp
// print it). ok is false for anything that is not exactly six bytes.
func NormalizeMAC(s string) (mac string, ok bool) {
	s = strings.TrimSpace(s)
	if p := unpadded(s); p != "" {
		s = p
	}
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

// unpadded pads a MAC written as six colon- or dash-separated groups of one
// or two hex digits with at least one short group ("2:c4:b5:0:1a:71"), or
// returns "".
func unpadded(s string) string {
	for _, sep := range []string{":", "-"} {
		g := strings.Split(s, sep)
		if len(g) != 6 {
			continue
		}
		short := false
		for i, x := range g {
			if len(x) < 1 || len(x) > 2 {
				return ""
			}
			if len(x) == 1 {
				short = true
				g[i] = "0" + x
			}
		}
		if short {
			return strings.Join(g, sep)
		}
		return ""
	}
	return ""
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
// not all-zero, not broadcast/multicast, not a well-known shared MAC
// (VRRP 00:00:5e:00:01:xx / 00:00:5e:00:02:xx, Junos internal 00:0b:ca:fe:00:00).
func UsableMAC(mac string) bool {
	if len(mac) != 17 {
		return false
	}
	// 00:0b:ca:fe:00:00 is on the internal bme0 interface of every Junos EX switch.
	if mac == "00:00:00:00:00:00" || mac == "00:0b:ca:fe:00:00" {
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
