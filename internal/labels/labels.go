// Package labels lays out printable labels (M24, decision 0039): a device's
// (name, model, address, a QR code to its page), a cable's (one per end: this
// end, the far end, a short tag both ends share) and a port's (the port and
// what's plugged in). One layout, in millimetres, is drawn twice: as a PDF
// here (one page per label for a label printer, or tiled on A4 / Letter) and
// as SVG by the web UI's preview. Pure: no I/O.
package labels

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/pdf"
	"github.com/Bestbow35/rackward/internal/qr"
)

// Size is a label stock. W is the long side, H the short one (millimetres).
// A tape (Brother P-touch, Dymo D1, a continuous roll) has H fixed and its
// length fitted to the text, between W and MaxTape.
type Size struct {
	ID    string  `json:"id"`
	Brand string  `json:"brand"`
	Name  string  `json:"name"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Tape  bool    `json:"tape,omitempty"`
}

// MaxTape is the longest tape label.
const MaxTape = 120.0

// Sizes are the stocks offered: the common Brother and Dymo ones.
var Sizes = []Size{
	{ID: "tze-12", Brand: "Brother P-touch", Name: "TZe tape 12 mm", W: 30, H: 12, Tape: true},
	{ID: "tze-18", Brand: "Brother P-touch", Name: "TZe tape 18 mm", W: 40, H: 18, Tape: true},
	{ID: "tze-24", Brand: "Brother P-touch", Name: "TZe tape 24 mm", W: 50, H: 24, Tape: true},
	{ID: "dk-11204", Brand: "Brother QL", Name: "DK-11204 multi-purpose 17 × 54 mm", W: 54, H: 17},
	{ID: "dk-11209", Brand: "Brother QL", Name: "DK-11209 small address 29 × 62 mm", W: 62, H: 29},
	{ID: "dk-11201", Brand: "Brother QL", Name: "DK-11201 address 29 × 90 mm", W: 90, H: 29},
	{ID: "dk-22205", Brand: "Brother QL", Name: "DK-22205 continuous 62 mm", W: 62, H: 62, Tape: true},
	{ID: "dymo-d1-12", Brand: "Dymo LabelManager", Name: "D1 tape 12 mm", W: 30, H: 12, Tape: true},
	{ID: "dymo-d1-19", Brand: "Dymo LabelManager", Name: "D1 tape 19 mm", W: 40, H: 19, Tape: true},
	{ID: "dymo-11355", Brand: "Dymo LabelWriter", Name: "11355 multi-purpose 19 × 51 mm", W: 51, H: 19},
	{ID: "dymo-30336", Brand: "Dymo LabelWriter", Name: "30336 multi-purpose 25 × 54 mm", W: 54, H: 25},
	{ID: "dymo-99010", Brand: "Dymo LabelWriter", Name: "99010 address 28 × 89 mm", W: 89, H: 28},
	{ID: "dymo-11354", Brand: "Dymo LabelWriter", Name: "11354 multi-purpose 32 × 57 mm", W: 57, H: 32},
	{ID: "dymo-99012", Brand: "Dymo LabelWriter", Name: "99012 large address 36 × 89 mm", W: 89, H: 36},
}

// SizeByID finds a stock.
func SizeByID(id string) (Size, bool) {
	for _, s := range Sizes {
		if s.ID == id {
			return s, true
		}
	}
	return Size{}, false
}

// Custom is a size typed in (millimetres, 8–200 each way).
func Custom(w, h float64) (Size, error) {
	if w < h {
		w, h = h, w
	}
	if h < 8 || w > 200 || math.IsNaN(w) || math.IsNaN(h) {
		return Size{}, errors.New("labels: a custom size is 8 to 200 mm each way")
	}
	return Size{ID: "custom", Brand: "Custom", Name: fmt.Sprintf("%g × %g mm", h, w), W: w, H: h}, nil
}

// Sheets the labels can be tiled on. "" = one page per label (label printers).
var Sheets = map[string][2]float64{"a4": {210, 297}, "letter": {215.9, 279.4}}

// Device is a device label's content.
type Device struct {
	ID       string
	Name     string
	Model    string // "UniFi USW-Pro-24", "" = not known
	Address  string // management IP
	Location string // rack · position, or the asset's location
}

// End is one end of a cable.
type End struct {
	DeviceID string
	Device   string // its name
	Iface    string // the interface, for the port link ("" = none)
	Port     string // the port's label ("Port 7", "eno1")
}

func (e End) text() string {
	if e.Port == "" {
		return e.Device
	}
	return e.Device + " · " + e.Port
}

// Cable is a cable's content: two labels, one per end.
type Cable struct {
	ID    string
	Tag   string // short, shared by both ends ("a3f9")
	A, B  End
	Speed string // "10G", "" = not known
}

// Port is a port label's content.
type Port struct {
	End
	Peer string // what's plugged in ("pve-01 · eno1"), "" = nothing known
}

// QR modes.
const (
	QRDevices = "devices" // on device labels only (the default)
	QRAll     = "all"     // every label: cables and ports link to their port
	QRNone    = "none"
)

// Request is what to lay out.
type Request struct {
	Size    Size
	QR      string // QRDevices | QRAll | QRNone
	Base    string // the web UI's address for the QR links ("https://rackward.lan")
	Devices []Device
	Cables  []Cable
	Ports   []Port
}

// MaxLabels is the most labels one request lays out.
const MaxLabels = 500

// Label is one laid-out label; every length is in millimetres from its top-left.
type Label struct {
	Kind    string  `json:"kind"` // device | cable | port
	Ref     string  `json:"ref"`  // what it's for
	W       float64 `json:"w"`
	H       float64 `json:"h"`
	QR      *QRBox  `json:"qr,omitempty"`
	Lines   []Line  `json:"lines"`
	Warning string  `json:"warning,omitempty"`
}

// QRBox places a QR symbol (its rows of modules, "1" = dark) with the link it
// holds. Size includes a 2-module quiet zone on each side.
type QRBox struct {
	X      float64  `json:"x"`
	Y      float64  `json:"y"`
	Size   float64  `json:"size"`
	Module float64  `json:"module"`
	Rows   []string `json:"rows"`
	Link   string   `json:"link"`
}

// Line is one line of text: its baseline at Y, Size the font size (em, mm),
// Width the text's width in Helvetica at that size, Text what's printed.
type Line struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Size  float64 `json:"size"`
	Bold  bool    `json:"bold,omitempty"`
	Text  string  `json:"text"`
	Width float64 `json:"width"`
}

// Layout geometry (mm).
const (
	margin     = 1.5
	gap        = 1.5  // between the QR and the text
	quiet      = 2    // quiet-zone modules around the QR (plus the margin)
	minFont    = 1.6  // ≈ 4.5 pt: the smallest text printed
	minLine    = 2.0  // ≈ 5.7 pt: lines are dropped rather than stacked smaller
	maxTitle   = 5.0  // ≈ 14 pt
	leading    = 1.18 // line height / font size
	titleScale = 1.3  // the first line is this much larger
	minModule  = 0.33 // smaller QR modules are hard to scan
)

// DeviceLink is the short link a device's QR code holds; port adds ?p=.
func DeviceLink(base, id, iface string) string {
	u := strings.TrimRight(base, "/") + "/d/" + url.PathEscape(id)
	if iface != "" {
		u += "?p=" + url.QueryEscape(iface)
	}
	return u
}

// Build lays out every label of the request: devices, then each cable's two
// ends, then ports.
func Build(r Request) ([]Label, error) {
	n := len(r.Devices) + 2*len(r.Cables) + len(r.Ports)
	if n > MaxLabels {
		return nil, fmt.Errorf("labels: %d labels at once is too many (at most %d)", n, MaxLabels)
	}
	if r.Size.H < 8 || r.Size.W < r.Size.H {
		return nil, errors.New("labels: no label size")
	}
	out := make([]Label, 0, n)
	link := func(id, iface string, device bool) string {
		if r.Base == "" || id == "" || r.QR == QRNone || (r.QR != QRAll && !device) {
			return ""
		}
		return DeviceLink(r.Base, id, iface)
	}
	for _, d := range r.Devices {
		lines := []string{d.Name, d.Model, d.Address, d.Location}
		out = append(out, layout(r.Size, "device", d.ID, link(d.ID, "", true), lines))
	}
	for _, c := range r.Cables {
		for i, e := range []End{c.A, c.B} {
			far := c.B
			if i == 1 {
				far = c.A
			}
			tag := ""
			if c.Tag != "" {
				tag = "#" + c.Tag
			}
			extra := strings.Join(nonEmpty(tag, c.Speed), " · ")
			lines := []string{e.text(), "to " + far.text(), extra}
			out = append(out, layout(r.Size, "cable", c.ID+"#"+string(rune('a'+i)), link(e.DeviceID, e.Iface, false), lines))
		}
	}
	for _, p := range r.Ports {
		peer := "to " + p.Peer
		if p.Peer == "" {
			peer = ""
		}
		lines := []string{p.Port, peer, p.Device}
		out = append(out, layout(r.Size, "port", p.DeviceID+"|"+p.Iface, link(p.DeviceID, p.Iface, false), lines))
	}
	return out, nil
}

func nonEmpty(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

// layout fits a QR code (left, square) and the lines (right) on one label:
// the first line bold and larger, every line shrunk to fit its width, the
// last lines dropped when the label is too small for them.
func layout(sz Size, kind, ref, link string, texts []string) Label {
	l := Label{Kind: kind, Ref: ref, W: sz.W, H: sz.H, Lines: []Line{}}
	var lines []string
	for _, t := range texts {
		if t = strings.TrimSpace(t); t != "" {
			lines = append(lines, pdf.WinAnsi(t))
		}
	}
	ah := sz.H - 2*margin
	x0 := margin
	if link != "" {
		c, err := qr.Encode(link)
		if err != nil {
			l.Warning = "the link is too long for a QR code"
		} else {
			side := ah
			if !sz.Tape {
				side = min(ah, sz.W*0.45)
			}
			mod := side / float64(c.Size+2*quiet)
			l.QR = &QRBox{X: margin, Y: margin + (ah-side)/2, Size: side, Module: mod, Rows: c.Rows(), Link: link}
			x0 = margin + side + gap
			if mod < minModule {
				l.Warning = fmt.Sprintf("the QR code's dots are %.2f mm: it may not scan; pick a larger label", mod)
			}
		}
	}
	// The largest base size at which the lines stack in the height; drop
	// lines from the end while that is below the minimum.
	for len(lines) > 0 {
		base := ah / (leading * (titleScale + float64(len(lines)-1)))
		if base >= minLine || len(lines) == 1 {
			break
		}
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return l
	}
	base := min(ah/(leading*(titleScale+float64(len(lines)-1))), maxTitle/titleScale)
	sizes := make([]float64, len(lines))
	for i := range lines {
		sizes[i] = base
		if i == 0 {
			sizes[i] = base * titleScale
		}
	}
	// A tape grows to fit its longest line at full size; a fixed label (and a
	// tape at its longest) shrinks or cuts lines instead.
	if sz.Tape {
		need := 0.0
		for i, t := range lines {
			need = max(need, width(t, i == 0, sizes[i]))
		}
		l.W = min(max(sz.W, x0+need+margin), MaxTape)
		l.W = math.Ceil(l.W)
	}
	tw := l.W - x0 - margin
	total := 0.0
	for i, t := range lines {
		bold := i == 0
		s := sizes[i]
		if w := width(t, bold, s); w > tw {
			s = max(minFont, s*tw/w)
			if width(t, bold, s) > tw {
				t = cut(t, bold, s, tw)
			}
		}
		sizes[i], lines[i] = s, t
		total += s * leading
	}
	top := margin + (ah-total)/2
	for i, t := range lines {
		s, bold := sizes[i], i == 0
		// Helvetica's caps sit about 0.72 em above the baseline: centre them in the line.
		base := top + s*((leading-1)/2+0.8)
		l.Lines = append(l.Lines, Line{X: round(x0), Y: round(base), Size: round(s), Bold: bold,
			Text: pdf.Decode(t), Width: round(width(t, bold, s))})
		top += s * leading
	}
	return l
}

func font(bold bool) pdf.Font {
	if bold {
		return pdf.Bold
	}
	return pdf.Regular
}

// width of WinAnsi text at a font size, in mm.
func width(t string, bold bool, size float64) float64 { return pdf.TextWidth(font(bold), t, size) }

// cut shortens WinAnsi text to fit w with an ellipsis.
func cut(t string, bold bool, size, w float64) string {
	const ell = "\x85" // … in WinAnsi
	for len(t) > 0 && width(t+ell, bold, size) > w {
		t = t[:len(t)-1]
	}
	return strings.TrimRight(t, " ·") + ell
}

func round(x float64) float64 { return math.Round(x*100) / 100 }

// PDF draws the labels: one page per label at its size (sheet ""), or tiled
// on an A4 / Letter sheet with dashed cut lines.
func PDF(ls []Label, sheet string, now time.Time) ([]byte, error) {
	var d pdf.Doc
	if sheet == "" {
		for _, l := range ls {
			p := d.NewPage(l.W*pdf.MM, l.H*pdf.MM)
			draw(p, l, 0, 0, false)
		}
		return d.Write("Labels", now)
	}
	sh, ok := Sheets[sheet]
	if !ok {
		return nil, fmt.Errorf("labels: unknown sheet %q", sheet)
	}
	const edge, space = 8.0, 2.0
	var p *pdf.Page
	x, y, row := edge, edge, 0.0
	for _, l := range ls {
		if l.W > sh[0]-2*edge || l.H > sh[1]-2*edge {
			return nil, errors.New("labels: a label is larger than the sheet")
		}
		if x+l.W > sh[0]-edge {
			x, y, row = edge, y+row+space, 0
		}
		if p == nil || y+l.H > sh[1]-edge {
			p = d.NewPage(sh[0]*pdf.MM, sh[1]*pdf.MM)
			x, y, row = edge, edge, 0
		}
		draw(p, l, x, y, true)
		x += l.W + space
		row = max(row, l.H)
	}
	return d.Write("Labels", now)
}

// draw puts a label on a page with its top-left at (ox, oy) mm from the
// page's top-left.
func draw(p *pdf.Page, l Label, ox, oy float64, cutLines bool) {
	ph := p.H / pdf.MM
	pt := func(v float64) float64 { return v * pdf.MM }
	if cutLines {
		p.Box(pt(ox), pt(ph-oy-l.H), pt(l.W), pt(l.H), 0.3, 0.6, 2)
	}
	if q := l.QR; q != nil {
		m := q.Module
		for r, row := range q.Rows {
			for c := 0; c < len(row); {
				if row[c] != '1' {
					c++
					continue
				}
				start := c
				for c < len(row) && row[c] == '1' {
					c++
				}
				x := ox + q.X + float64(quiet+start)*m
				y := oy + q.Y + float64(quiet+r)*m
				// a hair wider and taller: no white seams between modules
				p.Rect(pt(x), pt(ph-y-m)-0.02, pt(float64(c-start)*m)+0.02, pt(m)+0.04, 0)
			}
		}
	}
	for _, ln := range l.Lines {
		p.Text(font(ln.Bold), pt(ln.Size), pt(ox+ln.X), pt(ph-oy-ln.Y), 0, pdf.WinAnsi(ln.Text))
	}
}
