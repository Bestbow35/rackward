// Package notes holds the pure rules for notes and runbooks (M22, decision
// 0037): what looks like a secret, search snippets, which attachments may be
// opened in the browser.
package notes

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// keyValue: "password: x", "token=x", "api key - x"…
var keyValue = regexp.MustCompile(`(?i)\b(password|passwd|passphrase|pwd|pass|pin|secret|token|api[ _-]?key|private[ _-]?key|psk|community)\s*[:=]\s*\S{3,}`)

// pemBlock: a pasted private key.
var pemBlock = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)

// LooksSecret says whether text seems to hold a password or key rather than
// where one is kept. It errs on the side of "no": a long URL, a path or a
// sentence is fine; a "password: …" pair, a private key or a long token mixing
// letters, digits and symbols is not.
func LooksSecret(text string) bool {
	// A [[link]] holds an ID (letters, digits and symbols, 12+ characters): not a secret.
	text = RewriteLinks(text, func(l Link) string {
		if l.Label != "" || l.Kind == LinkTitle {
			return l.Label + titleOnly(l)
		}
		return ""
	})
	if keyValue.MatchString(text) || pemBlock.MatchString(text) {
		return true
	}
	for _, w := range strings.Fields(text) {
		if tokenLike(strings.Trim(w, `.,;:()[]{}"'`)) {
			return true
		}
	}
	return false
}

// tokenLike: 12+ ASCII characters, not a URL, path, address or e-mail, that
// mix letters, digits and symbols (a generated password), or 24+ letters and
// digits mixed (a hex / base64 key). "-", "_" and "." are separators, not
// symbols: "Lab-Server-01" is a name.
func tokenLike(w string) bool {
	n := len(w)
	if n < 12 || strings.Contains(w, "://") || strings.ContainsAny(w, `/\@`) || strings.Count(w, ".") >= 2 {
		return false
	}
	var lower, upper, digit, sym, sep bool
	for _, r := range w {
		switch {
		case r >= utf8.RuneSelf:
			return false // "›", accents: written by a person, not a generator
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		case r == '-' || r == '_' || r == '.':
			sep = true
		default:
			sym = true
		}
	}
	kinds := 0
	for _, b := range []bool{lower, upper, digit, sym} {
		if b {
			kinds++
		}
	}
	if sym {
		return kinds >= 3
	}
	return n >= 24 && digit && (lower || upper) && !sep
}

// Snippet is up to about width characters of text around the first match of
// any word in q (case-insensitive), with "…" where it was cut. No match: the
// start of the text.
func Snippet(text, q string, width int) string {
	text = strings.Join(strings.Fields(text), " ")
	rs := []rune(text)
	if len(rs) <= width {
		return text
	}
	lower := []rune(strings.ToLower(text))
	at := -1
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if i := runeIndex(lower, []rune(w)); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	start := 0
	if at > width/3 {
		start = at - width/3
	}
	end := min(start+width, len(rs))
	if end-start < width {
		start = max(0, end-width)
	}
	s := string(rs[start:end])
	if start > 0 {
		s = "…" + s
	}
	if end < len(rs) {
		s += "…"
	}
	return s
}

func runeIndex(hay, needle []rune) int {
	if len(needle) == 0 {
		return -1
	}
outer:
	for i := 0; i+len(needle) <= len(hay); i++ {
		for j := range needle {
			if hay[i+j] != needle[j] {
				continue outer
			}
		}
		return i
	}
	return -1
}

// Inline says whether an attachment of this type may be opened in the
// browser: PDFs and raster images only. Everything else (HTML, SVG, scripts)
// is downloaded, never rendered on Rackward's origin.
func Inline(typ string) bool {
	switch strings.ToLower(strings.TrimSpace(strings.Split(typ, ";")[0])) {
	case "application/pdf", "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return false
}

// titleOnly is a title link's text when it has no label (it's words, not an ID).
func titleOnly(l Link) string {
	if l.Kind == LinkTitle && l.Label == "" {
		return l.Target
	}
	return ""
}
