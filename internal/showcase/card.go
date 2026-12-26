package showcase

import (
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The stats card: the lab in numbers, drawn here as an SVG. It holds no name
// but its title.

// Stats are the stats card's numbers. Nil = not known (not shown).
type Stats struct {
	Devices   int
	Guests    int
	Services  int
	Links     int
	FastLinks int      // links at 10 Gbit/s or more
	Uptime    *float64 // % over 30 days, every check together
	Watts     *float64 // the lab's draw now
}

// Link is a cable (or a bond-level link) between two devices.
type Link struct {
	A, B      string // device IDs
	SpeedMbps int
	Down      bool
}

// Cables counts the connections between devices (a bond counts once) and those at 10 Gbit/s or more.
func Cables(links []Link) (n, fast int) {
	speed := map[[2]string]int{}
	for _, l := range links {
		if l.A == l.B {
			continue
		}
		k := [2]string{min(l.A, l.B), max(l.A, l.B)}
		if l.Down {
			l.SpeedMbps = 0
		}
		speed[k] += l.SpeedMbps
	}
	for _, s := range speed {
		if s >= 10000 {
			fast++
		}
	}
	return len(speed), fast
}

// DefaultTitle is the stats card's heading when none is given.
const DefaultTitle = "My homelab"

// fontFamily: the system's fonts, so the SVG needs nothing else.
const fontFamily = `system-ui, -apple-system, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif`

type palette struct{ bg, card, border, text, muted, accent string }

var (
	light = palette{bg: "#ffffff", card: "#f5f7fa", border: "#d3d9e2", text: "#1b1f24", muted: "#5d6672", accent: "#2f6fdb"}
	dark  = palette{bg: "#14171c", card: "#1e232a", border: "#363d48", text: "#e8ebef", muted: "#9aa4b0", accent: "#5b93f0"}
)

func (o Options) pal() palette {
	if o.Dark {
		return dark
	}
	return light
}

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

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
