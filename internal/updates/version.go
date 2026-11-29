// Package updates says what needs updating (M19, decision 0034): it pairs
// what every device, container and app runs with the newer version its own
// system reports, or (opt-in) a release feed / registry knows of, and with
// known CVEs for that version. Pure: no network, no store.
package updates

import (
	"strconv"
	"strings"
	"unicode"
)

// Compare orders two version strings: -1 when a is older than b, 0 when
// they're the same, 1 when a is newer. It compares dot/dash separated parts,
// numbers as numbers ("7.10" > "7.9"), ignores a leading "v", and puts a
// pre-release ("1.2-rc1", "1.2beta") before its release.
func Compare(a, b string) int {
	pa, pb := parts(a), parts(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		switch {
		case i >= len(pa):
			return extra(pb[i:])
		case i >= len(pb):
			return -extra(pa[i:])
		}
		if c := comparePart(pa[i], pb[i]); c != 0 {
			return c
		}
	}
	return 0
}

// extra: the longer version has these parts left. "1.2.1" > "1.2", but
// "1.2-rc1" < "1.2".
func extra(rest []string) int {
	if isNum(rest[0]) {
		return -1 // the other side has more numbers: it's newer
	}
	if preRelease(rest[0]) {
		return 1 // the other side is a pre-release of this one
	}
	return -1
}

func comparePart(a, b string) int {
	na, ea := strconv.ParseUint(a, 10, 64)
	nb, eb := strconv.ParseUint(b, 10, 64)
	switch {
	case ea == nil && eb == nil:
		switch {
		case na < nb:
			return -1
		case na > nb:
			return 1
		}
		return 0
	case ea == nil: // a number beats a word ("1.2.1" > "1.2.beta")
		return 1
	case eb == nil:
		return -1
	}
	return strings.Compare(strings.ToLower(a), strings.ToLower(b))
}

// parts splits "v7.20.4-rc1" into ["7" "20" "4" "rc" "1"].
func parts(v string) []string {
	v = strings.TrimSpace(v)
	if len(v) > 1 && (v[0] == 'v' || v[0] == 'V') && unicode.IsDigit(rune(v[1])) {
		v = v[1:]
	}
	var out []string
	var cur strings.Builder
	digit := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range v {
		switch {
		case r == '.' || r == '-' || r == '_' || r == '+' || r == ' ':
			flush()
		case unicode.IsDigit(r):
			if !digit {
				flush()
			}
			digit = true
			cur.WriteRune(r)
		default:
			if digit {
				flush()
			}
			digit = false
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

func isNum(s string) bool {
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

func preRelease(s string) bool {
	s = strings.ToLower(s)
	for _, p := range []string{"alpha", "beta", "rc", "pre", "dev", "a", "b"} {
		if s == p {
			return true
		}
	}
	return false
}

// IsVersion reports whether s looks like a version (starts with a number,
// after an optional "v"): "1.27", "v2.1.0-alpine", not "latest" or "stable".
func IsVersion(s string) bool {
	p := parts(s)
	return len(p) > 0 && isNum(p[0]) && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), "sha")
}

// shape is a version's form with the numbers taken out: "1.27.3-alpine" →
// "N.N.N-alpine", "v1.2" → "vN.N". Two tags of the same image are
// comparable when their shapes match.
func shape(s string) string {
	var b strings.Builder
	digit := false
	for _, r := range s {
		if unicode.IsDigit(r) {
			if !digit {
				b.WriteByte('N')
			}
			digit = true
			continue
		}
		digit = false
		b.WriteRune(r)
	}
	return b.String()
}
