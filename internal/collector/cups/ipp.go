// Package cups reads the printers of a CUPS server over IPP (RFC 8010).
package cups

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
)

// wanted are the attributes asked for, and the only ones kept.
var wanted = []string{"printer-name", "printer-info", "printer-location", "printer-make-and-model",
	"printer-type", "printer-state", "printer-state-reasons", "device-uri",
	"marker-names", "marker-types", "marker-levels", "marker-low-levels"}

// getPrinters is the only request ever sent: CUPS-Get-Printers (0x4002), a
// constant so that the guard can compare it byte for byte.
var getPrinters = func() []byte {
	b := []byte{1, 1, 0x40, 0x02, 0, 0, 0, 1, tagOperation}
	add := func(tag byte, name, val string) {
		b = binary.BigEndian.AppendUint16(append(b, tag), uint16(len(name)))
		b = binary.BigEndian.AppendUint16(append(b, name...), uint16(len(val)))
		b = append(b, val...)
	}
	add(0x47, "attributes-charset", "utf-8")
	add(0x48, "attributes-natural-language", "en")
	name := "requested-attributes"
	for _, v := range wanted {
		add(0x44, name, v)
		name = "" // no name: one more value of the same attribute
	}
	return append(b, tagEnd)
}()

// Tags below 0x10 start a group, those below 0x20 say that there is no value
// ("unknown", "no-value"), the others have one.
const (
	tagOperation       = 0x01
	tagEnd             = 0x03
	tagPrinter         = 0x04
	tagInteger         = 0x21
	tagEnum            = 0x23
	tagBeginCollection = 0x34
	tagEndCollection   = 0x37
)

// maxItems is far more printers, or values of one attribute, than a server has.
const maxItems = 1000

// attrs are the attributes of one printer.
type attrs map[string][]value

type value struct {
	Str string
	Int int // for integer and enum tags

	None bool // no value, but it has its place in the list
}

// str is the first value, "" if the attribute is absent.
func (a attrs) str(name string) string {
	if v := a[name]; len(v) > 0 {
		return v[0].Str
	}
	return ""
}

var errCutOff = errors.New("the IPP answer is cut off")

// decode reads an answer: one entry for each printer group.
func decode(b []byte) ([]attrs, error) {
	if len(b) < 8 {
		return nil, errCutOff
	}
	switch status := binary.BigEndian.Uint16(b[2:]); {
	case status == 0x0406: // not-found: the server has no printers
		return nil, nil
	case status > 0x00ff:
		return nil, fmt.Errorf("IPP status 0x%04x", status)
	}
	b = b[8:]

	// field reads a 2-byte length and that many bytes.
	field := func() (string, bool) {
		if len(b) < 2 {
			return "", false
		}
		n := 2 + int(binary.BigEndian.Uint16(b))
		if len(b) < n {
			return "", false
		}
		s := string(b[2:n])
		b = b[n:]
		return s, true
	}

	var out []attrs
	var cur attrs   // nil outside a printer group
	var name string // the attribute a value without a name belongs to
	depth := 0      // inside a collection, whose members are left out
	for len(b) > 0 {
		tag := b[0]
		b = b[1:]
		if tag < 0x10 {
			if tag == tagEnd {
				return out, nil
			}
			cur, name, depth = nil, "", 0
			if tag == tagPrinter {
				if len(out) == maxItems {
					return nil, fmt.Errorf("more than %d printers", maxItems)
				}
				cur = attrs{}
				out = append(out, cur)
			}
			continue
		}
		n, ok1 := field()
		v, ok2 := field()
		if !ok1 || !ok2 {
			return nil, errCutOff
		}
		switch {
		case tag == tagBeginCollection:
			if depth == 0 && n != "" {
				name = ""
			}
			depth++
			continue
		case tag == tagEndCollection:
			depth = max(depth-1, 0)
			continue
		case depth > 0:
			continue
		}
		if n != "" {
			name = n
		}
		if cur == nil || !slices.Contains(wanted, name) {
			continue
		}
		if len(cur[name]) == maxItems {
			return nil, fmt.Errorf("more than %d values of %q", maxItems, name)
		}
		val := value{Str: v}
		if tag < 0x20 {
			val = value{None: true}
		}
		if tag == tagInteger || tag == tagEnum {
			if len(v) != 4 {
				return nil, fmt.Errorf("%q: a number of %d bytes", name, len(v))
			}
			val = value{Int: int(int32(binary.BigEndian.Uint32([]byte(v))))} //nolint:gosec // an IPP integer is signed
		}
		cur[name] = append(cur[name], val)
	}
	return nil, errCutOff
}
