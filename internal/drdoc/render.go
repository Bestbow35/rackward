package drdoc

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Markdown → PDF (decision 0037). The subset the DR document and notes use:
// ATX headings, paragraphs, **bold**, *italic*, `code`, links, lists (nested,
// numbered, tasks), > quotes, fenced code, tables, rules. Anything else is
// shown as text.

type blockKind int

const (
	bPara blockKind = iota
	bHeading
	bItem
	bCode
	bQuote
	bRule
	bTable
)

type block struct {
	kind   blockKind
	level  int    // heading level; list depth
	marker string // list marker as printed ("•", "3.")
	task   int    // -1 not a task, 0 open, 1 done
	text   string
	lines  []string   // code
	rows   [][]string // table (first row = header)
	inner  []block    // quote
}

var (
	reHeading  = regexp.MustCompile(`^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	reItem     = regexp.MustCompile(`^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$`)
	reTableSep = regexp.MustCompile(`^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$`)
)

func isRule(line string) bool {
	s := strings.ReplaceAll(strings.TrimSpace(line), " ", "")
	if len(s) < 3 {
		return false
	}
	c := s[0]
	if c != '-' && c != '*' && c != '_' {
		return false
	}
	return strings.Count(s, string(c)) == len(s)
}

func splitRow(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	s = strings.TrimSuffix(s, "|")
	var cells []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == '|':
			cur.WriteByte('|')
			i++
		case s[i] == '|':
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(s[i])
		}
	}
	return append(cells, strings.TrimSpace(cur.String()))
}

func indentWidth(s string) int {
	n := 0
	for _, r := range s {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

// parseMarkdown splits Markdown into blocks.
func parseMarkdown(src string) []block {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var out []block
	var para []string
	flush := func() {
		if len(para) > 0 {
			out = append(out, block{kind: bPara, text: strings.Join(para, " ")})
			para = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		t := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~"):
			flush()
			fence := t[:3]
			b := block{kind: bCode}
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), fence); i++ {
				b.lines = append(b.lines, strings.TrimRight(lines[i], " "))
			}
			out = append(out, b)
		case t == "":
			flush()
		case reHeading.MatchString(ln):
			flush()
			m := reHeading.FindStringSubmatch(ln)
			out = append(out, block{kind: bHeading, level: len(m[1]), text: m[2]})
		case isRule(ln) && len(para) == 0:
			out = append(out, block{kind: bRule})
		case strings.HasPrefix(t, "|") && i+1 < len(lines) && reTableSep.MatchString(lines[i+1]):
			flush()
			b := block{kind: bTable, rows: [][]string{splitRow(ln)}}
			for i += 2; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				b.rows = append(b.rows, splitRow(lines[i]))
			}
			i--
			out = append(out, b)
		case strings.HasPrefix(t, ">"):
			flush()
			var q []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">"); i++ {
				s := strings.TrimPrefix(strings.TrimSpace(lines[i]), ">")
				q = append(q, strings.TrimPrefix(s, " "))
			}
			i--
			out = append(out, block{kind: bQuote, inner: parseMarkdown(strings.Join(q, "\n"))})
		case reItem.MatchString(ln):
			flush()
			m := reItem.FindStringSubmatch(ln)
			b := block{kind: bItem, level: indentWidth(m[1]) / 2, task: -1, text: m[3], marker: "•"}
			if m[2][0] >= '0' && m[2][0] <= '9' {
				b.marker = strings.TrimRight(m[2], ".)") + "."
			}
			switch {
			case strings.HasPrefix(b.text, "[ ] "):
				b.task, b.text = 0, b.text[4:]
			case strings.HasPrefix(b.text, "[x] ") || strings.HasPrefix(b.text, "[X] "):
				b.task, b.text = 1, b.text[4:]
			}
			out = append(out, b)
		case len(out) > 0 && out[len(out)-1].kind == bItem && len(para) == 0 && indentWidth(ln) >= 2:
			out[len(out)-1].text += " " + t // a list item's next line
		default:
			para = append(para, t)
		}
	}
	flush()
	return out
}

// span is a run of text in one style.
type span struct {
	f    font
	gray float64
	text string // UTF-8
}

// parseInline turns inline Markdown into styled runs.
func parseInline(s string, base font) []span {
	var out []span
	var cur strings.Builder
	bold, italic := false, false
	style := func() font {
		switch {
		case bold || base == fBold:
			return fBold
		case italic || base == fItalic:
			return fItalic
		}
		return base
	}
	emit := func() {
		if cur.Len() > 0 {
			out = append(out, span{f: style(), text: cur.String()})
			cur.Reset()
		}
	}
	isWord := func(i int) bool {
		if i < 0 || i >= len(s) {
			return false
		}
		r, _ := utf8.DecodeRuneInString(s[i:])
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && strings.IndexByte("\\`*_{}[]()#+-.!|<>~", s[i+1]) >= 0:
			cur.WriteByte(s[i+1])
			i++
		case c == '`':
			if j := strings.IndexByte(s[i+1:], '`'); j >= 0 {
				emit()
				out = append(out, span{f: fMono, text: s[i+1 : i+1+j]})
				i += j + 1
				continue
			}
			cur.WriteByte(c)
		case (c == '*' || c == '_') && i+1 < len(s) && s[i+1] == c:
			emit()
			bold = !bold
			i++
		case c == '*' || (c == '_' && (italic && !isWord(i+1) || !italic && !isWord(i-1))):
			emit()
			italic = !italic
		case c == '!' && i+1 < len(s) && s[i+1] == '[':
			if txt, _, n, ok := link(s[i+1:]); ok {
				cur.WriteString("[image: " + txt + "]")
				i += n
				continue
			}
			cur.WriteByte(c)
		case c == '[':
			if txt, url, n, ok := link(s[i:]); ok {
				emit()
				out = append(out, parseInline(txt, style())...)
				if shown := linkShown(txt, url); shown != "" {
					out = append(out, span{f: fRegular, gray: 0.4, text: " (" + shown + ")"})
				}
				i += n - 1
				continue
			}
			cur.WriteByte(c)
		case c == '<' && (strings.HasPrefix(s[i:], "<http://") || strings.HasPrefix(s[i:], "<https://")):
			if j := strings.IndexByte(s[i:], '>'); j > 0 {
				cur.WriteString(s[i+1 : i+j])
				i += j
				continue
			}
			cur.WriteByte(c)
		default:
			cur.WriteByte(c)
		}
	}
	emit()
	return out
}

// link parses "[text](url)" at the start of s: the text, the URL and its length.
func link(s string) (string, string, int, bool) {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				if i+1 >= len(s) || s[i+1] != '(' {
					return "", "", 0, false
				}
				j := strings.IndexByte(s[i+2:], ')')
				if j < 0 {
					return "", "", 0, false
				}
				url := strings.TrimSpace(s[i+2 : i+2+j])
				if k := strings.IndexAny(url, " \t"); k >= 0 {
					url = url[:k] // drop a "title"
				}
				return s[1:i], url, i + 3 + j, true
			}
		}
	}
	return "", "", 0, false
}

// linkShown is what to print after a link's text: its address, unless that
// is the text already or a link inside Rackward.
func linkShown(txt, url string) string {
	u := strings.TrimPrefix(url, "mailto:")
	if strings.HasPrefix(url, "#") || u == txt || url == "" {
		return ""
	}
	return u
}

// --- layout ---

const (
	marginL, marginR = 56.0, 56.0
	marginT, marginB = 56.0, 60.0
	bodySize         = 10.0
	bodyLead         = 14.0
)

type layout struct {
	c *canvas
	y float64
}

func (l *layout) width() float64 { return pageW - marginL - marginR }

func (l *layout) newPage() {
	l.c.newPage()
	l.y = pageH - marginT
}

// need starts a new page unless h points fit above the bottom margin.
func (l *layout) need(h float64) {
	if len(l.c.doc.Pages) == 0 || l.y-h < marginB {
		l.newPage()
	}
}

// word is a piece of a line in one style.
type word struct {
	f     font
	gray  float64
	text  string // WinAnsi
	space bool   // a space before it
}

func words(spans []span) []word {
	var out []word
	space := false
	for _, sp := range spans {
		t := winAnsi(sp.text)
		start := 0
		for i := 0; i <= len(t); i++ {
			if i == len(t) || t[i] == ' ' {
				if i > start {
					out = append(out, word{f: sp.f, gray: sp.gray, text: t[start:i], space: space && len(out) > 0})
					space = false
				}
				if i < len(t) {
					space = true
				}
				start = i + 1
			}
		}
	}
	return out
}

// wrap breaks words into lines no wider than w.
func wrap(ws []word, size, w float64) [][]word {
	var lines [][]word
	var cur []word
	x := 0.0
	for _, wd := range ws {
		ww := textWidth(wd.f, wd.text, size)
		sp := 0.0
		if wd.space && len(cur) > 0 {
			sp = textWidth(wd.f, " ", size)
		}
		if len(cur) > 0 && x+sp+ww > w {
			lines = append(lines, cur)
			cur, x, sp = nil, 0, 0
			wd.space = false
		}
		for ww > w && len(wd.text) > 1 { // a word longer than the line: cut it
			n, acc := 0, 0.0 // the longest prefix that fits, in one pass
			for n < len(wd.text) {
				cw := float64(charWidth(wd.f, wd.text[n])) * size / 1000
				if acc+cw > w-x {
					break
				}
				acc += cw
				n++
			}
			n = max(n, 1)
			cur = append(cur, word{f: wd.f, gray: wd.gray, text: wd.text[:n], space: wd.space && len(cur) > 0})
			lines = append(lines, cur)
			cur, x = nil, 0
			wd.text, wd.space = wd.text[n:], false
			ww = textWidth(wd.f, wd.text, size)
		}
		if len(cur) == 0 {
			wd.space = false
		}
		cur = append(cur, wd)
		x += sp + ww
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}
	return lines
}

// drawLine draws one wrapped line starting at x on the baseline y.
func (l *layout) drawLine(ws []word, x, y, size float64) {
	p := l.c.page()
	var run strings.Builder
	runF, runG, runX := fRegular, 0.0, x
	flush := func() {
		if run.Len() > 0 {
			text(p, runF, size, runX, y, runG, run.String())
			runX += textWidth(runF, run.String(), size)
			run.Reset()
		}
	}
	for i, wd := range ws {
		if i == 0 || wd.f != runF || wd.gray != runG {
			flush()
			runF, runG = wd.f, wd.gray
		}
		if wd.space && i > 0 {
			run.WriteByte(' ')
		}
		run.WriteString(wd.text)
	}
	flush()
}

// para lays out styled text at an indent; first, if set, is drawn at the
// first line's start, left of the indent (a list marker).
func (l *layout) para(spans []span, size, lead, indent float64, first []word) {
	lines := wrap(words(spans), size, l.width()-indent)
	if len(lines) == 0 {
		lines = [][]word{nil}
	}
	for i, ln := range lines {
		l.need(lead)
		l.y -= lead
		if i == 0 && len(first) > 0 {
			l.drawLine(first, marginL+indent-textWidth(first[0].f, first[0].text, size)-5, l.y+lead-size*1.25, size)
		}
		l.drawLine(ln, marginL+indent, l.y+lead-size*1.25, size)
	}
}

var headSize = [7]float64{0, 19, 14.5, 12.5, 11, 10.5, 10}

func (l *layout) blocks(bs []block, indent float64, gray float64) {
	for bi, b := range bs {
		switch b.kind {
		case bHeading:
			size := headSize[b.level]
			before := map[int]float64{1: 6, 2: 16, 3: 12, 4: 9}[b.level]
			if before == 0 {
				before = 7
			}
			if len(l.c.doc.Pages) > 0 && l.y < pageH-marginT-1 {
				l.y -= before
			}
			l.need(size*1.3 + 3*bodyLead) // keep a heading with what follows
			spans := parseInline(b.text, fBold)
			l.para(spans, size, size*1.3, indent, nil)
			if b.level <= 2 {
				line(l.c.page(), marginL+indent, l.y-3, pageW-marginR, l.y-3, 0.6, 0.75)
				l.y -= 6
			}
			l.y -= 2
		case bPara:
			spans := parseInline(b.text, fRegular)
			for i := range spans {
				if spans[i].gray == 0 {
					spans[i].gray = gray
				}
			}
			l.para(spans, bodySize, bodyLead, indent, nil)
			l.y -= 5
		case bItem:
			ind := indent + 16 + float64(b.level)*14
			marker := []word{{f: fRegular, gray: gray, text: winAnsi(b.marker)}}
			if b.task >= 0 {
				box := "[ ]"
				if b.task == 1 {
					box = "[x]"
				}
				marker = []word{{f: fMono, text: box}}
				ind += 8
			}
			l.para(parseInline(b.text, fRegular), bodySize, bodyLead, ind, marker)
			if bi+1 >= len(bs) || bs[bi+1].kind != bItem {
				l.y -= 5
			} else {
				l.y -= 1
			}
		case bCode:
			const size, lead = 8.5, 11.0
			chars := int(math.Floor((l.width() - indent - 12) / (0.6 * size)))
			var lines []string
			for _, ln := range b.lines {
				ln = winAnsi(ln)
				for len(ln) > chars {
					lines = append(lines, ln[:chars])
					ln = ln[chars:]
				}
				lines = append(lines, ln)
			}
			l.y -= 2
			for i, ln := range lines {
				l.need(lead)
				top := 0.0
				if i == 0 || l.y == pageH-marginT {
					top = 3
				}
				rect(l.c.page(), marginL+indent, l.y-lead-1, l.width()-indent, lead+1+top, 0.94)
				l.y -= lead
				text(l.c.page(), fMono, size, marginL+indent+6, l.y+2, 0.1, ln)
			}
			l.y -= 8
		case bQuote:
			startPage, startY := len(l.c.doc.Pages), l.y
			l.blocks(b.inner, indent+14, 0.35)
			if len(l.c.doc.Pages) == startPage { // the bar, when it stayed on one page
				line(l.c.page(), marginL+indent+4, startY-2, marginL+indent+4, l.y+4, 2, 0.75)
			}
		case bRule:
			l.need(12)
			l.y -= 6
			line(l.c.page(), marginL+indent, l.y, pageW-marginR, l.y, 0.5, 0.7)
			l.y -= 8
		case bTable:
			l.table(b.rows, indent)
		}
	}
}

// table lays out rows in columns sized to their content.
func (l *layout) table(rows [][]string, indent float64) {
	const size, lead, pad = 9.0, 12.0, 4.0
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	if cols == 0 {
		return
	}
	avail := l.width() - indent
	natural := make([]float64, cols)
	for ri, r := range rows {
		for ci, c := range r {
			f := fRegular
			if ri == 0 {
				f = fBold
			}
			w := 0.0
			for _, wd := range words(parseInline(c, f)) {
				w += textWidth(wd.f, wd.text, size) + textWidth(wd.f, " ", size)
			}
			natural[ci] = max(natural[ci], w+2*pad)
		}
	}
	total := 0.0
	for _, w := range natural {
		total += w
	}
	widths := make([]float64, cols)
	for i, w := range natural {
		if total <= avail {
			widths[i] = w
		} else {
			widths[i] = max(avail/float64(cols)/2, w/total*avail)
		}
	}
	sum := 0.0
	for _, w := range widths {
		sum += w
	}
	if sum > avail { // the minimums pushed it over: scale back
		for i := range widths {
			widths[i] *= avail / sum
		}
		sum = avail
	}
	l.y -= 2
	for ri, r := range rows {
		f := fRegular
		if ri == 0 {
			f = fBold
		}
		cells := make([][][]word, cols)
		n := 1
		for ci := 0; ci < cols; ci++ {
			c := ""
			if ci < len(r) {
				c = r[ci]
			}
			cells[ci] = wrap(words(parseInline(c, f)), size, widths[ci]-2*pad)
			n = max(n, len(cells[ci]))
		}
		h := float64(n)*lead + pad
		l.need(h)
		top := l.y
		if ri == 0 {
			rect(l.c.page(), marginL+indent, top-h, sum, h, 0.92)
		}
		x := marginL + indent
		for ci := 0; ci < cols; ci++ {
			for li, ln := range cells[ci] {
				l.drawLine(ln, x+pad, top-float64(li+1)*lead+2, size)
			}
			x += widths[ci]
		}
		l.y -= h
		line(l.c.page(), marginL+indent, l.y, marginL+indent+sum, l.y, 0.4, 0.8)
	}
	l.y -= 8
}

// PDF renders Markdown as an A4 PDF with a footer on every page.
func PDF(markdown, title string, now time.Time) ([]byte, error) {
	l := &layout{c: &canvas{}}
	l.newPage()
	l.blocks(parseMarkdown(markdown), 0, 0)
	n := len(l.c.doc.Pages)
	foot := winAnsi(title + " · generated " + now.Format("2006-01-02 15:04"))
	for i, p := range l.c.doc.Pages {
		line(p, marginL, 42, pageW-marginR, 42, 0.4, 0.8)
		text(p, fRegular, 8, marginL, 30, 0.45, foot)
		pg := fmt.Sprintf("Page %d of %d", i+1, n)
		text(p, fRegular, 8, pageW-marginR-textWidth(fRegular, pg, 8), 30, 0.45, pg)
	}
	return l.c.write(title, now)
}
