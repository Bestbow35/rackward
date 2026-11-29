package showcase

import (
	"bytes"
	"encoding/hex"
	"html"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/Bestbow35/rackward/internal/model"
)

// Secrets are every identifier the store holds: what a scrubbed image must
// never contain.
type Secrets struct {
	Words   []string // device names and hostnames, rack names and labels, asset names
	Serials []string
	Domains []string // FQDNs: routes, DNS records, certificates, hostnames with a dot
	IPs     []string
	MACs    []string
}

// Guard finds identifiers in a scrubbed image.
type Guard struct {
	words  []needle
	realIP map[string]bool
	fakeIP map[string]bool
}

type needle struct {
	what string
	s    string         // lower case
	re   *regexp.Regexp // short needles: whole words only
}

// localTLDs are suffixes that name no one's domain.
var localTLDs = map[string]bool{"local": true, "lan": true, "home": true, "internal": true, "localdomain": true,
	"arpa": true, "intranet": true, "corp": true, "private": true, "test": true, "example": true, "invalid": true,
	"localhost": true, "box": true, "router": true}

var reDigits = regexp.MustCompile(`^\d+$`)

// ownWords are what the pictures write themselves: the product's name, their
// labels and their markup. A device named like one of them (the Proxmox helper
// names its container "rackward") is not showing through.
var ownWords = strings.Fields(`rackward made with network map homelab devices connections guests running vms and containers
	services uptime days power draw cables faster used rack patch panel
	svg xmlns http www org width height viewbox rect circle line path text title role img aria label aria-label
	fill stroke stroke-width stroke-dasharray text-anchor anchor middle end
	font font-family font-size font-weight system system-ui apple apple-system segoe roboto helvetica arial sans serif sans-serif`)

// NewGuard builds a guard over sec. allow are words that identify nothing
// (vendors, models, kinds): a device named after its model isn't a secret,
// and neither is one named like the pictures' own words.
// fakes are the scrubber's addresses, the only IPv4 addresses an image may hold.
func NewGuard(sec Secrets, allow []string, fakes []string) *Guard {
	g := &Guard{realIP: map[string]bool{}, fakeIP: map[string]bool{}}
	ok := map[string]bool{}
	for _, a := range allow {
		ok[strings.ToLower(strings.TrimSpace(a))] = true
	}
	for _, k := range []string{"switch", "unmanaged", "router", "ap", "server", "nas", "client", "other", "device"} {
		ok[k], ok[strings.ToLower(KindTitle(k))] = true, true
	}
	for _, t := range rackKindTitle {
		ok[strings.ToLower(t)] = true
	}
	for _, w := range ownWords {
		ok[w] = true
	}
	for _, c := range ownColors() {
		ok[c] = true
	}
	// within: s is a piece of a word that identifies nothing ("connect" of
	// "connections"), so only s as a word of its own shows it.
	within := func(s string) bool {
		for w := range ok {
			if strings.Contains(w, s) {
				return true
			}
		}
		return false
	}
	seen := map[string]bool{}
	add := func(what, s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if len(s) < 3 || ok[s] || seen[s] || reFake.MatchString(s) || (reDigits.MatchString(s) && len(s) < 6) {
			return
		}
		seen[s] = true
		n := needle{what: what, s: s}
		if len(s) <= 4 || within(s) {
			n.re = regexp.MustCompile(`(?i)(^|[^\pL\pN])` + regexp.QuoteMeta(s) + `($|[^\pL\pN])`)
		}
		g.words = append(g.words, n)
		if len(s) > 4 {
			g.words = append(g.words, needle{what: what + " (hex)", s: hex.EncodeToString([]byte(s))})
		}
	}
	for _, w := range sec.Words {
		add("a name", w)
		// "nas.example.org" as a device name: its labels are names too.
		if strings.Contains(w, ".") {
			addDomain(add, w, true)
		}
	}
	for _, s := range sec.Serials {
		add("a serial number", s)
	}
	for _, d := range sec.Domains {
		addDomain(add, d, false)
	}
	for _, m := range sec.MACs {
		n := model.MustMAC(m)
		if n == "" {
			continue
		}
		h := strings.ReplaceAll(n, ":", "")
		add("a MAC address", n)
		add("a MAC address", h)
		add("a MAC address", strings.ReplaceAll(n, ":", "-"))
		add("a MAC address", h[0:4]+"."+h[4:8]+"."+h[8:12])
	}
	for _, ip := range sec.IPs {
		if a, err := netip.ParseAddr(strings.TrimSpace(ip)); err == nil && !a.IsLoopback() && !a.IsUnspecified() {
			g.realIP[a.String()] = true
		}
	}
	for _, f := range fakes {
		g.fakeIP[f] = true
	}
	return g
}

// addDomain adds a domain and the part people register ("lab.example.org" →
// "example.org"), unless that part is a local suffix. host: d is a device's
// own name, so its first label is the device's name too ("nas" of
// "nas.example.org"); a proxied name's first label ("www", "jellyfin") isn't.
func addDomain(add func(what, s string), d string, host bool) {
	d = strings.Trim(strings.ToLower(strings.TrimSpace(d)), ".")
	d = strings.TrimPrefix(d, "*.")
	if d == "" || !strings.Contains(d, ".") {
		return
	}
	labels := strings.Split(d, ".")
	if localTLDs[labels[len(labels)-1]] {
		add("a domain", d)
		if host {
			add("a name", labels[0]) // "nas.home.arpa"
		}
		return
	}
	if _, err := netip.ParseAddr(d); err == nil {
		return // an address written as a name: the IP checks see it
	}
	add("a domain", d)
	n := 2
	if len(labels) >= 3 && len(labels[len(labels)-1]) == 2 && len(labels[len(labels)-2]) <= 3 {
		n = 3 // "example.co.uk"
	}
	if len(labels) > n {
		add("a domain", strings.Join(labels[len(labels)-n:], "."))
	}
	if host {
		add("a name", labels[0])
	}
}

var (
	reMAC  = regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:-])[0-9a-f]{2}(?:[:-][0-9a-f]{2}){4}\b|\b[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}\b`)
	reIPv4 = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	reIPv6 = regexp.MustCompile(`(?i)[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,7}`)
)

// Check lists what in b looks like an identifier: a known name, domain,
// serial, MAC or IP, any MAC-shaped string, and any IPv4 address the scrubber
// didn't hand out. Entities are decoded first, so "Bob&#39;s NAS" is found.
// Empty = safe to show.
func (g *Guard) Check(b []byte) []string {
	plain := []byte(html.UnescapeString(string(b)))
	var found []string
	for _, hay := range [][]byte{bytes.ToLower(b), bytes.ToLower(plain)} {
		for _, n := range g.words {
			if n.re != nil {
				if n.re.Match(hay) {
					found = append(found, n.what+" ("+n.s+")")
				}
				continue
			}
			if bytes.Contains(hay, []byte(n.s)) {
				found = append(found, n.what+" ("+n.s+")")
			}
		}
		for _, x := range reMAC.FindAll(hay, -1) {
			found = append(found, "a MAC address ("+string(x)+")")
		}
		for _, x := range reIPv4.FindAll(hay, -1) {
			a, err := netip.ParseAddr(string(x))
			if err != nil {
				continue
			}
			if g.realIP[a.String()] || !g.fakeIP[a.String()] {
				found = append(found, "an IP address ("+a.String()+")")
			}
		}
		for _, x := range reIPv6.FindAll(hay, -1) {
			if a, err := netip.ParseAddr(string(x)); err == nil && a.Is6() && !a.Is4In6() && g.realIP[a.String()] {
				found = append(found, "an IP address ("+a.String()+")")
			}
		}
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// ownColors are the pictures' colours, without the "#".
func ownColors() []string {
	var out []string
	for _, p := range []palette{light, dark} {
		for _, c := range []string{p.bg, p.card, p.border, p.text, p.muted, p.edge, p.up, p.down, p.warn, p.accent, p.rail, p.empty} {
			out = append(out, strings.TrimPrefix(c, "#"))
		}
	}
	for _, c := range rackKindColor {
		out = append(out, strings.TrimPrefix(c, "#"))
	}
	return out
}

// Allowed are the product words of devices: vendors, models, kinds. A
// device named after one of them is no secret.
func Allowed(ds []Device) []string {
	var out []string
	for _, d := range ds {
		for _, s := range []string{d.Vendor, d.Model} {
			if strings.TrimSpace(s) != "" {
				out = append(out, s)
				// "Ubiquiti Inc." → "ubiquiti" too.
				out = append(out, strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' })...)
			}
		}
	}
	return out
}
