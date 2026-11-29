// Package pdf is a minimal PDF writer (decisions 0037, 0039): pages of any
// size with text, lines and filled rectangles in the standard Type 1 fonts
// with WinAnsi encoding. Those fonts are never embedded; every PDF viewer has
// them (or metric-compatible ones). No dependency.
package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strings"
	"time"
)

// A4 in points.
const (
	A4W, A4H = 595.28, 841.89
)

// MM is one millimetre in points.
const MM = 72 / 25.4

// Font is one of the standard fonts, by its resource name.
type Font int

const (
	Regular Font = iota
	Bold
	Italic
	Mono
)

var fontNames = [...]string{"Helvetica", "Helvetica-Bold", "Helvetica-Oblique", "Courier"}

// Helvetica and Helvetica-Bold advance widths (1/1000 em) for 32..126, from
// the standard AFM files. Oblique uses Helvetica's; Courier is 600 throughout.
var helv = [95]int{278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556, 1015,
	667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611,
	278, 278, 278, 469, 556, 333,
	556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556, 556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500,
	334, 260, 334, 584}

var helvBold = [95]int{278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 333, 333, 584, 584, 584, 611, 975,
	722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833, 722, 778, 667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611,
	333, 278, 333, 584, 556, 333,
	556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889, 611, 611, 611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500,
	389, 280, 389, 584}

// high are widths for WinAnsi bytes above 126 that differ from 556.
var high = map[byte]int{0x85: 1000, 0x91: 222, 0x92: 222, 0x93: 333, 0x94: 333, 0x95: 350, 0x97: 1000, 0xA0: 278,
	0xB0: 400, 0xB7: 278, 0xD7: 584, 0x99: 1000, 0xA9: 737, 0xAE: 737}

// CharWidth is a WinAnsi byte's advance width in 1/1000 em.
func CharWidth(f Font, b byte) int {
	switch {
	case f == Mono:
		return 600
	case b >= 32 && b <= 126:
		if f == Bold {
			return helvBold[b-32]
		}
		return helv[b-32]
	}
	if w, ok := high[b]; ok {
		return w
	}
	return 556
}

// TextWidth of WinAnsi bytes in points at size.
func TextWidth(f Font, s string, size float64) float64 {
	n := 0
	for i := 0; i < len(s); i++ {
		n += CharWidth(f, s[i])
	}
	return float64(n) * size / 1000
}

// cp1252 maps the characters WinAnsi has above Latin-1's control range.
var cp1252 = map[rune]byte{'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87, 'ˆ': 0x88,
	'‰': 0x89, 'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95,
	'–': 0x96, '—': 0x97, '˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F}

// stand-ins for common characters WinAnsi lacks.
var standIn = map[rune]string{'→': "->", '←': "<-", '↔': "<->", '⇒': "=>", '≈': "~", '≥': ">=", '≤': "<=", '≠': "!=",
	'✓': "v", '✔': "v", '✗': "x", '✘': "x", '⚠': "!", '−': "-", '‐': "-", '‑': "-", ' ': " ", '\t': "    ",
	'▸': ">", '►': ">", 'ϟ': "", '​': ""}

// WinAnsi converts text to WinAnsi bytes; what it can't show becomes "?".
func WinAnsi(s string) string {
	var b strings.Builder
	for _, r := range s {
		if alt, ok := standIn[r]; ok { // ASCII only
			b.WriteString(alt)
			continue
		}
		switch {
		case r >= 32 && r <= 126:
			b.WriteByte(byte(r))
		case r >= 0xA0 && r <= 0xFF:
			b.WriteByte(byte(r))
		case cp1252[r] != 0:
			b.WriteByte(cp1252[r])
		case r < 32:
			// control characters are dropped
		default:
			b.WriteByte('?')
		}
	}
	return b.String()
}

// pdfString escapes WinAnsi bytes for a PDF literal string.
func pdfString(s string) string {
	var b strings.Builder
	b.WriteByte('(')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '(', ')', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(')')
	return b.String()
}

// Page is one page's size (points) and drawing operators.
type Page struct {
	W, H float64
	buf  bytes.Buffer
}

// Doc collects pages.
type Doc struct {
	Pages []*Page
}

// NewPage starts a page of w × h points.
func (d *Doc) NewPage(w, h float64) *Page {
	p := &Page{W: w, H: h}
	d.Pages = append(d.Pages, p)
	return p
}

// Last is the last page; nil when there is none.
func (d *Doc) Last() *Page {
	if len(d.Pages) == 0 {
		return nil
	}
	return d.Pages[len(d.Pages)-1]
}

// Text draws WinAnsi text with its baseline at (x, y) in a gray level (0 = black).
func (p *Page) Text(f Font, size, x, y, gray float64, s string) {
	if s == "" {
		return
	}
	fmt.Fprintf(&p.buf, "BT %.3g g /F%d %.4g Tf %.2f %.2f Td %s Tj ET\n", gray, int(f)+1, size, x, y, pdfString(s))
}

// Rect fills a rectangle; (x, y) is its lower-left corner.
func (p *Page) Rect(x, y, w, h, gray float64) {
	fmt.Fprintf(&p.buf, "%.3g g %.3f %.3f %.3f %.3f re f\n", gray, x, y, w, h)
}

// Line strokes a line.
func (p *Page) Line(x1, y1, x2, y2, width, gray float64) {
	fmt.Fprintf(&p.buf, "%.3g G %.2f w %.2f %.2f m %.2f %.2f l S\n", gray, width, x1, y1, x2, y2)
}

// Box strokes a rectangle's outline, dashed when dash > 0.
func (p *Page) Box(x, y, w, h, width, gray, dash float64) {
	if dash > 0 {
		fmt.Fprintf(&p.buf, "[%.2f %.2f] 0 d ", dash, dash)
	}
	fmt.Fprintf(&p.buf, "%.3g G %.2f w %.3f %.3f %.3f %.3f re S", gray, width, x, y, w, h)
	if dash > 0 {
		p.buf.WriteString(" [] 0 d")
	}
	p.buf.WriteByte('\n')
}

// Write assembles the PDF file. A document without pages gets one empty A4 page.
func (d *Doc) Write(title string, now time.Time) ([]byte, error) {
	if len(d.Pages) == 0 {
		d.NewPage(A4W, A4H)
	}
	var out bytes.Buffer
	offsets := []int{0} // object 0 is the free list head
	obj := func(body string) int {
		offsets = append(offsets, out.Len())
		n := len(offsets) - 1
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", n, body)
		return n
	}
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	nPages := len(d.Pages)
	// Objects: 1 catalog, 2 pages, 3..6 fonts, then a page + content per page, then info.
	firstPage := 3 + len(fontNames)
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	kids := make([]string, nPages)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", firstPage+2*i)
	}
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), nPages))
	var fonts []string
	for i, name := range fontNames {
		n := obj(fmt.Sprintf("<< /Type /Font /Subtype /Type1 /BaseFont /%s /Encoding /WinAnsiEncoding >>", name))
		fonts = append(fonts, fmt.Sprintf("/F%d %d 0 R", i+1, n))
	}
	res := "<< /Font << " + strings.Join(fonts, " ") + " >> >>"
	for i, p := range d.Pages {
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		if _, err := w.Write(p.buf.Bytes()); err != nil {
			return nil, err
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.2f %.2f] /Resources %s /Contents %d 0 R >>",
			p.W, p.H, res, firstPage+2*i+1))
		obj(fmt.Sprintf("<< /Length %d /Filter /FlateDecode >>\nstream\n%s\nendstream", z.Len(), z.Bytes()))
	}
	info := obj(fmt.Sprintf("<< /Title %s /Producer (Rackward) /CreationDate (D:%s) >>",
		pdfString(WinAnsi(title)), now.UTC().Format("20060102150405Z")))
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, o := range offsets[1:] {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), info, xref)
	return out.Bytes(), nil
}

// Decode turns WinAnsi bytes back into text: what a PDF shows for them.
func Decode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if r, ok := cp1252Rev[c]; ok {
			b.WriteRune(r)
			continue
		}
		b.WriteRune(rune(c)) // ASCII and Latin-1 are the same code points
	}
	return b.String()
}

var cp1252Rev = func() map[byte]rune {
	m := make(map[byte]rune, len(cp1252))
	for r, c := range cp1252 {
		m[c] = r
	}
	return m
}()
