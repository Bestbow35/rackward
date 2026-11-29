// Package qr encodes text as a QR code (ISO/IEC 18004), for the labels'
// links to device pages (M24, decision 0039). Byte mode only, error
// correction level M (15 % of the symbol can be damaged), versions 1–10
// (up to 213 bytes: enough for any device link). The mask is chosen by the
// standard's penalty rules. No dependency.
package qr

import "fmt"

// MaxBytes is the longest text Encode takes (version 10-M, byte mode).
const MaxBytes = 213

// ErrTooLong: the text doesn't fit a version 10 symbol.
var ErrTooLong = fmt.Errorf("qr: text longer than %d bytes", MaxBytes)

// Code is a QR symbol: Size × Size modules, true = dark. Draw it with a
// quiet zone of 4 light modules around it.
type Code struct {
	Version int
	Size    int
	Mask    int
	modules [][]bool
	fn      [][]bool // function patterns (finders, timing, format…): not data
}

// Dark reports whether the module at column x, row y is dark.
func (c *Code) Dark(x, y int) bool {
	if x < 0 || y < 0 || x >= c.Size || y >= c.Size {
		return false
	}
	return c.modules[y][x]
}

// Rows are the symbol's rows as "1" (dark) and "0" (light).
func (c *Code) Rows() []string {
	out := make([]string, c.Size)
	for y := range c.Size {
		b := make([]byte, c.Size)
		for x := range c.Size {
			b[x] = '0'
			if c.modules[y][x] {
				b[x] = '1'
			}
		}
		out[y] = string(b)
	}
	return out
}

// Level M per version 1–10: error-correction codewords per block, blocks.
var (
	eccPerBlock = [11]int{0, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26}
	numBlocks   = [11]int{0, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5}
	// Alignment pattern centres per version (both axes).
	alignment = [11][]int{nil, nil, {6, 18}, {6, 22}, {6, 26}, {6, 30}, {6, 34}, {6, 22, 38}, {6, 24, 42}, {6, 26, 46}, {6, 28, 50}}
)

const (
	maxVersion = 10
	eclM       = 0 // level M's two format bits
)

// rawCodewords is how many 8-bit codewords a version holds (data + ECC).
func rawCodewords(v int) int {
	bits := (16*v+128)*v + 64
	if v >= 2 {
		n := v/7 + 2
		bits -= (25*n-10)*n - 55
		if v >= 7 {
			bits -= 36
		}
	}
	return bits / 8
}

func dataCodewords(v int) int { return rawCodewords(v) - eccPerBlock[v]*numBlocks[v] }

// countBits is the length of byte mode's character count.
func countBits(v int) int {
	if v <= 9 {
		return 8
	}
	return 16
}

// Encode makes the smallest symbol (version 1–10, level M) that holds text.
func Encode(text string) (*Code, error) {
	data := []byte(text)
	v := 1
	for ; v <= maxVersion; v++ {
		if 4+countBits(v)+8*len(data) <= 8*dataCodewords(v) {
			break
		}
	}
	if v > maxVersion {
		return nil, ErrTooLong
	}
	cw := codewords(data, v)
	c := newCode(v)
	c.drawFunctions()
	c.drawCodewords(addECC(cw, v))
	best, bestPenalty := 0, -1
	for m := range 8 {
		c.applyMask(m)
		c.drawFormat(m)
		if p := c.penalty(); bestPenalty < 0 || p < bestPenalty {
			best, bestPenalty = m, p
		}
		c.applyMask(m) // XOR again: undo
	}
	c.applyMask(best)
	c.drawFormat(best)
	c.Mask = best
	return c, nil
}

// codewords is the data bit stream (mode, count, bytes, terminator, padding).
func codewords(data []byte, v int) []byte {
	var bb bitBuf
	bb.put(0b0100, 4) // byte mode
	bb.put(len(data), countBits(v))
	for _, b := range data {
		bb.put(int(b), 8)
	}
	capacity := 8 * dataCodewords(v)
	bb.put(0, min(4, capacity-bb.n))
	bb.put(0, (8-bb.n%8)%8)
	for pad := 0xEC; bb.n < capacity; pad ^= 0xEC ^ 0x11 {
		bb.put(pad, 8)
	}
	return bb.bytes
}

type bitBuf struct {
	bytes []byte
	n     int
}

func (b *bitBuf) put(v, bits int) {
	for i := bits - 1; i >= 0; i-- {
		if b.n%8 == 0 {
			b.bytes = append(b.bytes, 0)
		}
		if v>>i&1 == 1 {
			b.bytes[b.n/8] |= 0x80 >> (b.n % 8)
		}
		b.n++
	}
}

// addECC splits the data into blocks, adds each block's Reed–Solomon
// codewords and interleaves them.
func addECC(data []byte, v int) []byte {
	nb, ecc := numBlocks[v], eccPerBlock[v]
	total := dataCodewords(v)
	short := total / nb
	nLong := total % nb // the last nLong blocks hold one more data codeword
	div := rsDivisor(ecc)
	blocks := make([][]byte, nb)
	eccs := make([][]byte, nb)
	k := 0
	for i := range nb {
		n := short
		if i >= nb-nLong {
			n++
		}
		blocks[i] = data[k : k+n]
		k += n
		eccs[i] = rsRemainder(blocks[i], div)
	}
	out := make([]byte, 0, rawCodewords(v))
	for i := 0; i <= short; i++ {
		for _, b := range blocks {
			if i < len(b) {
				out = append(out, b[i])
			}
		}
	}
	for i := range ecc {
		for _, e := range eccs {
			out = append(out, e[i])
		}
	}
	return out
}

// gfMul multiplies in GF(2⁸) modulo x⁸ + x⁴ + x³ + x² + 1.
func gfMul(x, y byte) byte {
	var z int
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ ((z >> 7) * 0x11D)
		z ^= int(y>>i&1) * int(x)
	}
	return byte(z)
}

// rsDivisor is the generator polynomial of the given degree, highest
// coefficient first, without the leading 1.
func rsDivisor(degree int) []byte {
	out := make([]byte, degree)
	out[degree-1] = 1
	root := byte(1)
	for range degree {
		for j := range out {
			out[j] = gfMul(out[j], root)
			if j+1 < len(out) {
				out[j] ^= out[j+1]
			}
		}
		root = gfMul(root, 0x02)
	}
	return out
}

func rsRemainder(data, div []byte) []byte {
	out := make([]byte, len(div))
	for _, b := range data {
		factor := b ^ out[0]
		copy(out, out[1:])
		out[len(out)-1] = 0
		for i, c := range div {
			out[i] ^= gfMul(c, factor)
		}
	}
	return out
}

// --- the matrix ---

type builder = Code

func newCode(v int) *Code {
	size := 17 + 4*v
	c := &Code{Version: v, Size: size, modules: make([][]bool, size)}
	for y := range c.modules {
		c.modules[y] = make([]bool, size)
	}
	c.fn = make([][]bool, size)
	for y := range c.fn {
		c.fn[y] = make([]bool, size)
	}
	return c
}

func (c *builder) set(x, y int, dark bool) {
	c.modules[y][x] = dark
	c.fn[y][x] = true
}

func (c *builder) drawFunctions() {
	n := c.Size
	for i := range n { // timing patterns
		c.set(6, i, i%2 == 0)
		c.set(i, 6, i%2 == 0)
	}
	c.finder(3, 3)
	c.finder(n-4, 3)
	c.finder(3, n-4)
	al := alignment[c.Version]
	last := len(al) - 1
	for i, x := range al {
		for j, y := range al {
			if (i == 0 && j == 0) || (i == 0 && j == last) || (i == last && j == 0) {
				continue // under a finder pattern
			}
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					c.set(x+dx, y+dy, max(abs(dx), abs(dy)) != 1)
				}
			}
		}
	}
	c.drawFormat(0) // reserves the format areas (and the dark module)
	c.drawVersion()
}

func (c *builder) finder(cx, cy int) {
	for dy := -4; dy <= 4; dy++ {
		for dx := -4; dx <= 4; dx++ {
			x, y := cx+dx, cy+dy
			if x < 0 || y < 0 || x >= c.Size || y >= c.Size {
				continue
			}
			d := max(abs(dx), abs(dy))
			c.set(x, y, d != 2 && d != 4)
		}
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// formatBits are the 15 format bits for level M and a mask.
func formatBits(mask int) int {
	data := eclM<<3 | mask
	rem := data
	for range 10 {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	return (data<<10 | rem) ^ 0x5412
}

func (c *builder) drawFormat(mask int) {
	bits := formatBits(mask)
	bit := func(i int) bool { return bits>>i&1 == 1 }
	n := c.Size
	for i := 0; i <= 5; i++ {
		c.set(8, i, bit(i))
	}
	c.set(8, 7, bit(6))
	c.set(8, 8, bit(7))
	c.set(7, 8, bit(8))
	for i := 9; i < 15; i++ {
		c.set(14-i, 8, bit(i))
	}
	for i := range 8 {
		c.set(n-1-i, 8, bit(i))
	}
	for i := 8; i < 15; i++ {
		c.set(8, n-15+i, bit(i))
	}
	c.set(8, n-8, true) // the dark module
}

// versionBits are the 18 version bits (versions 7 and up).
func versionBits(v int) int {
	rem := v
	for range 12 {
		rem = (rem << 1) ^ ((rem >> 11) * 0x1F25)
	}
	return v<<12 | rem
}

func (c *builder) drawVersion() {
	if c.Version < 7 {
		return
	}
	bits := versionBits(c.Version)
	for i := range 18 {
		dark := bits>>i&1 == 1
		a, b := c.Size-11+i%3, i/3
		c.set(a, b, dark)
		c.set(b, a, dark)
	}
}

// drawCodewords places the bits in the zig-zag order, two columns at a time
// from the bottom right, skipping the vertical timing pattern.
func (c *builder) drawCodewords(data []byte) {
	i, n := 0, c.Size
	for right := n - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := range n {
			for j := range 2 {
				x := right - j
				y := vert
				if (right+1)&2 == 0 { // upward
					y = n - 1 - vert
				}
				if c.fn[y][x] || i >= len(data)*8 {
					continue
				}
				c.modules[y][x] = data[i>>3]>>(7-i&7)&1 == 1
				i++
			}
		}
	}
}

func maskBit(m, x, y int) bool {
	switch m {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (x/3+y/2)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	default:
		return ((x+y)%2+x*y%3)%2 == 0
	}
}

func (c *builder) applyMask(m int) {
	for y := range c.Size {
		for x := range c.Size {
			if !c.fn[y][x] && maskBit(m, x, y) {
				c.modules[y][x] = !c.modules[y][x]
			}
		}
	}
}

// penalty scores a masked symbol by the standard's four rules (lower is
// better): runs of 5+ alike, 2×2 blocks, finder-like patterns, imbalance.
func (c *builder) penalty() int {
	n, p := c.Size, 0
	line := func(get func(i int) bool) {
		run, prev := 0, false
		for i := range n {
			d := get(i)
			if i > 0 && d == prev {
				run++
			} else {
				if run >= 5 {
					p += run - 2
				}
				run = 1
			}
			prev = d
		}
		if run >= 5 {
			p += run - 2
		}
		// 1:1:3:1:1 dark-light pattern with 4 light modules on one side.
		pat := []bool{true, false, true, true, true, false, true}
		for i := 0; i+7 <= n; i++ {
			ok := true
			for k, want := range pat {
				if get(i+k) != want {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			lightBefore, lightAfter := true, true
			for k := 1; k <= 4; k++ {
				if i-k >= 0 && get(i-k) {
					lightBefore = false
				}
				if i+6+k < n && get(i+6+k) {
					lightAfter = false
				}
			}
			if lightBefore || lightAfter {
				p += 40
			}
		}
	}
	for y := range n {
		line(func(i int) bool { return c.modules[y][i] })
	}
	for x := range n {
		line(func(i int) bool { return c.modules[i][x] })
	}
	dark := 0
	for y := range n {
		for x := range n {
			if c.modules[y][x] {
				dark++
			}
			if x+1 < n && y+1 < n {
				d := c.modules[y][x]
				if c.modules[y][x+1] == d && c.modules[y+1][x] == d && c.modules[y+1][x+1] == d {
					p += 3
				}
			}
		}
	}
	total := n * n
	k := (abs(dark*20-total*10) + total - 1) / total
	p += max(0, k-1) * 10
	return p
}
