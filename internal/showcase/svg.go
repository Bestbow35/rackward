package showcase

import (
	"cmp"
	"fmt"
	"html"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Fonts: the system's, so the SVG needs nothing else (presentation attributes
// only, no style attributes: the share page's CSP allows no inline styles).
const fontFamily = `system-ui, -apple-system, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif`

type palette struct {
	bg, card, border, text, muted, edge, up, down, warn, accent, rail, empty string
}

var (
	light = palette{bg: "#ffffff", card: "#f5f7fa", border: "#d3d9e2", text: "#1b1f24", muted: "#5d6672", edge: "#8792a2",
		up: "#2e9e5b", down: "#d14343", warn: "#d39a12", accent: "#2f6fdb", rail: "#e4e8ee", empty: "#fbfcfd"}
	dark = palette{bg: "#14171c", card: "#1e232a", border: "#363d48", text: "#e8ebef", muted: "#9aa4b0", edge: "#6d7786",
		up: "#3fbf74", down: "#ef6464", warn: "#e5b33a", accent: "#5b93f0", rail: "#262c35", empty: "#191d23"}
)

func (o Options) pal() palette {
	if o.Dark {
		return dark
	}
	return light
}

// rackKindColor fills rack items by kind (one accent per family).
var rackKindColor = map[string]string{"server": "#2f6fdb", "storage": "#7a52c7", "switch": "#1c9a8a", "router": "#c2611f",
	"patch": "#6b7686", "ups": "#b8860b", "battery": "#a07612", "pdu": "#b04a4a", "kvm": "#4f6b8f", "console": "#4f6b8f",
	"computer": "#2f6fdb", "fan": "#6b7686", "other": "#6b7686"}

type svg struct {
	b    strings.Builder
	w, h float64
	p    palette
}

func esc(s string) string { return html.EscapeString(s) }

func num(f float64) string { return strconv.FormatFloat(math.Round(f*10)/10, 'f', -1, 64) }

func (s *svg) open(w, h float64, title string) {
	s.w, s.h = w, h
	fmt.Fprintf(&s.b, `<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s" font-family="%s" role="img" aria-label="%s">`,
		num(w), num(h), num(w), num(h), esc(fontFamily), esc(title))
	fmt.Fprintf(&s.b, `<title>%s</title>`, esc(title))
	fmt.Fprintf(&s.b, `<rect width="%s" height="%s" fill="%s"/>`, num(w), num(h), s.p.bg)
}

func (s *svg) close() []byte {
	s.b.WriteString(`</svg>`)
	return []byte(s.b.String())
}

// text draws one line; max > 0 cuts it to that many characters.
func (s *svg) text(x, y float64, t string, size float64, fill, weight, anchor string, maxChars int) {
	if t == "" {
		return
	}
	t = cut(t, maxChars)
	attrs := ""
	if weight != "" {
		attrs += ` font-weight="` + weight + `"`
	}
	if anchor != "" {
		attrs += ` text-anchor="` + anchor + `"`
	}
	fmt.Fprintf(&s.b, `<text x="%s" y="%s" font-size="%s" fill="%s"%s>%s</text>`, num(x), num(y), num(size), fill, attrs, esc(t))
}

func cut(t string, n int) string {
	if n <= 0 || utf8.RuneCountInString(t) <= n {
		return t
	}
	r := []rune(t)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

func (s *svg) footer(left string) {
	s.text(16, s.h-12, left, 11, s.p.muted, "", "", 0)
	s.text(s.w-16, s.h-12, "Made with Rackward", 11, s.p.muted, "", "end", 0)
}

func (p palette) status(st string) string {
	switch st {
	case "up":
		return p.up
	case "down":
		return p.down
	}
	return p.edge
}

// Speed formats a link speed: "10G", "2.5G", "100M".
func Speed(mbps int) string {
	switch {
	case mbps <= 0:
		return ""
	case mbps >= 1000:
		return strconv.FormatFloat(float64(mbps)/1000, 'f', -1, 64) + "G"
	}
	return strconv.Itoa(mbps) + "M"
}

// --- the map ---

const (
	nodeW = 200.0
	nodeH = 78.0
	pad   = 40.0
)

type edge struct {
	a, b    string
	members int
	down    int
	speed   int // sum of the up members (all members if all are down)
	weakest string
}

var strength = map[string]int{"manual": 4, "lldp": 3, "lacp": 2, "fdb": 1}

func edges(links []Link, shown map[string]bool) []edge {
	by := map[[2]string]*edge{}
	var order [][2]string
	for _, l := range links {
		if !shown[l.A] || !shown[l.B] || l.A == l.B {
			continue
		}
		k := [2]string{l.A, l.B}
		if k[1] < k[0] {
			k[0], k[1] = k[1], k[0]
		}
		e := by[k]
		if e == nil {
			e = &edge{a: k[0], b: k[1], weakest: l.Source}
			by[k] = e
			order = append(order, k)
		}
		e.members++
		if l.Down {
			e.down++
		} else {
			e.speed += l.SpeedMbps
		}
		if strength[l.Source] < strength[e.weakest] {
			e.weakest = l.Source
		}
	}
	out := make([]edge, 0, len(order))
	for _, k := range order {
		out = append(out, *by[k])
	}
	return out
}

// MapSVG draws the map: devices at their map positions (unplaced ones in a
// row below), cables between them, bonds as one line ("×2").
func MapSVG(m Map, sc *Scrubber, o Options) []byte {
	ds := slices.Clone(m.Devices)
	slices.SortStableFunc(ds, func(a, b Device) int { return cmp.Compare(a.ID, b.ID) })
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, d := range ds {
		if d.Placed {
			minX, minY = math.Min(minX, d.X), math.Min(minY, d.Y)
			maxX, maxY = math.Max(maxX, d.X+nodeW), math.Max(maxY, d.Y+nodeH)
		}
	}
	if math.IsInf(minX, 1) {
		minX, minY, maxX, maxY = 0, 0, 0, -nodeH
	}
	col := 0
	perRow := max(4, int((maxX-minX+40)/(nodeW+40)))
	rowY := maxY + 80
	for i := range ds {
		if ds[i].Placed {
			continue
		}
		if col == perRow {
			col, rowY = 0, rowY+nodeH+50
		}
		ds[i].X, ds[i].Y = minX+float64(col)*(nodeW+40), rowY
		maxX, maxY = math.Max(maxX, ds[i].X+nodeW), math.Max(maxY, ds[i].Y+nodeH)
		col++
	}
	if len(ds) == 0 {
		minX, minY, maxX, maxY = 0, 0, 360, 80
	}
	w, h := maxX-minX+2*pad, maxY-minY+2*pad+28
	ox, oy := pad-minX, pad-minY
	pos := map[string]*Device{}
	shown := map[string]bool{}
	for i := range ds {
		ds[i].X += ox
		ds[i].Y += oy
		pos[ds[i].ID] = &ds[i]
		shown[ds[i].ID] = true
	}

	s := &svg{p: o.pal()}
	s.open(w, h, "Network map")
	es := edges(m.Links, shown)
	for _, e := range es {
		a, b := pos[e.a], pos[e.b]
		x1, y1, x2, y2 := a.X+nodeW/2, a.Y+nodeH/2, b.X+nodeW/2, b.Y+nodeH/2
		stroke := s.p.edge
		switch {
		case e.down == e.members:
			stroke = s.p.down
		case e.down > 0:
			stroke = s.p.warn
		}
		width := 2.0
		switch {
		case e.speed >= 10000:
			width = 4
		case e.speed >= 2500:
			width = 3
		}
		dash := ""
		switch e.weakest {
		case "manual":
			dash = ` stroke-dasharray="2 5" stroke-linecap="round"`
		case "lacp", "fdb":
			dash = ` stroke-dasharray="8 6"`
		}
		fmt.Fprintf(&s.b, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="%s"%s/>`,
			num(x1), num(y1), num(x2), num(y2), stroke, num(width), dash)
	}
	for _, e := range es {
		label := Speed(e.speed)
		if e.members > 1 {
			label = strings.TrimSpace(fmt.Sprintf("×%d %s", e.members, label))
		}
		if label == "" {
			continue
		}
		a, b := pos[e.a], pos[e.b]
		mx, my := (a.X+b.X)/2+nodeW/2, (a.Y+b.Y)/2+nodeH/2
		lw := float64(utf8.RuneCountInString(label))*6.6 + 12
		fmt.Fprintf(&s.b, `<rect x="%s" y="%s" width="%s" height="18" rx="9" fill="%s" stroke="%s"/>`,
			num(mx-lw/2), num(my-9), num(lw), s.p.bg, s.p.border)
		s.text(mx, my+4, label, 11, s.p.muted, "600", "middle", 0)
	}
	for i := range ds {
		node(s, &ds[i], sc, o)
	}
	s.footer(fmt.Sprintf("%d devices · %d connections", len(ds), len(es)))
	return s.close()
}

func node(s *svg, d *Device, sc *Scrubber, o Options) {
	fmt.Fprintf(&s.b, `<rect x="%s" y="%s" width="%s" height="%s" rx="10" fill="%s" stroke="%s"/>`,
		num(d.X), num(d.Y), num(nodeW), num(nodeH), s.p.card, s.p.border)
	fmt.Fprintf(&s.b, `<circle cx="%s" cy="%s" r="5" fill="%s"/>`, num(d.X+nodeW-16), num(d.Y+16), s.p.status(d.Status))
	s.text(d.X+12, d.Y+20, strings.ToUpper(KindTitle(d.Kind)), 9.5, s.p.accent, "700", "", 26)
	name := sc.Name(d)
	model := ""
	if o.Models {
		model = firstNonEmpty(d.Model, d.Vendor)
	}
	var meta []string
	if o.Addresses {
		if ip := sc.IP(d.IP); ip != "" {
			meta = append(meta, ip)
		}
	}
	if d.Guests > 0 {
		meta = append(meta, fmt.Sprintf("%d guests, %d running", d.Guests, d.Running))
	}
	lines := []string{name, model, strings.Join(meta, " · ")}
	if name == "" {
		lines = []string{model, strings.Join(meta, " · ")}
		if model == "" {
			lines[0] = KindTitle(d.Kind)
		}
	}
	y := d.Y + 40
	for i, l := range lines {
		if l == "" {
			continue
		}
		if i == 0 {
			s.text(d.X+12, y, l, 14, s.p.text, "600", "", 22)
			y += 17
			continue
		}
		s.text(d.X+12, y, l, 11, s.p.muted, "", "", 30)
		y += 14
	}
}

// --- a rack ---

// RackSVG draws a rack elevation, U1 at the bottom.
func RackSVG(r Rack, sc *Scrubber, o Options) []byte {
	const uh, rail, top = 22.0, 30.0, 56.0
	inner := 440.0
	if r.Width == 10 {
		inner = 280
	}
	units := max(r.Units, 1)
	w := inner + 2*rail + 2*pad
	h := top + float64(units)*uh + 28 + 32
	s := &svg{p: o.pal()}
	name := sc.RackName(&r)
	s.open(w, h, name)
	s.text(pad, 34, name, 18, s.p.text, "700", "", 40)
	s.text(w-pad, 34, fmt.Sprintf("%dU · %d\"", units, max(r.Width, 10)), 12, s.p.muted, "", "end", 0)
	x0 := pad + rail
	fmt.Fprintf(&s.b, `<rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s"/>`,
		num(pad), num(top-6), num(inner+2*rail), num(float64(units)*uh+12), s.p.rail)
	for u := 1; u <= units; u++ {
		y := top + float64(units-u)*uh
		fmt.Fprintf(&s.b, `<rect x="%s" y="%s" width="%s" height="%s" fill="%s" stroke="%s" stroke-width="0.5"/>`,
			num(x0), num(y), num(inner), num(uh), s.p.empty, s.p.border)
		s.text(pad+rail/2, y+uh/2+4, strconv.Itoa(u), 9, s.p.muted, "", "middle", 0)
		s.text(x0+inner+rail/2, y+uh/2+4, strconv.Itoa(u), 9, s.p.muted, "", "middle", 0)
	}
	items := slices.Clone(r.Items)
	// What is in front is drawn over what is behind it, and what stands on a shelf over the shelf.
	layer := func(it RackItem) int {
		switch {
		case it.Rear:
			return 0
		case it.Slots == 0:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(items, func(a, b RackItem) int {
		return cmp.Or(cmp.Compare(layer(a), layer(b)), cmp.Compare(b.Position, a.Position), cmp.Compare(a.Slot, b.Slot))
	})
	full, filled := inner, map[int]bool{}
	for i := range items {
		it := &items[i]
		hgt := max(it.Height, 1)
		if it.Position < 1 || it.Position+hgt-1 > units {
			continue
		}
		for u := it.Position; u < it.Position+hgt; u++ {
			filled[u] = true
		}
		inner, x0 := full, x0
		if it.Slots > 0 {
			inner = full / float64(it.Slots)
			x0 += float64(it.Slot) * inner
		}
		y := top + float64(units-(it.Position+hgt-1))*uh
		ih := float64(hgt) * uh
		label, d := sc.Item(it)
		fill := rackKindColor[it.Kind]
		if it.Kind == "blank" || it.Kind == "shelf" || it.Kind == "cable" {
			fill = s.p.edge
		}
		if fill == "" {
			fill = s.p.edge
		}
		fmt.Fprintf(&s.b, `<rect x="%s" y="%s" width="%s" height="%s" rx="3" fill="%s" stroke="%s"/>`,
			num(x0+1), num(y+1), num(inner-2), num(ih-2), s.p.card, s.p.border)
		fmt.Fprintf(&s.b, `<rect x="%s" y="%s" width="6" height="%s" rx="2" fill="%s"/>`, num(x0+1), num(y+1), num(ih-2), fill)
		if it.Kind == "blank" {
			continue
		}
		ty := y + ih/2 + 4.5
		size := 12.5
		if hgt == 1 {
			size = 11.5
		}
		right := ""
		if o.Models && it.Slots == 0 { // no room for it on a shelf
			right = it.Model
			if right == "" && d != nil {
				right = d.Model
			}
		}
		chars := int(inner / 8)
		if right != "" {
			chars = int(inner * 0.55 / 7.5)
		}
		s.text(x0+16, ty, label, size, s.p.text, "600", "", chars)
		tx := x0 + inner - 12
		if d != nil {
			fmt.Fprintf(&s.b, `<circle cx="%s" cy="%s" r="4.5" fill="%s"/>`, num(tx-4), num(y+ih/2), s.p.status(d.Status))
			tx -= 16
		}
		s.text(tx, ty, right, 11, s.p.muted, "", "end", int(inner*0.4/6.5))
	}
	s.footer(fmt.Sprintf("%d of %dU used", len(filled), units))
	return s.close()
}

// --- the stats card ---

// Summary is the card's one-line summary: "14 devices · 52 services · 99.9 % · 180 W".
func Summary(st Stats) string {
	parts := []string{plural(st.Devices, "device")}
	if st.Guests > 0 {
		parts = append(parts, plural(st.Guests, "guest"))
	}
	parts = append(parts, plural(st.Services, "service"))
	if st.Uptime != nil {
		parts = append(parts, Percent(*st.Uptime))
	}
	if st.Watts != nil {
		parts = append(parts, fmt.Sprintf("%.0f W", *st.Watts))
	}
	return strings.Join(parts, " · ")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// Percent formats an uptime: "99.9 %", "100 %".
func Percent(p float64) string {
	if p >= 99.995 {
		return "100 %"
	}
	if p >= 99 {
		return strconv.FormatFloat(math.Floor(p*100)/100, 'f', -1, 64) + " %"
	}
	return strconv.FormatFloat(math.Floor(p*10)/10, 'f', -1, 64) + " %"
}

// CardSVG draws the stats card.
func CardSVG(st Stats, o Options) []byte {
	const w, h = 760.0, 250.0
	s := &svg{p: o.pal()}
	title := firstNonEmpty(strings.TrimSpace(o.Title), DefaultTitle)
	s.open(w, h, title)
	fmt.Fprintf(&s.b, `<rect x="8" y="8" width="%s" height="%s" rx="16" fill="%s" stroke="%s"/>`, num(w-16), num(h-16), s.p.card, s.p.border)
	s.text(32, 52, title, 24, s.p.text, "700", "", 48)
	s.text(32, 76, Summary(st), 13, s.p.muted, "", "", 0)
	type tile struct{ v, l string }
	tiles := []tile{{strconv.Itoa(st.Devices), "devices"}}
	if st.Guests > 0 {
		tiles = append(tiles, tile{strconv.Itoa(st.Guests), "VMs and containers"})
	}
	tiles = append(tiles, tile{strconv.Itoa(st.Services), "services"})
	if st.Uptime != nil {
		tiles = append(tiles, tile{Percent(*st.Uptime), "uptime, 30 days"})
	}
	if st.Watts != nil {
		tiles = append(tiles, tile{fmt.Sprintf("%.0f W", *st.Watts), "power draw"})
	}
	tw := (w - 64) / float64(len(tiles))
	for i, t := range tiles {
		x := 32 + float64(i)*tw
		s.text(x, 140, t.v, 34, s.p.accent, "700", "", 0)
		s.text(x, 164, t.l, 12, s.p.muted, "", "", int(tw/6.5))
	}
	line := plural(st.Links, "cable")
	if st.FastLinks > 0 {
		line += fmt.Sprintf(" · %d at 10G or faster", st.FastLinks)
	}
	s.text(32, 206, line, 12.5, s.p.text, "", "", 0)
	s.text(w-32, 206, "Made with Rackward", 12, s.p.muted, "", "end", 0)
	return s.close()
}

// Cables counts the map's connections (a bond counts once) and those at
// 10 Gbit/s or more.
func Cables(m Map) (n, fast int) {
	shown := map[string]bool{}
	for _, d := range m.Devices {
		shown[d.ID] = true
	}
	for _, e := range edges(m.Links, shown) {
		n++
		if e.speed >= 10000 {
			fast++
		}
	}
	return n, fast
}
