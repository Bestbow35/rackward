package drdoc

import (
	"time"

	"github.com/Bestbow35/rackward/internal/pdf"
)

// The PDF is written by internal/pdf (decision 0037): A4 pages of text, lines
// and filled rectangles in the standard fonts. These are drdoc's short names.

const (
	pageW, pageH = pdf.A4W, pdf.A4H
)

type font = pdf.Font

const (
	fRegular = pdf.Regular
	fBold    = pdf.Bold
	fItalic  = pdf.Italic
	fMono    = pdf.Mono
)

func charWidth(f font, b byte) int                                 { return pdf.CharWidth(f, b) }
func textWidth(f font, s string, size float64) float64             { return pdf.TextWidth(f, s, size) }
func winAnsi(s string) string                                      { return pdf.WinAnsi(s) }
func text(p *pdf.Page, f font, size, x, y, gray float64, s string) { p.Text(f, size, x, y, gray, s) }
func rect(p *pdf.Page, x, y, w, h, gray float64)                   { p.Rect(x, y, w, h, gray) }
func line(p *pdf.Page, x1, y1, x2, y2, width, gray float64)        { p.Line(x1, y1, x2, y2, width, gray) }

// canvas collects A4 pages.
type canvas struct {
	doc pdf.Doc
}

func (c *canvas) newPage() *pdf.Page { return c.doc.NewPage(pageW, pageH) }

func (c *canvas) page() *pdf.Page {
	if p := c.doc.Last(); p != nil {
		return p
	}
	return c.newPage()
}

func (c *canvas) write(title string, now time.Time) ([]byte, error) { return c.doc.Write(title, now) }
