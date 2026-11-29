package swos

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// Value is one node of a SwitchOS ".b" document: a JSON-like syntax with
// unquoted keys, 0x-hex integers and '…' strings holding hex-encoded bytes.
// Parse + Encode round-trip byte-for-byte for documents the switch emits,
// which the fixture scrubber relies on.
type Value struct {
	Kind   ValueKind
	Fields []Field // KindObject, in document order
	Items  []Value // KindArray
	Int    uint64  // KindInt
	Digits int     // KindInt: hex digit count as written (0 = decimal)
	Str    []byte  // KindString: decoded bytes
}

// Field is one key of an object.
type Field struct {
	Key   string
	Value Value
}

// ValueKind is the node type.
type ValueKind int

// Node types.
const (
	KindObject ValueKind = iota
	KindArray
	KindInt
	KindString
)

// Get returns the field named key of an object.
func (v *Value) Get(key string) (*Value, bool) {
	if v == nil || v.Kind != KindObject {
		return nil, false
	}
	for i := range v.Fields {
		if v.Fields[i].Key == key {
			return &v.Fields[i].Value, true
		}
	}
	return nil, false
}

// Text is the string value as text (SwOS pads some strings with spaces/0xff).
func (v *Value) Text() string {
	if v == nil || v.Kind != KindString {
		return ""
	}
	return strings.TrimRight(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0xfffd {
			return -1
		}
		return r
	}, string(v.Str)), " ")
}

// MAC returns a 6-byte string value as aa:bb:cc:dd:ee:ff ("" otherwise).
func (v *Value) MAC() string {
	if v == nil || v.Kind != KindString || len(v.Str) != 6 {
		return ""
	}
	const digits = "0123456789abcdef"
	out := make([]byte, 0, 17)
	for i, x := range v.Str {
		if i > 0 {
			out = append(out, ':')
		}
		out = append(out, digits[x>>4], digits[x&0x0f])
	}
	return string(out)
}

// IPv4LE decodes an integer holding a little-endian IPv4 address.
func (v *Value) IPv4LE() string {
	if v == nil || v.Kind != KindInt || v.Int == 0 || v.Int > 0xffffffff {
		return ""
	}
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(v.Int)) //nolint:gosec // range checked above
	return fmt.Sprintf("%d.%d.%d.%d", b[0], b[1], b[2], b[3])
}

// Signed32 interprets an integer as a signed 32-bit value.
func (v *Value) Signed32() int64 { return int64(int32(uint32(v.Int))) } //nolint:gosec // intentional 32-bit reinterpretation

// ParseB parses a ".b" document.
func ParseB(data []byte) (Value, error) {
	p := &parser{s: data}
	p.ws()
	v, err := p.value()
	if err != nil {
		return Value{}, err
	}
	p.ws()
	if p.i != len(p.s) {
		return Value{}, p.errf("trailing data")
	}
	return v, nil
}

type parser struct {
	s []byte
	i int
}

func (p *parser) errf(format string, args ...any) error {
	return fmt.Errorf("offset %d: %s", p.i, fmt.Sprintf(format, args...))
}

func (p *parser) ws() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\n' || p.s[p.i] == '\r' || p.s[p.i] == '\t') {
		p.i++
	}
}

func (p *parser) value() (Value, error) {
	if p.i >= len(p.s) {
		return Value{}, p.errf("unexpected end")
	}
	switch c := p.s[p.i]; {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '\'':
		return p.str()
	case c >= '0' && c <= '9' || c == '-':
		return p.num()
	default:
		return Value{}, p.errf("unexpected %q", c)
	}
}

func (p *parser) object() (Value, error) {
	p.i++ // {
	v := Value{Kind: KindObject}
	for {
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == '}' {
			p.i++
			return v, nil
		}
		start := p.i
		for p.i < len(p.s) && p.s[p.i] != ':' {
			c := p.s[p.i]
			if c != '_' && c != '-' && c != '.' && c != '!' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
				return Value{}, p.errf("bad key character %q", c)
			}
			p.i++
		}
		if p.i >= len(p.s) || start == p.i {
			return Value{}, p.errf("missing key")
		}
		key := string(p.s[start:p.i])
		p.i++ // :
		p.ws()
		fv, err := p.value()
		if err != nil {
			return Value{}, fmt.Errorf("%s: %w", key, err)
		}
		v.Fields = append(v.Fields, Field{Key: key, Value: fv})
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == ',' {
			p.i++
			continue
		}
		if p.i < len(p.s) && p.s[p.i] == '}' {
			p.i++
			return v, nil
		}
		return Value{}, p.errf("expected , or }")
	}
}

func (p *parser) array() (Value, error) {
	p.i++ // [
	v := Value{Kind: KindArray, Items: []Value{}}
	for {
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == ']' {
			p.i++
			return v, nil
		}
		item, err := p.value()
		if err != nil {
			return Value{}, fmt.Errorf("[%d]: %w", len(v.Items), err)
		}
		v.Items = append(v.Items, item)
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == ',' {
			p.i++
			continue
		}
		if p.i < len(p.s) && p.s[p.i] == ']' {
			p.i++
			return v, nil
		}
		return Value{}, p.errf("expected , or ]")
	}
}

func (p *parser) str() (Value, error) {
	p.i++ // '
	start := p.i
	for p.i < len(p.s) && p.s[p.i] != '\'' {
		p.i++
	}
	if p.i >= len(p.s) {
		return Value{}, p.errf("unterminated string")
	}
	raw := string(p.s[start:p.i])
	p.i++
	b, err := hex.DecodeString(raw)
	if err != nil {
		return Value{}, p.errf("string is not hex-encoded: %v", err)
	}
	return Value{Kind: KindString, Str: b}, nil
}

func (p *parser) num() (Value, error) {
	start := p.i
	if p.i+1 < len(p.s) && p.s[p.i] == '0' && (p.s[p.i+1] == 'x' || p.s[p.i+1] == 'X') {
		p.i += 2
		ds := p.i
		for p.i < len(p.s) && isHex(p.s[p.i]) {
			p.i++
		}
		n, err := strconv.ParseUint(string(p.s[ds:p.i]), 16, 64)
		if err != nil {
			return Value{}, p.errf("bad hex %q", p.s[start:p.i])
		}
		return Value{Kind: KindInt, Int: n, Digits: p.i - ds}, nil
	}
	for p.i < len(p.s) && (p.s[p.i] >= '0' && p.s[p.i] <= '9' || p.s[p.i] == '-') {
		p.i++
	}
	n, err := strconv.ParseInt(string(p.s[start:p.i]), 10, 64)
	if err != nil {
		return Value{}, p.errf("bad number %q", p.s[start:p.i])
	}
	return Value{Kind: KindInt, Int: uint64(n)}, nil //nolint:gosec // decimals round-trip via int64 in Encode
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

// Encode writes v back in ".b" syntax.
func (v Value) Encode() []byte {
	var b strings.Builder
	v.encode(&b)
	return []byte(b.String())
}

func (v Value) encode(b *strings.Builder) {
	switch v.Kind {
	case KindObject:
		b.WriteByte('{')
		for i, f := range v.Fields {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(f.Key)
			b.WriteByte(':')
			f.Value.encode(b)
		}
		b.WriteByte('}')
	case KindArray:
		b.WriteByte('[')
		for i, it := range v.Items {
			if i > 0 {
				b.WriteByte(',')
			}
			it.encode(b)
		}
		b.WriteByte(']')
	case KindInt:
		if v.Digits == 0 {
			b.WriteString(strconv.FormatInt(int64(v.Int), 10)) //nolint:gosec // mirror of the parse above
			return
		}
		fmt.Fprintf(b, "0x%0*x", v.Digits, v.Int)
	case KindString:
		b.WriteByte('\'')
		b.WriteString(hex.EncodeToString(v.Str))
		b.WriteByte('\'')
	}
}
