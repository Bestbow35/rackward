package cups

import (
	"encoding/binary"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// attr is one attribute, or with an empty name one more value of the attribute
// before it.
func attr(tag byte, name, val string) []byte {
	b := binary.BigEndian.AppendUint16([]byte{tag}, uint16(len(name)))
	b = binary.BigEndian.AppendUint16(append(b, name...), uint16(len(val)))
	return append(b, val...)
}

func group(tag byte, attrs ...[]byte) []byte {
	return append([]byte{tag}, slices.Concat(attrs...)...)
}

func printer(attrs ...[]byte) []byte { return group(0x04, attrs...) }

func answer(status uint16, groups ...[]byte) []byte {
	b := binary.BigEndian.AppendUint16([]byte{1, 1}, status)
	b = append(b, 0, 0, 0, 1)
	b = append(b, group(0x01, attr(0x47, "attributes-charset", "utf-8"))...)
	return append(append(b, slices.Concat(groups...)...), 0x03)
}

func valid() []byte {
	return answer(0,
		printer(
			attr(0x42, "printer-name", "one"),
			attr(0x44, "printer-state-reasons", "toner-low-warning"),
			attr(0x44, "", "media-empty-error"),
			attr(0x21, "marker-levels", "\x00\x00\x00\x50"),
			attr(0x21, "", "\xff\xff\xff\xfd"),
			attr(0x23, "printer-state", "\x00\x00\x00\x03"),
			attr(0x34, "media-col", ""),
			attr(0x4a, "", "x-dimension"),
			attr(0x21, "", "\x00\x00\x52\x08"),
			attr(0x37, "", ""),
			attr(0x41, "printer-info", "after"),
			attr(0x34, "", ""), // one more value of printer-info: a collection
			attr(0x4a, "", "y-dimension"),
			attr(0x21, "", "\x00\x00\x74\x04"),
			attr(0x37, "", ""),
			attr(0x41, "printer-location", "desk"),
		),
		printer(attr(0x42, "printer-name", "two")),
	)
}

func TestRequest(t *testing.T) {
	want := []byte{1, 1, 0x40, 0x02, 0, 0, 0, 1, 0x01}
	want = append(want, attr(0x47, "attributes-charset", "utf-8")...)
	want = append(want, attr(0x48, "attributes-natural-language", "en")...)
	name := "requested-attributes"
	for _, v := range strings.Fields("printer-name printer-info printer-location printer-make-and-model printer-type printer-state printer-state-reasons device-uri marker-names marker-types marker-levels marker-low-levels") {
		want = append(want, attr(0x44, name, v)...)
		name = ""
	}
	want = append(want, 0x03)
	if !slices.Equal(getPrinters, want) {
		t.Errorf("getPrinters = %q\nwant %q", getPrinters, want)
	}
}

func TestDecode(t *testing.T) {
	got, err := decode(valid())
	if err != nil {
		t.Fatal(err)
	}
	want := []attrs{
		{
			"printer-name":          {{Str: "one"}},
			"printer-state-reasons": {{Str: "toner-low-warning"}, {Str: "media-empty-error"}},
			"marker-levels":         {{Int: 80}, {Int: -3}},
			"printer-state":         {{Int: 3}},
			"printer-info":          {{Str: "after"}},
			"printer-location":      {{Str: "desk"}},
		},
		{"printer-name": {{Str: "two"}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if got[0].str("printer-name") != "one" || got[0].str("device-uri") != "" {
		t.Errorf("str: %q, %q", got[0].str("printer-name"), got[0].str("device-uri"))
	}
}

func TestDecodeEmpty(t *testing.T) {
	got, err := decode(answer(0x0406))
	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestDecodeRefused(t *testing.T) {
	_, err := decode(answer(0x0403))
	if err == nil || !strings.Contains(err.Error(), "0x0403") {
		t.Errorf("err = %v", err)
	}
}

func TestDecodeCutOff(t *testing.T) {
	b := valid()
	for i := range b {
		if _, err := decode(b[:i]); err == nil {
			t.Errorf("the first %d of %d bytes: no error", i, len(b))
		}
	}
}

func TestDecodeLimits(t *testing.T) {
	printers := func(n int) []byte { return answer(0, slices.Repeat([][]byte{printer()}, n)...) }
	values := func(n int) []byte {
		more := slices.Repeat(attr(0x44, "", "x"), n-1)
		return answer(0, printer(attr(0x44, "marker-names", "x"), more))
	}
	for name, f := range map[string]func(int) []byte{"printers": printers, "values": values} {
		if _, err := decode(f(1000)); err != nil {
			t.Errorf("1000 %s: %v", name, err)
		}
		if _, err := decode(f(1001)); err == nil {
			t.Errorf("1001 %s: no error", name)
		}
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(valid())
	f.Add(answer(0x0406))
	f.Add(answer(0x0403))
	f.Add(answer(0, printer(attr(0x21, "n", "1"), attr(0x44, "", "x"), attr(0x37, "", ""))))
	f.Fuzz(func(_ *testing.T, b []byte) { _, _ = decode(b) })
}

// Only what is asked for is kept, whatever the server sends.
func TestDecodeUnknownNames(t *testing.T) {
	attrs := [][]byte{attr(0x42, "printer-name", "one")}
	for i := range 100_000 {
		attrs = append(attrs, attr(0x44, "x-"+strconv.Itoa(i), "y"), attr(0x44, "", "z"))
	}
	attrs = append(attrs, attr(0x42, "printer-info", "after"))
	got, err := decode(answer(0, printer(attrs...)))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got[0]) != 2 || len(got[0]["printer-name"]) != 1 || got[0].str("printer-info") != "after" {
		t.Errorf("%d attributes kept, want 2", len(got[0]))
	}
}
