package snmp

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The raw form of an SNMP read is one text file, walk.txt: one varbind per
// line, sorted by OID, "<oid> <type> <value>":
//
//	.1.3.6.1.2.1.1.5.0 s "sw-core-01"        octet string, printable (Go-quoted)
//	.1.3.6.1.2.1.2.2.1.6.1 x 020000000001    octet string, hex
//	.1.3.6.1.2.1.2.2.1.3.1 i 6               integer
//	.1.3.6.1.2.1.31.1.1.1.15.1 u 10000       counter / gauge / timeticks
//	.1.3.6.1.2.1.1.2.0 o .1.3.6.1.4.1.14988.2 object identifier
//	.1.3.6.1.2.1.4.20.1.1.10.0.0.2 a 10.0.0.2 IP address
//
// Text keeps fixtures readable and lets the scrubber rewrite identifiers by
// OID (values and table indices both carry MACs and IPs).

// Value is one varbind's value.
type Value struct {
	Type  byte // 's' / 'x' octets, 'i' int, 'u' unsigned, 'o' OID, 'a' IP address
	Bytes []byte
	Int   int64
	Uint  uint64
	Str   string // OID or IP
}

// Walk is every varbind read, by OID (leading dot, numeric).
type Walk map[string]Value

// Text is an octet string as text (trailing NULs trimmed); "" otherwise.
func (v Value) Text() string {
	if v.Type != 's' && v.Type != 'x' {
		return ""
	}
	return strings.TrimRight(string(v.Bytes), "\x00")
}

// Number is an integer value of any kind (ok false when it isn't one).
func (v Value) Number() (int64, bool) {
	switch v.Type {
	case 'i':
		return v.Int, true
	case 'u':
		if v.Uint > 1<<62 {
			return 0, false
		}
		return int64(v.Uint), true //nolint:gosec // bounded above
	}
	return 0, false
}

// Get returns the value at oid.
func (w Walk) Get(oid string) (Value, bool) {
	v, ok := w[oid]
	return v, ok
}

// Text returns the octet string at oid as text.
func (w Walk) Text(oid string) string { return w[oid].Text() }

// Column returns every row of a table column: index suffix (without the
// leading dot) → value.
func (w Walk) Column(col string) map[string]Value {
	out := map[string]Value{}
	p := col + "."
	for k, v := range w {
		if strings.HasPrefix(k, p) {
			out[k[len(p):]] = v
		}
	}
	return out
}

// Encode writes the walk in the walk.txt format.
func (w Walk) Encode() []byte {
	keys := make([]string, 0, len(w))
	for k := range w {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return oidLess(keys[i], keys[j]) })
	var b bytes.Buffer
	for _, k := range keys {
		v := w[k]
		b.WriteString(k)
		b.WriteByte(' ')
		switch v.Type {
		case 's', 'x':
			if printable(v.Bytes) {
				b.WriteString("s ")
				b.WriteString(strconv.Quote(string(v.Bytes)))
			} else {
				b.WriteString("x ")
				b.WriteString(hex.EncodeToString(v.Bytes))
			}
		case 'i':
			fmt.Fprintf(&b, "i %d", v.Int)
		case 'u':
			fmt.Fprintf(&b, "u %d", v.Uint)
		case 'o':
			b.WriteString("o " + v.Str)
		case 'a':
			b.WriteString("a " + v.Str)
		}
		b.WriteByte('\n')
	}
	return b.Bytes()
}

// printable: valid UTF-8 without control characters (a trailing NUL is fine).
func printable(b []byte) bool {
	b = bytes.TrimRight(b, "\x00")
	if !utf8.Valid(b) {
		return false
	}
	for _, r := range string(b) {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// ParseWalk reads the walk.txt format. Errors name the line.
func ParseWalk(data []byte) (Walk, error) {
	w := Walk{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	n := 0
	for sc.Scan() {
		n++
		line := sc.Text()
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		oid, rest, ok1 := strings.Cut(line, " ")
		typ, val, ok2 := strings.Cut(rest, " ")
		if !ok1 || !ok2 || !strings.HasPrefix(oid, ".") || len(typ) != 1 {
			return nil, fmt.Errorf("walk.txt line %d: want \"<oid> <type> <value>\"", n)
		}
		v := Value{Type: typ[0]}
		var err error
		switch v.Type {
		case 's':
			var s string
			s, err = strconv.Unquote(val)
			v.Bytes = []byte(s)
		case 'x':
			v.Bytes, err = hex.DecodeString(val)
		case 'i':
			v.Int, err = strconv.ParseInt(val, 10, 64)
		case 'u':
			v.Uint, err = strconv.ParseUint(val, 10, 64)
		case 'o', 'a':
			v.Str = val
		default:
			err = fmt.Errorf("unknown type %q", typ)
		}
		if err != nil {
			return nil, fmt.Errorf("walk.txt line %d: %w", n, err)
		}
		w[oid] = v
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("walk.txt: %w", err)
	}
	return w, nil
}

// oidLess orders OIDs numerically, arc by arc.
func oidLess(a, b string) bool {
	pa, pb := strings.Split(strings.TrimPrefix(a, "."), "."), strings.Split(strings.TrimPrefix(b, "."), ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		x, e1 := strconv.ParseUint(pa[i], 10, 64)
		y, e2 := strconv.ParseUint(pb[i], 10, 64)
		if e1 != nil || e2 != nil {
			return pa[i] < pb[i]
		}
		return x < y
	}
	return len(pa) < len(pb)
}

// arcs splits an index suffix into numbers (nil if any arc isn't one).
func arcs(idx string) []int {
	if idx == "" {
		return nil
	}
	parts := strings.Split(idx, ".")
	out := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	return out
}

// macFromArcs reads 6 index arcs as a MAC ("" if they aren't bytes).
func macFromArcs(a []int) string {
	if len(a) != 6 {
		return ""
	}
	b := make([]byte, 6)
	for i, x := range a {
		if x > 255 {
			return ""
		}
		b[i] = byte(x) //nolint:gosec // checked ≤ 255 above
	}
	return macBytes(b)
}

// macBytes formats 6 bytes as a lowercase colon MAC ("" otherwise).
func macBytes(b []byte) string {
	if len(b) != 6 {
		return ""
	}
	return fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", b[0], b[1], b[2], b[3], b[4], b[5])
}
