package scrub

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/snmp"
	"github.com/Bestbow35/rackward/internal/collector/swos"
)

// The leak check can only look for values it already knows are real. This is
// the other half, and it refuses by default: a recording's output may hold
// only the files, fields and text somebody has read and approved
// (approved/<kind>.txt). A new field, a new key or a new word stops the
// scrubber until it is replaced (a scrub tag) or approved.

//go:embed approved/*.txt
var approvedFS embed.FS

// KindKey is the approval list of the scrubbed M1 answer key.
const KindKey = "gate"

// Approved reads the committed approval list of one kind.
func Approved(kind string) (map[string]bool, error) {
	b, err := approvedFS.ReadFile("approved/" + kind + ".txt")
	if err != nil {
		return nil, fmt.Errorf("scrub: no approval list for %q (internal/scrub/approved/%s.txt)", kind, kind)
	}
	out := map[string]bool{}
	for line := range strings.SplitSeq(string(b), "\n") {
		if line = strings.TrimRight(line, "\r"); line != "" && !strings.HasPrefix(line, "# ") {
			out[line] = true
		}
	}
	return out, nil
}

// Unapproved returns what in out is not approved: lines to read and, if they
// identify nothing, add to approved/<kind>.txt. Lines starting with "real "
// are real-looking addresses and record IDs, which can't be approved.
func Unapproved(kind string, out collector.Raw) ([]string, error) {
	ok, err := Approved(kind)
	if err != nil {
		return nil, err
	}
	var bad []string
	for _, l := range Facts(kind, out) {
		if strings.HasPrefix(l, "real ") || !ok[l] {
			bad = append(bad, l)
		}
	}
	return bad, nil
}

// Facts lists everything in out that needs approval, one line each: every file
// name, every field ("<file>: <field>") and every piece of text ("… = text"),
// with fake identifiers shown as <…> and digits as #.
func Facts(kind string, out collector.Raw) []string {
	f := &facts{seen: map[string]bool{}}
	for _, name := range out.Files() {
		file := normalize(name)
		f.add("file " + file)
		body := out[name]
		if kind != snmp.Kind || !snmp.IsWalk(name) { // a walk's OIDs look like addresses: checked by walk
			f.addresses(name, string(body))
		}
		if kind != swos.Kind && kind != snmp.Kind { // their long hex runs are encoded text and bit fields
			f.ids(name, string(body))
		}
		switch {
		case kind == snmp.Kind && snmp.IsWalk(name):
			f.walk(file, body)
		case kind == swos.Kind:
			f.swos(file, name, body)
		default:
			var v any
			dec := json.NewDecoder(bytes.NewReader(body))
			dec.UseNumber()
			if dec.Decode(&v) == nil && !dec.More() {
				f.json(file, "", v)
				continue
			}
			for line := range strings.SplitSeq(string(body), "\n") {
				f.text(file, line)
			}
		}
	}
	slices.Sort(f.lines)
	return f.lines
}

type facts struct {
	lines []string
	seen  map[string]bool
}

func (f *facts) add(line string) {
	if !f.seen[line] {
		f.seen[line] = true
		f.lines = append(f.lines, line)
	}
}

// text records one string found at where.
func (f *facts) text(where, s string) {
	n := normalize(strings.TrimSpace(s))
	if plain(n) {
		return
	}
	if len(n) > 120 { // long text is approved as a whole, by its hash
		sum := sha256.Sum256([]byte(n))
		n = "sha256:" + hex.EncodeToString(sum[:8]) + " " + strings.ToValidUTF8(n[:60], "") + "…"
	}
	f.add(where + " = " + strings.NewReplacer("\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(n))
}

func (f *facts) json(file, at string, v any) {
	where := file + ": " + at
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			f.json(file, at+"."+normalize(k), val)
		}
	case []any:
		for _, val := range x {
			f.json(file, at+"[]", val)
		}
	case string:
		f.add(fieldLine(where))
		f.text(fieldLine(where), x)
	default:
		f.add(fieldLine(where))
	}
}

// fieldLine drops the file from a JSON field, so one approval covers the field
// in every file of the same shape (a numbered node, container or app).
func fieldLine(where string) string { return "field " + where }

func (f *facts) walk(file string, body []byte) {
	w, err := snmp.ParseWalk(body)
	if err != nil {
		f.add("real unreadable SNMP walk " + file)
		return
	}
	for line := range strings.SplitSeq(string(w.Encode()), "\n") {
		oid, rest, found := strings.Cut(line, " ")
		if !found {
			continue
		}
		typ, val, _ := strings.Cut(rest, " ")
		if (typ == "s" || typ == "a") && !isNetmask(oid, val) { // text and addresses; an "o" value is an OID, which only looks like one
			f.addresses(snmp.WalkFile, val)
		}
		f.index(oid)
		column := oid
		if i := strings.LastIndexByte(oid, '.'); i > 0 {
			column = oid[:i]
		}
		switch typ {
		case "s":
			val = strings.Trim(val, `"`)
		case "x": // an octet string: checked when it reads as text
			b, err := hex.DecodeString(val)
			if err != nil || !printable(b) {
				continue
			}
			val = string(b)
		default:
			continue
		}
		f.text("oid "+column, val)
	}
}

// isNetmask reports whether val is a subnet mask in ipAddrTable's mask column.
func isNetmask(oid, val string) bool {
	a, err := netip.ParseAddr(val)
	if err != nil || !a.Is4() || !strings.HasPrefix(oid, ".1.3.6.1.2.1.4.20.1.3.") {
		return false
	}
	b := a.As4()
	host := ^binary.BigEndian.Uint32(b[:])
	return host&(host+1) == 0
}

// index refuses a real address inside a table index: the IP tables
// (ipAddrTable, ipNetToMedia) end in an IPv4 address, the bridge forwarding
// tables in a MAC.
func (f *facts) index(oid string) {
	p := strings.Split(oid, ".")
	switch {
	case (strings.HasPrefix(oid, ".1.3.6.1.2.1.4.20.") || strings.HasPrefix(oid, ".1.3.6.1.2.1.4.22.")) && len(p) > 4:
		f.addresses(snmp.WalkFile, strings.Join(p[len(p)-4:], "."))
	case (strings.HasPrefix(oid, ".1.3.6.1.2.1.17.4.3.") || strings.HasPrefix(oid, ".1.3.6.1.2.1.17.7.1.2.2.")) && len(p) > 6:
		if tail := p[len(p)-6:]; strings.Join(tail, ".") != "0.0.0.0.0.0" && (tail[0] != "2" || tail[1] != "0" || tail[2] != "0") {
			f.add("real MAC in the walk's table index: " + oid)
		}
	default:
		if mac, ok := snmp.IndexMAC(oid); ok && mac != "" && !strings.HasPrefix(mac, "02:00:00:") && mac != "00:00:00:00:00:00" {
			f.add("real MAC in the walk's table index: " + oid)
		}
	}
}

func (f *facts) swos(file, name string, body []byte) {
	var v swos.Value
	var err error
	if name == swos.FileBackup {
		v, err = swos.ParseBackup(body)
	} else {
		v, err = swos.ParseB(body)
	}
	if err != nil {
		f.add("real unreadable SwitchOS file " + file)
		return
	}
	var walk func(v swos.Value, at string)
	walk = func(v swos.Value, at string) {
		switch v.Kind {
		case swos.KindObject:
			for _, x := range v.Fields {
				walk(x.Value, at+"."+x.Key)
			}
		case swos.KindArray:
			for _, x := range v.Items {
				walk(x, at+"[]")
			}
		case swos.KindString:
			f.add("field " + file + ": " + at)
			if printable(v.Str) {
				f.text("field "+file+": "+at, v.Text())
			}
		default:
			f.add("field " + file + ": " + at)
		}
	}
	walk(v, "")
}

func printable(b []byte) bool {
	s := strings.TrimRight(string(b), "\x00")
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r == unicode.ReplacementChar || (!unicode.IsPrint(r) && !unicode.IsSpace(r)) })
}

// ids refuses a record identifier the scrubber didn't make.
func (f *facts) ids(file, s string) {
	for _, x := range reID.FindAllString(s, -1) {
		if !isFakeID(x) {
			f.add("real record ID in " + file + ": " + x)
		}
	}
}

// addresses refuses any address that isn't one of the fake ones.
func (f *facts) addresses(file, s string) {
	for _, x := range reIPv4.FindAllString(s, -1) {
		a, err := netip.ParseAddr(x)
		if err != nil {
			continue
		}
		b := a.As4()
		if b[0] == 10 || b[0] == 127 || b[0] == 0 || b[0] == 255 || a.IsMulticast() {
			continue
		}
		f.add("real address in " + file + ": " + x)
	}
	for _, x := range reMACsep.FindAllString(s, -1) {
		if l := strings.ReplaceAll(strings.ToLower(x), "-", ":"); !strings.HasPrefix(l, "02:00:00") &&
			l != "00:00:00:00:00:00" && l != "ff:ff:ff:ff:ff:ff" {
			f.add("real MAC in " + file + ": " + x)
		}
	}
}

var placeholders = []struct {
	re *regexp.Regexp
	as string
}{
	{regexp.MustCompile(`\b(?:dev|label|title)-\d+\b`), "<name>"},
	{regexp.MustCompile(`SN-FAKE-\d+`), "<serial>"},
	{regexp.MustCompile(`(?i)(?:keyid:)?\bf4000000(?:-0000-4000-8000-\d{12}|\d+)\b|\b[0-9a-f]000000[0-9a-f-]{16,}\b`), "<id>"},
	{regexp.MustCompile(`(?i)(?:\b|enx)02[:-]?00[:-]?00(?:[:-]?[0-9a-f]{2}){3}\b`), "<mac>"},
	{regexp.MustCompile(`\b10\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`), "<ip>"},
	{regexp.MustCompile(`(?i)\b(?:fe80|fd00)::[0-9a-f:]*[0-9a-f]\b`), "<ip6>"},
}

var reDigits = regexp.MustCompile(`\d+`)

func normalize(s string) string {
	for _, p := range placeholders {
		s = p.re.ReplaceAllString(s, p.as)
	}
	// A long hexadecimal run is an identifier of some kind: kept as it is, so it
	// needs its own approval.
	parts := reLongHex.FindAllStringIndex(s, -1)
	if parts == nil {
		return reDigits.ReplaceAllString(s, "#")
	}
	var b strings.Builder
	last := 0
	for _, p := range parts {
		b.WriteString(reDigits.ReplaceAllString(s[last:p[0]], "#"))
		b.WriteString(s[p[0]:p[1]])
		last = p[1]
	}
	b.WriteString(reDigits.ReplaceAllString(s[last:], "#"))
	return b.String()
}

var (
	reLongHex = regexp.MustCompile(`(?i)\b[0-9a-f]{16,}\b`)
	rePlain   = regexp.MustCompile(`<(?:name|serial|id|mac|ip6?)>`)
)

// plain: nothing but placeholders, digits and punctuation.
func plain(s string) bool {
	return !strings.ContainsFunc(rePlain.ReplaceAllString(s, ""), unicode.IsLetter)
}
