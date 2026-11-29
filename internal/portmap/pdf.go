package portmap

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/pdf"
)

// The document: A4 landscape, so the tables have room.
const (
	pageW, pageH = pdf.A4H, pdf.A4W
	margin       = 36.0
	bodySize     = 8.0
	lineH        = 10.4
	cellPad      = 3.0
)

type column struct {
	title string
	w     float64 // share of the width
}

// span is text in one font and gray.
type span struct {
	text string
	font pdf.Font
	gray float64
}

// writer lays text out down the pages.
type writer struct {
	doc  pdf.Doc
	page *pdf.Page
	y    float64 // the next baseline's top, from the bottom of the page
}

func (w *writer) newPage() {
	w.page = w.doc.NewPage(pageW, pageH)
	w.y = pageH - margin
}

// need starts a new page unless h points are left on this one.
func (w *writer) need(h float64) bool {
	if w.page != nil && w.y-h >= margin+14 {
		return false
	}
	w.newPage()
	return true
}

func (w *writer) text(f pdf.Font, size, x, gray float64, s string) {
	w.page.Text(f, size, x, w.y-size, gray, pdf.WinAnsi(s))
}

// para writes wrapped text across the page.
func (w *writer) para(f pdf.Font, size, gray float64, s string) {
	for _, l := range wrap(pdf.WinAnsi(s), f, size, pageW-2*margin) {
		w.need(size * 1.4)
		w.page.Text(f, size, margin, w.y-size, gray, l)
		w.y -= size * 1.4
	}
}

func (w *writer) heading(s string, room float64) {
	w.need(34 + room)
	w.y -= 10
	w.text(pdf.Bold, 12.5, margin, 0, s)
	w.y -= 17
	w.page.Line(margin, w.y, pageW-margin, w.y, 0.8, 0.55)
	w.y -= 5
}

// wrap breaks WinAnsi text into lines of at most width points; a word longer
// than a line is cut.
func wrap(s string, f pdf.Font, size, width float64) []string {
	var lines []string
	cur := ""
	for _, word := range strings.Fields(s) {
		try := word
		if cur != "" {
			try = cur + " " + word
		}
		if pdf.TextWidth(f, try, size) <= width {
			cur = try
			continue
		}
		if cur != "" {
			lines = append(lines, cur)
		}
		for len(word) > 1 && pdf.TextWidth(f, word, size) > width {
			n := len(word) - 1
			for n > 1 && pdf.TextWidth(f, word[:n], size) > width {
				n--
			}
			lines = append(lines, word[:n])
			word = word[n:]
		}
		cur = word
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// table draws rows under a header that repeats on each page. A cell is the
// spans stacked in it.
func (w *writer) table(cols []column, rows [][][]span) {
	total := 0.0
	for _, c := range cols {
		total += c.w
	}
	full := pageW - 2*margin
	xs := make([]float64, len(cols)+1)
	xs[0] = margin
	for i, c := range cols {
		xs[i+1] = xs[i] + full*c.w/total
	}
	header := func() {
		w.page.Rect(margin, w.y-lineH-3, full, lineH+3, 0.87)
		w.y -= 1.5
		for i, c := range cols {
			w.text(pdf.Bold, bodySize, xs[i]+cellPad, 0.1, c.title)
		}
		w.y -= lineH + 2
	}
	w.need(3 * lineH)
	header()
	for n, row := range rows {
		type line struct {
			s    string
			font pdf.Font
			gray float64
		}
		cells := make([][]line, len(cols))
		tall := 1
		for i := range cols {
			if i >= len(row) {
				continue
			}
			for _, sp := range row[i] {
				for _, l := range wrap(pdf.WinAnsi(sp.text), sp.font, bodySize, xs[i+1]-xs[i]-2*cellPad) {
					cells[i] = append(cells[i], line{l, sp.font, sp.gray})
				}
			}
			tall = max(tall, len(cells[i]))
		}
		// A row taller than a page is drawn in pieces.
		for from := 0; from < tall; {
			room := int((w.y - margin - 14 - 3) / lineH)
			if room < min(tall-from, 3) {
				w.newPage()
				header()
				continue
			}
			take := min(tall-from, room)
			h := float64(take)*lineH + 3
			if n%2 == 1 {
				w.page.Rect(margin, w.y-h, full, h, 0.955)
			}
			for i := range cols {
				for j := from; j < min(from+take, len(cells[i])); j++ {
					l := cells[i][j]
					w.page.Text(l.font, bodySize, xs[i]+cellPad, w.y-bodySize-1-float64(j-from)*lineH, l.gray, l.s)
				}
			}
			w.y -= h
			from += take
		}
	}
	w.page.Line(margin, w.y, pageW-margin, w.y, 0.5, 0.7)
	w.y -= 6
}

func plain(s string) []span { return []span{{text: s}} }
func soft(s string) span    { return span{text: s, font: pdf.Italic, gray: 0.42} }

// stack is a cell: a main line and quieter ones under it.
func stack(main string, under ...string) []span {
	out := []span{{text: main}}
	for _, u := range under {
		if u != "" {
			out = append(out, soft(u))
		}
	}
	return out
}

func list(cs []Count) string {
	s := make([]string, len(cs))
	for i, c := range cs {
		s[i] = c.Name + " " + strconv.Itoa(c.N)
	}
	return strings.Join(s, ",  ")
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// PDF draws the document: the totals, every cable, then port by port.
func PDF(m *Map) ([]byte, error) {
	w := &writer{}
	w.newPage()
	title := "Port map"
	if m.Device != "" {
		title += ": " + m.Device
	}
	w.text(pdf.Bold, 20, margin, 0, title)
	w.y -= 26
	by := "Made " + m.Generated.Format("2006-01-02 15:04 MST") + " by Rackward"
	if m.Version != "" {
		by += " " + m.Version
	}
	w.para(pdf.Regular, 9, 0.4, by+", from what it knew at that moment.")

	s := m.Summarize()
	w.heading("Totals", 60)
	facts := [][2]string{{"Cables", plural(s.Cables, "cable", "cables")}}
	if s.Down > 0 {
		facts[0][1] += fmt.Sprintf(" (%d down)", s.Down)
	}
	if s.Leaving > 0 {
		facts[0][1] += fmt.Sprintf(", %d leaving a rack", s.Leaving)
	}
	if s.Cables > 0 {
		facts = append(facts, [2]string{"How they're known", list(s.ByFound)},
			[2]string{"By speed", list(s.BySpeed)}, [2]string{"By cable type", list(s.ByMedia)})
	}
	if len(s.ByColor) > 0 {
		facts = append(facts, [2]string{"By color", list(s.ByColor)})
	}
	ports := fmt.Sprintf("%d on %s: %d connected, %d up with nothing identified, %d free",
		s.Ports, plural(s.Devices, "device", "devices"), s.Used, s.Unknown, s.Free)
	facts = append(facts, [2]string{"Device ports", ports})
	if s.Panels > 0 {
		facts = append(facts, [2]string{"Patch panels", strconv.Itoa(s.Panels)})
	}
	if s.Runs > 0 {
		facts = append(facts, [2]string{"Runs over cabling", plural(s.Runs, "connection travels", "connections travel") +
			" over cords, panels or jacks already counted as cables"})
	}
	if s.LAGs > 0 {
		facts = append(facts, [2]string{"Link groups (LAG)", strconv.Itoa(s.LAGs)})
	}
	if s.PoEPorts > 0 {
		facts = append(facts, [2]string{"Power over Ethernet", fmt.Sprintf("%s drawing %.1f W",
			plural(s.PoEPorts, "port", "ports"), s.PoEWatts)})
	}
	for _, f := range facts {
		lines := wrap(pdf.WinAnsi(f[1]), pdf.Regular, 9.5, pageW-2*margin-130)
		w.need(float64(len(lines)) * 13.5)
		w.text(pdf.Bold, 9.5, margin, 0.25, f[0])
		for _, l := range lines {
			w.page.Text(pdf.Regular, 9.5, margin+130, w.y-9.5, 0, l)
			w.y -= 13.5
		}
	}

	w.heading("Every cable", 50)
	if len(m.Cables) == 0 {
		w.para(pdf.Italic, 9, 0.4, "Rackward knows of no cables yet.")
	} else {
		carries := map[string][]string{}
		for _, r := range m.Runs {
			text := "carries " + r.A.Text() + " <-> " + r.B.Text()
			if v := Speed(r.SpeedMbps); v != "" {
				text += " at " + v
			}
			if r.Status == "down" {
				text += " (down)"
			}
			for _, ref := range r.Over {
				carries[ref] = append(carries[ref], text)
			}
		}
		rows := make([][][]span, 0, len(m.Cables))
		for _, c := range m.Cables {
			look := strings.TrimSpace(c.Color + " " + c.Media)
			state := c.Status
			if c.LAG != "" {
				c.Note = strings.TrimPrefix(c.Note+"; link group "+c.LAG, "; ")
			}
			rows = append(rows, [][]span{
				{{text: c.Ref, font: pdf.Bold}},
				stack(c.A.Text(), c.A.Where),
				stack(c.B.Text(), append([]string{c.B.Where}, carries[c.Ref]...)...),
				stack(look, c.Label),
				stack(Speed(c.SpeedMbps), state),
				stack(c.Found, c.Note),
			})
		}
		w.table([]column{{"Cable", 5}, {"From", 23}, {"To", 33}, {"Color, type, label", 14}, {"Speed", 7}, {"Known from", 18}}, rows)
	}

	if len(m.Devices) > 0 {
		w.heading("Port by port", 70)
		w.para(pdf.Italic, 8.5, 0.4, `"Plugged into" is the other end of the cable. "Connected to" is what answers through it, `+
			`however many cords are in between. Free ports are listed under each table.`)
	}
	for i := range m.Devices {
		d := &m.Devices[i]
		used, unknown, free := d.Counts()
		w.need(80)
		w.y -= 8
		w.text(pdf.Bold, 11, margin, 0, d.Name)
		w.y -= 15
		var about []string
		for _, v := range []string{d.Kind, d.Model, d.Address, d.Where} {
			if v != "" {
				about = append(about, v)
			}
		}
		if len(d.Ports) > 0 {
			tally := fmt.Sprintf("%d of %d ports connected, %d free", used, len(d.Ports), free)
			if unknown > 0 {
				tally += fmt.Sprintf(", %d up with nothing identified", unknown)
			}
			about = append(about, tally)
		}
		w.para(pdf.Regular, 8.5, 0.4, strings.Join(about, "  ·  "))
		w.y -= 2
		var rows [][][]span
		var idle []string
		for j := range d.Ports {
			p := &d.Ports[j]
			if p.Free() {
				idle = append(idle, p.Name)
				continue
			}
			var cords []span
			for _, c := range p.Cables {
				cords = append(cords, span{text: c.Ref + "  " + c.To.Text()})
			}
			var peers []span
			for _, c := range p.Connected {
				peers = append(peers, span{text: c.To.Text()})
				if len(c.Over) > 0 {
					peers = append(peers, soft("over "+strings.Join(c.Over, ", ")))
				}
			}
			for _, j := range p.Jacks {
				peers = append(peers, soft("wall jack "+j))
			}
			for _, n := range p.Notes {
				peers = append(peers, soft(n))
			}
			if !p.Used() && len(p.Notes) == 0 {
				peers = append(peers, soft("up, nothing identified"))
			}
			poe := ""
			if p.PoEWatts > 0 {
				poe = "PoE " + watts(p.PoEWatts) + " W"
			}
			lag := ""
			if p.LAG != "" {
				lag = "in " + p.LAG
			}
			rows = append(rows, [][]span{
				stack(p.Name, lag),
				stack(p.State(), p.Type),
				stack(Speed(p.SpeedMbps), poe),
				cords,
				peers,
				plain(p.VLANText()),
			})
		}
		if len(rows) > 0 {
			w.table([]column{{"Port", 17}, {"State", 8}, {"Speed", 9}, {"Plugged into", 25}, {"Connected to", 27}, {"VLANs", 14}}, rows)
		}
		if len(d.Unplaced) > 0 {
			var s []string
			for _, e := range d.Unplaced {
				s = append(s, e.Text())
			}
			w.para(pdf.Regular, 8, 0.2, "Also connected, on a port that isn't known: "+strings.Join(s, ", "))
		}
		if len(idle) > 0 {
			w.para(pdf.Regular, 8, 0.4, "Free: "+strings.Join(idle, ", "))
		}
	}

	for i, p := range w.doc.Pages {
		foot := fmt.Sprintf("Page %d of %d", i+1, len(w.doc.Pages))
		p.Text(pdf.Regular, 7.5, pageW-margin-pdf.TextWidth(pdf.Regular, foot, 7.5), margin-14, 0.45, foot)
		p.Text(pdf.Regular, 7.5, margin, margin-14, 0.45, pdf.WinAnsi(title+"  ·  "+m.Generated.Format("2006-01-02")))
	}
	return w.doc.Write(title, m.Generated)
}
