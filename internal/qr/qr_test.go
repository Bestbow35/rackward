package qr

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// The Reed–Solomon example from the standard's worked "HELLO WORLD" 1-M symbol.
func TestReedSolomon(t *testing.T) {
	data := []byte{32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17}
	got := rsRemainder(data, rsDivisor(10))
	want := []byte{196, 35, 39, 119, 235, 215, 231, 226, 93, 23}
	if !bytes.Equal(got, want) {
		t.Errorf("ecc %v, want %v", got, want)
	}
}

func TestFormatAndVersionBits(t *testing.T) {
	if got := fmt.Sprintf("%015b", formatBits(0)); got != "101010000010010" {
		t.Errorf("format M/0 %s", got)
	}
	if got := fmt.Sprintf("%018b", versionBits(7)); got != "000111110010010100" {
		t.Errorf("version 7 %s", got)
	}
}

func TestCapacities(t *testing.T) {
	// Data codewords at level M, from the standard's table.
	want := []int{0, 16, 28, 44, 64, 86, 108, 124, 154, 182, 216}
	for v := 1; v <= maxVersion; v++ {
		if got := dataCodewords(v); got != want[v] {
			t.Errorf("v%d data codewords %d, want %d", v, got, want[v])
		}
	}
	if _, err := Encode(strings.Repeat("a", MaxBytes)); err != nil {
		t.Errorf("max: %v", err)
	}
	if _, err := Encode(strings.Repeat("a", MaxBytes+1)); !errors.Is(err, ErrTooLong) {
		t.Errorf("too long: %v", err)
	}
}

func TestSymbol(t *testing.T) {
	for _, tc := range []struct {
		text    string
		version int
	}{
		{"hi", 1},
		{"http://10.0.0.5:8080/d/manual%2Fsw-core-01", 3},
		{"https://rackward.example.lan/d/" + strings.Repeat("x", 90), 7},
	} {
		c, err := Encode(tc.text)
		if err != nil {
			t.Fatal(err)
		}
		if c.Version != tc.version || c.Size != 17+4*tc.version {
			t.Errorf("%q: version %d size %d, want %d", tc.text, c.Version, c.Size, tc.version)
		}
		// Finder patterns in three corners: dark ring, light ring, dark centre.
		for _, o := range [][2]int{{0, 0}, {c.Size - 7, 0}, {0, c.Size - 7}} {
			if !c.Dark(o[0], o[1]) || c.Dark(o[0]+1, o[1]+1) || !c.Dark(o[0]+3, o[1]+3) {
				t.Errorf("%q: finder at %v", tc.text, o)
			}
		}
		// Timing pattern alternates; the dark module is set.
		for i := 8; i < c.Size-8; i++ {
			if c.Dark(i, 6) != (i%2 == 0) || c.Dark(6, i) != (i%2 == 0) {
				t.Errorf("%q: timing at %d", tc.text, i)
			}
		}
		if !c.Dark(8, c.Size-8) {
			t.Errorf("%q: dark module", tc.text)
		}
		// The format bits read back give level M and the chosen mask.
		bits := 0
		for i := 14; i >= 9; i-- {
			bits = bits<<1 | b(c.Dark(14-i, 8))
		}
		bits = bits<<1 | b(c.Dark(7, 8))
		bits = bits<<1 | b(c.Dark(8, 8))
		bits = bits<<1 | b(c.Dark(8, 7))
		for i := 5; i >= 0; i-- {
			bits = bits<<1 | b(c.Dark(8, i))
		}
		if bits != formatBits(c.Mask) {
			t.Errorf("%q: format %015b, want %015b", tc.text, bits, formatBits(c.Mask))
		}
		if len(c.Rows()) != c.Size || len(c.Rows()[0]) != c.Size {
			t.Errorf("rows")
		}
	}
}

// Decoding the data back (unmask, read the zig-zag, de-interleave) gives the
// text: the placement and the stream agree.
func TestRoundTrip(t *testing.T) {
	for _, text := range []string{"a", "http://10.0.0.5:8080/d/manual%2Fsw-core-01", strings.Repeat("0123456789", 21)} {
		c, err := Encode(text)
		if err != nil {
			t.Fatal(err)
		}
		if got := decode(c); got != text {
			t.Errorf("round trip %q → %q", text, got)
		}
	}
}

func b(x bool) int {
	if x {
		return 1
	}
	return 0
}

// decode reads a symbol made by Encode (no error correction applied).
func decode(c *Code) string {
	d := newCode(c.Version)
	d.drawFunctions()
	var bits []bool
	n := c.Size
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := range n {
			for j := range 2 {
				x, y := right-j, vert
				if (right+1)&2 == 0 {
					y = n - 1 - vert
				}
				if d.fn[y][x] {
					continue
				}
				bits = append(bits, c.Dark(x, y) != maskBit(c.Mask, x, y))
			}
		}
	}
	raw := make([]byte, rawCodewords(c.Version))
	for i := range raw {
		for k := range 8 {
			if bits[i*8+k] {
				raw[i] |= 0x80 >> k
			}
		}
	}
	nb := numBlocks[c.Version]
	total := dataCodewords(c.Version)
	short, nLong := total/nb, total%nb
	blocks := make([][]byte, nb)
	k := 0
	for i := 0; i <= short; i++ {
		for j := range nb {
			size := short
			if j >= nb-nLong {
				size++
			}
			if i < size {
				blocks[j] = append(blocks[j], raw[k])
				k++
			}
		}
	}
	var data []byte
	for j, blk := range blocks {
		if !bytes.Equal(rsRemainder(blk, rsDivisor(eccPerBlock[c.Version])), eccOf(raw, total, nb, eccPerBlock[c.Version], j)) {
			return "bad ecc"
		}
		data = append(data, blk...)
	}
	var bb readBuf
	bb.data = data
	if bb.get(4) != 0b0100 {
		return "bad mode"
	}
	l := bb.get(countBits(c.Version))
	out := make([]byte, l)
	for i := range out {
		out[i] = byte(bb.get(8))
	}
	return string(out)
}

func eccOf(raw []byte, total, nb, ecc, j int) []byte {
	out := make([]byte, ecc)
	for i := range ecc {
		out[i] = raw[total+i*nb+j]
	}
	return out
}

type readBuf struct {
	data []byte
	n    int
}

func (r *readBuf) get(bits int) int {
	v := 0
	for range bits {
		v = v<<1 | int(r.data[r.n/8]>>(7-r.n%8)&1)
		r.n++
	}
	return v
}
