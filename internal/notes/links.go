package notes

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Links between notes and what they're about (M29, decision 0057).
//
// A link is written [[target]] or [[target|label]] in a note's Markdown:
//
//	[[Power cut: bringing the lab back]]   a note, by its title (case-insensitive)
//	[[note:12|Power cut runbook]]          a note, by ID (what the picker writes: survives a rename)
//	[[device:<id>|pve-01]]                 a device
//	[[service:<number>|HTTP :8006]]        a service
//
// Links inside `code` and fenced code blocks are text, as in the page's
// renderer (web/src/markdown.tsx), which follows the same rules. A backslash
// before the first bracket turns a link off.

// Link kinds.
const (
	LinkNote    = "note"    // by ID
	LinkTitle   = "title"   // a note, by title
	LinkDevice  = "device"  // device:<id>
	LinkService = "service" // service:<number>
)

// Link is one [[…]] in a note.
type Link struct {
	Kind   string
	Target string // LinkNote: the ID; LinkTitle: the title as written; LinkDevice: the ID; LinkService: the number
	Label  string // the text after "|", "" when none
	Raw    string // everything between [[ and ]], the key the page resolves it by
}

// Key is what a link points at, for matching: titles compare case-insensitively.
func (l Link) Key() string {
	if l.Kind == LinkTitle {
		return LowerTitle(l.Target)
	}
	return l.Target
}

// LowerTitle is how titles are compared: lower case, spaces collapsed.
func LowerTitle(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// maxLinks bounds what one note can index (a note is up to 256 KiB).
const maxLinks = 500

// maxTarget is the longest link text read.
const maxTarget = 300

// parseLink reads the inside of [[…]].
func parseLink(raw string) (Link, bool) {
	target, label, _ := strings.Cut(raw, "|")
	target, label = strings.TrimSpace(target), strings.TrimSpace(label)
	if target == "" || utf8.RuneCountInString(raw) > maxTarget {
		return Link{}, false
	}
	l := Link{Target: target, Label: label, Raw: raw, Kind: LinkTitle}
	switch {
	case strings.HasPrefix(target, "device:"):
		id := strings.TrimPrefix(target, "device:")
		if id == "" || strings.ContainsAny(id, " /\t") {
			return Link{}, false
		}
		l.Kind, l.Target = LinkDevice, id
	case strings.HasPrefix(target, "service:"):
		n, err := strconv.ParseInt(strings.TrimPrefix(target, "service:"), 10, 64)
		if err != nil || n <= 0 {
			return Link{}, false
		}
		l.Kind, l.Target = LinkService, strconv.FormatInt(n, 10)
	case strings.HasPrefix(target, "note:"):
		n, err := strconv.ParseInt(strings.TrimPrefix(target, "note:"), 10, 64)
		if err != nil || n <= 0 {
			return Link{}, false
		}
		l.Kind, l.Target = LinkNote, strconv.FormatInt(n, 10)
	}
	return l, true
}

// scan walks text outside code, calling fn for each link with its byte span
// [from, to). fn returning false stops the walk.
func scan(text string, fn func(l Link, from, to int) bool) {
	n := 0
	inFence := ""
	for off := 0; off < len(text); {
		end := strings.IndexByte(text[off:], '\n')
		line := text[off:]
		next := len(text)
		if end >= 0 {
			line = text[off : off+end]
			next = off + end + 1
		}
		t := strings.TrimSpace(line)
		switch {
		case inFence != "":
			if strings.HasPrefix(t, inFence) {
				inFence = ""
			}
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			inFence = t[:3]
		default:
			if !scanLine(line, off, func(l Link, from, to int) bool {
				if n++; n > maxLinks {
					return false
				}
				return fn(l, from, to)
			}) {
				return
			}
		}
		off = next
	}
}

func scanLine(line string, base int, fn func(l Link, from, to int) bool) bool {
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\':
			i++ // an escaped character is text
		case line[i] == '`':
			j := strings.IndexByte(line[i+1:], '`')
			if j < 0 {
				continue
			}
			i += j + 1
		case line[i] == '[' && i+1 < len(line) && line[i+1] == '[':
			j := strings.Index(line[i+2:], "]]")
			if j < 0 {
				return true
			}
			inner := line[i+2 : i+2+j]
			if strings.ContainsAny(inner, "[]") {
				continue
			}
			if l, ok := parseLink(inner); ok {
				if !fn(l, base+i, base+i+2+j+2) {
					return false
				}
				i += 2 + j + 1
			}
		}
	}
	return true
}

// ParseLinks lists the links in a note's Markdown, in order, each distinct
// target once.
func ParseLinks(text string) []Link {
	var out []Link
	seen := map[string]bool{}
	scan(text, func(l Link, _, _ int) bool {
		k := l.Kind + "\x00" + l.Key()
		if !seen[k] {
			seen[k] = true
			out = append(out, l)
		}
		return true
	})
	return out
}

// RewriteLinks replaces every link with what repl returns for it (the text
// that goes in its place).
func RewriteLinks(text string, repl func(Link) string) string {
	if !strings.Contains(text, "[[") {
		return text
	}
	var b strings.Builder
	last := 0
	scan(text, func(l Link, from, to int) bool {
		b.WriteString(text[last:from])
		b.WriteString(repl(l))
		last = to
		return true
	})
	b.WriteString(text[last:])
	return b.String()
}

// PlainLinks turns links into their label, or what they point at: for text
// read without Rackward (the recovery plan).
func PlainLinks(text string) string {
	return RewriteLinks(text, func(l Link) string {
		if l.Label != "" {
			return l.Label
		}
		return l.Target
	})
}
