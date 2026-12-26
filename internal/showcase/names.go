package showcase

import (
	"cmp"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/Bestbow35/rackward/internal/model"
)

// Lab is every identifier the store holds, and the words that identify nothing.
type Lab struct {
	Devices []LabDevice
	Own     []OwnNames // racks, pools, sources, port descriptions…: what people named, by kind
	Domains []string   // FQDNs: routes, DNS records, certificates, hostnames with a dot
	Serials []string
	IPs     []string
	MACs    []string
	// Products are names that say what something is, never whose: apps, makers,
	// models, kinds of source.
	Products []string
	// Words are ordinary words and the names of hardware models: a device named
	// like one is replaced, but the word itself gives nothing away.
	Words []string
	// Sources are Rackward's own sources, by kind: "unifi", "unifi-2".
	Sources [][2]string // name, kind
	// Labels are what Rackward calls the figures on its cards.
	Labels []string
	// Titles are the films, series, albums and books somebody asked for: noun, title.
	Titles [][2]string
}

// OwnNames are names people gave to one kind of thing, in the order they are numbered.
type OwnNames struct {
	Noun  string // "Rack" → "Rack 1"; "pool" → "pool-01"
	Names []string
}

// LabDevice is a device as its made-up name needs it.
type LabDevice struct {
	ID     string
	Names  []string // its name, hostname and what the UI shows
	Kind   string   // switch | router | ap | server | nas | unmanaged | client | other
	Guest  string   // vm | lxc | container | app; "" = a device of its own
	BMC    bool     // the management controller of another device
	Vendor string
	Model  string
	App    string // the known app a guest runs ("Radarr"): shown instead of a number
	X, Y   float64
	Placed bool // X, Y are its map position
}

// Names gives every identifier a made-up one and keeps to it: the same device
// is switch-02 on every page and in every picture until Rackward restarts.
type Names struct {
	mu    sync.Mutex
	salt  [16]byte
	devs  map[string]*fakeDevice // device ID
	named map[string]*fakeDevice // real name → the device
	real  map[string]bool        // lower case: a made-up name is never one somebody has
	own   map[string]string      // noun + NUL + real → made up
	owned map[string]string      // real → made up, whatever the noun
	count map[string]int
	ids   map[string]string // made-up device ID → real

	nets    map[[2]byte]byte // real /16 → the 10.N it becomes
	thirds  map[[2]byte]map[byte]byte
	nets6   map[[8]byte]int
	used10  map[byte]bool // 10.N the lab uses itself
	realIP  map[netip.Addr]bool
	fakeIP  map[netip.Addr]netip.Addr
	fakes   map[netip.Addr]bool
	macs    map[string]string
	realMAC map[string]bool
	serials map[string]string
	domains map[string]string // registrable domain → example.com, …

	plain   map[string]bool     // words that identify nothing
	vocab   map[string]bool     // words of the UI itself, and of hardware models
	models  map[string]bool     // "r730": hardware by its number
	labels  map[string]bool     // words of the labels on cards
	needles map[string][]needle // by first word
	titles  map[string][]needle // films and series: only looked for where a sentence is about media
	long    []string            // lower case: found inside longer words too
}

type fakeDevice struct{ name, title string }

// needle is a real name as it may appear inside a text.
type needle struct {
	real  string
	fold  bool // any case; else exactly as written (a name that is also an ordinary word)
	dev   *fakeDevice
	fake  string
	what  string
	guard bool // must never be shown: Find looks for it
}

// NewNames starts a registry. vocab are the words the UI itself shows: a
// device called "Media" isn't found in the word "Media" of a menu.
func NewNames(vocab map[string]bool) *Names {
	if vocab == nil {
		vocab = map[string]bool{}
	}
	n := &Names{devs: map[string]*fakeDevice{}, named: map[string]*fakeDevice{}, real: map[string]bool{}, own: map[string]string{}, owned: map[string]string{},
		count: map[string]int{}, ids: map[string]string{}, nets: map[[2]byte]byte{}, thirds: map[[2]byte]map[byte]byte{}, nets6: map[[8]byte]int{},
		used10: map[byte]bool{}, realIP: map[netip.Addr]bool{}, fakeIP: map[netip.Addr]netip.Addr{}, fakes: map[netip.Addr]bool{},
		macs: map[string]string{}, realMAC: map[string]bool{}, serials: map[string]string{}, domains: map[string]string{}, plain: map[string]bool{},
		vocab: vocab, needles: map[string][]needle{}, titles: map[string][]needle{}, models: map[string]bool{}, labels: map[string]bool{}}
	for _, w := range strings.Fields(labelWords) {
		n.labels[w] = true
	}
	_, _ = rand.Read(n.salt[:])
	for _, w := range strings.Fields(plainWords) {
		n.plain[w] = true
	}
	for _, t := range things {
		for _, w := range tokens(t.word + " " + t.title) {
			n.plain[w] = true
		}
	}
	return n
}

// kindWord names a device kind in made-up names ("switch-01").
func kindWord(kind string) string {
	switch kind {
	case "switch", "unmanaged":
		return "switch"
	case "router", "server", "nas", "client", "ap":
		return kind
	}
	return "device"
}

// KindTitle is a device kind as a heading ("Access point").
func KindTitle(kind string) string {
	switch kind {
	case "switch", "unmanaged":
		return "Switch"
	case "router":
		return "Router"
	case "ap":
		return "Access point"
	case "server":
		return "Server"
	case "nas":
		return "NAS"
	case "client":
		return "Client"
	}
	return "Device"
}

// things say what a client or other device is, by its model, maker or name, as
// the UI's pictures do (web/src/devicePicture.ts): "camera-02" keeps its picture.
var things = []struct {
	word, title string
	re          *regexp.Regexp
}{
	{"chime", "Chime", regexp.MustCompile(`(?i)\bchime`)},
	{"doorbell-hub", "Door hub", regexp.MustCompile(`(?i)door(bell)?[-_ ]?hub|\bUA[- ](hub|gate|ultra)|access hub`)},
	{"doorbell", "Doorbell", regexp.MustCompile(`(?i)doorbell|G\d pro entry|video[-_ ]?door`)},
	{"thermostat", "Thermostat", regexp.MustCompile(`(?i)thermostat|ecobee|honeywell lyric|\btado`)},
	{"printer", "Printer", regexp.MustCompile(`(?i)printer|laserjet|officejet|deskjet|ecotank|pixma|\b(MFC|DCP)-|\bHL-L?\d`)},
	{"pdu", "PDU", regexp.MustCompile(`(?i)\bpdu\b|\bAP[78]\d{3}\b`)},
	{"ups", "UPS", regexp.MustCompile(`(?i)\bups\b|smart-ups|back-ups|powerwalker|american power conversion|cyber ?power`)},
	{"dimmer", "Light switch", regexp.MustCompile(`(?i)dimmer|light[-_ ]?switch|\b[KH]S2\d\d|\bS5\d\dD?\b|caseta`)},
	{"smart-plug", "Smart plug", regexp.MustCompile(`(?i)\bplugs?\b|smart[-_ ]?plug|\bSNPL-|\bSHPLG|\bHS1\d\d|\bKP1\d\d|\bEP\d\d\b`)},
	{"tablet", "Tablet", regexp.MustCompile(`(?i)\bipad|\btablet|galaxy[-_ ]tab|\bSM-[TX]\d`)},
	{"phone", "Phone", regexp.MustCompile(`(?i)\biphone|smartphone|galaxy[-_ ](s|a|z|note|fold|flip)|\bpixel[-_ ]?\d|\bS2\d[-_ ](ultra|plus|fe)|\bSM-[AFGNS]\d|oneplus`)},
	{"tv", "TV", regexp.MustCompile(`(?i)\btv\b|(apple|android|google|fire)[-_ ]?tv|\broku|chromecast|bravia|firestick|\bhtpc|vizio|webos`)},
	{"speaker", "Speaker", regexp.MustCompile(`(?i)speaker|soundbar|sonos|homepod|echo[-_ ](dot|show|studio|pop)|\bRX-[VA]\d|\bAVR-|\bHEOS|\bbose\b|\bdenon\b|marantz`)},
	{"laptop", "Computer", regexp.MustCompile(`(?i)macbook|\bimac|laptop|desktop|notebook|thinkpad|workstation|\bpc\b`)},
	{"camera", "Camera", regexp.MustCompile(`(?i)^(UVC[- ])?(G\d|AI)[- ](pro|bullet|dome|turret|instant|flex|micro|ptz|360|dslr|theta|lpr)|\bcam(era)?s?\b|ipcam|webcam|reolink|hikvision|dahua|amcrest|foscam|ezviz|lorex|axis communications`)},
	{"car", "Car", regexp.MustCompile(`(?i)\b(tesla|rivian|lucid motors|polestar)\b`)},
}

// what is the word and the title a device is numbered under.
func (d *LabDevice) what() (string, string) {
	if d.BMC {
		return "bmc", "Management controller"
	}
	guest := d.Guest
	switch d.Kind {
	case "router", "switch", "nas", "ap":
		guest = "" // a router that happens to be a VM
	}
	switch guest {
	case "vm":
		return "vm", "VM"
	case "lxc", "container":
		return "container", "Container"
	case "app":
		return "app", "App"
	}
	if d.Kind == "client" || d.Kind == "other" {
		for _, s := range append([]string{d.Model}, append(slices.Clone(d.Names), d.Vendor)...) {
			for _, t := range things {
				if s != "" && t.re.MatchString(s) {
					return t.word, t.title
				}
			}
		}
	}
	return kindWord(d.Kind), KindTitle(d.Kind)
}

// Learn takes in the lab as it is now. Names given before stay.
func (n *Names) Learn(l Lab) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, p := range l.Products {
		for _, w := range tokens(p) {
			n.plain[w] = true
		}
		n.plain[squash(p)] = true
	}
	for _, d := range l.Devices {
		for _, s := range append([]string{d.Vendor}, d.Model) {
			if s != "" {
				n.plain[squash(s)] = true
			}
		}
		for _, s := range d.Names {
			n.real[strings.ToLower(strings.TrimSpace(s))] = true
		}
	}
	for _, w := range l.Words {
		for _, t := range tokens(w) {
			n.vocab[t] = true
			if len(t) >= 4 && strings.ContainsAny(t, "0123456789") && !digits(t) {
				n.models[t] = true
			}
		}
	}
	for _, w := range l.Labels {
		for _, t := range tokens(w) {
			n.labels[t] = true
		}
	}
	for _, ip := range l.IPs {
		n.knowIP(ip)
	}
	ds := slices.Clone(l.Devices)
	slices.SortStableFunc(ds, func(a, b LabDevice) int {
		return cmp.Or(boolCmp(b.Placed, a.Placed), cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X), cmp.Compare(a.ID, b.ID))
	})
	for i := range ds {
		n.learnDevice(&ds[i])
	}
	// Names before hostnames: two devices can report the same hostname.
	for first := range 2 {
		for i := range ds {
			for j, s := range ds[i].Names {
				if min(j, 1) == first {
					n.nameDevice(&ds[i], s)
				}
			}
		}
	}
	for _, s := range l.Sources {
		n.learnSource(s[0], s[1])
	}
	for _, t := range l.Titles {
		n.title(t[0], t[1])
	}
	for _, o := range l.Own {
		for _, s := range o.Names {
			n.name(o.Noun, s, true)
		}
	}
	for _, d := range l.Domains {
		n.learnDomain(d)
	}
	for _, s := range l.Serials {
		n.serial(s)
	}
	for _, m := range l.MACs {
		n.realMAC[model.MustMAC(m)] = true
	}
	for _, m := range l.MACs {
		n.mac(m)
	}
}

func boolCmp(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

func (n *Names) learnDevice(d *LabDevice) {
	f := n.devs[d.ID]
	if f == nil {
		word, title := d.what()
		f = &fakeDevice{title: title}
		if d.App != "" {
			f.name, f.title = strings.ToLower(strings.ReplaceAll(d.App, " ", "-")), d.App
		} else {
			f.name = n.next(word)
		}
		n.devs[d.ID] = f
		n.ids[n.id(d.ID)] = d.ID
	}
}

func (n *Names) nameDevice(d *LabDevice, s string) {
	f := n.devs[d.ID]
	if s = strings.TrimSpace(s); s == "" || n.named[s] != nil {
		return
	}
	if _, err := netip.ParseAddr(s); err == nil || model.MustMAC(s) != "" {
		n.named[s] = f // shown by its address for want of a name
		return
	}
	if d.App != "" && n.isPlain(s) {
		n.named[s] = &fakeDevice{name: s, title: d.App} // "radarr" says what it is, not whose
		return
	}
	n.named[s] = f
	n.needle(needle{real: s, dev: f, what: "a name"})
	if host, rest, ok := strings.Cut(s, "."); ok && host != "" {
		if n.named[host] == nil {
			n.named[host] = f
			n.needle(needle{real: host, dev: f, what: "a name"})
		}
		n.learnDomain(rest)
	}
}

func (n *Names) learnSource(name, kind string) {
	k := "source\x00" + name
	if n.own[k] != "" || name == "" {
		return
	}
	f := name
	if name != kind {
		n.count["source "+kind]++
		if f = kind; n.count["source "+kind] > 1 {
			f = fmt.Sprintf("%s-%d", kind, n.count["source "+kind])
		}
		if n.named[name] == nil && !n.isPlain(name) {
			n.needle(needle{real: name, fake: f, what: "a name"})
		}
	}
	n.own[k] = f
}

// hardware is the model number in a device's own name ("pve-r730" → "r730"): the
// racks draw a device by it when it reports no model.
func (n *Names) hardware(s string) string {
	for _, t := range tokens(s) {
		if n.models[t] {
			return t
		}
	}
	return ""
}

// next is the next free made-up name: "switch-03", "Rack 2".
func (n *Names) next(noun string) string {
	for {
		n.count[noun]++
		f := fmt.Sprintf("%s-%02d", noun, n.count[noun])
		if unicode.IsUpper([]rune(noun)[0]) {
			f = fmt.Sprintf("%s %d", noun, n.count[noun])
		}
		if !n.real[strings.ToLower(f)] {
			return f
		}
	}
}

// needle adds a name to what texts are searched for.
func (n *Names) needle(x needle) {
	x.real = strings.TrimFunc(x.real, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	ts := tokens(x.real)
	if len(ts) == 0 || len(x.real) < 2 || digits(x.real) && len(x.real) < 6 {
		return
	}
	x.guard = n.distinctive(x.real)
	x.fold = x.guard
	addNeedle(n.needles, ts[0], x)
	if low := strings.ToLower(x.real); x.guard && len(low) >= 6 {
		n.long = append(n.long, low)
	}
}

func addNeedle(m map[string][]needle, k string, x needle) {
	m[k] = append(m[k], x)
	slices.SortStableFunc(m[k], func(a, b needle) int { return len(b.real) - len(a.real) })
}

// distinctive: the name points at this lab, wherever it shows. Ordinary words
// and product names don't.
func (n *Names) distinctive(s string) bool {
	return len(s) >= 3 && !n.isPlain(s) && slices.ContainsFunc(tokens(s), func(t string) bool { return !n.vocab[t] && !n.isPlain(t) && !digits(t) })
}

// isPlain: every word of s says what something is, none says whose.
func (n *Names) isPlain(s string) bool {
	if n.plain[squash(s)] {
		return true
	}
	word := false
	for _, t := range tokens(s) {
		if digits(t) && len(t) <= 4 {
			continue
		}
		if !n.plain[t] && !n.plain[strings.TrimRight(t, "0123456789")] {
			return false
		}
		word = true
	}
	return word
}

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// tokens are the words of s, lower case.
func tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !wordRune(r) })
}

// squash is s without case, spaces and punctuation: "nginx-proxy-manager" is "Nginx Proxy Manager".
func squash(s string) string { return strings.Join(tokens(s), "") }

// maxOwn bounds what is remembered of names that come and go (film titles, folders).
const maxOwn = 50000

// name is the made-up name of something people named; words that identify
// nothing stay. text: also replace it where a text mentions it.
func (n *Names) name(noun, real string, text bool) string {
	if real = strings.TrimSpace(real); real == "" || noun != "Rack" && n.isPlain(real) {
		return real
	}
	return n.number(noun, real, text)
}

// Rack is the made-up name of a rack ("Rack 2").
func (n *Names) Rack(real string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.name("Rack", real, true)
}

func (n *Names) number(noun, real string, text bool) string {
	k := noun + "\x00" + real
	if f, ok := n.own[k]; ok {
		return f
	}
	if len(n.own) > maxOwn {
		clear(n.own)
	}
	f := n.next(noun)
	n.own[k] = f
	if text && !n.isPlain(real) {
		n.owned[real] = f
		if n.named[real] == nil {
			n.needle(needle{real: real, fake: f, what: "a name"})
		}
	}
	return f
}

// title is the made-up name of a film ("Movie 3") or a series; texts about media name them too.
func (n *Names) title(noun, real string) string {
	real = strings.TrimSpace(real)
	for _, x := range titleNouns {
		if f, ok := n.own[x+"\x00"+real]; ok {
			return f
		}
	}
	f := n.number(noun, real, false)
	if ts := tokens(real); len(ts) > 0 {
		addNeedle(n.titles, ts[0], needle{real: strings.TrimLeftFunc(real, func(r rune) bool { return !wordRune(r) }), fake: f})
	}
	return f
}

var titleNouns = []string{"Movie", "Series", "Album", "Book", "Title"}

// --- IDs ---

var reID = regexp.MustCompile(`\b(dev|lnk)_[0-9a-zA-Z]+\b`)

// id replaces an inventory ID: a real one is a hash that a known MAC or serial could be tried against.
func (n *Names) id(s string) string {
	return reID.ReplaceAllStringFunc(s, func(x string) string {
		f := x[:4] + n.hash(x)
		if x[:4] == "dev_" {
			n.ids[f] = x
		}
		return f
	})
}

func (n *Names) hash(s string) string {
	m := hmac.New(sha256.New, n.salt[:])
	m.Write([]byte(s))
	return hex.EncodeToString(m.Sum(nil)[:6])
}

// RealID is the device ID behind a made-up one ("" = never handed out).
func (n *Names) RealID(fake string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.ids[fake]
}

// --- addresses ---

func (n *Names) knowIP(s string) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || !nameable(a) {
		return
	}
	a = a.Unmap()
	n.realIP[a] = true
	if b := a.AsSlice(); a.Is4() && b[0] == 10 {
		n.used10[b[1]] = true
	}
}

// nameable: an address that says something about a lab (not a loopback, a mask, multicast).
func nameable(a netip.Addr) bool {
	a = a.Unmap()
	return !a.IsLoopback() && !a.IsUnspecified() && !a.IsMulticast() && (!a.Is4() || a.As4()[0] < 240)
}

// ip is the made-up address for a: a 10.x address with the real grouping (one
// network stays one network, the last number stays), a documentation address
// for a public one.
func (n *Names) ip(a netip.Addr) netip.Addr {
	a = a.Unmap().WithZone("")
	if !nameable(a) || n.fakes[a] && !n.realIP[a] {
		return a
	}
	if f, ok := n.fakeIP[a]; ok {
		return f
	}
	n.realIP[a] = true
	var f netip.Addr
	switch {
	case a.Is6():
		b := a.As16()
		net := [8]byte(b[:8])
		x, ok := n.nets6[net]
		if !ok {
			x = len(n.nets6) + 1
			n.nets6[net] = x
		}
		o := [16]byte{0x20, 0x01, 0x0d, 0xb8, 6: byte(x >> 8), 7: byte(x)} //nolint:gosec // a counter's bytes
		if [8]byte(b[8:]) != [8]byte{} {
			o[14], o[15] = byte(len(n.fakeIP)>>8), byte(len(n.fakeIP)) //nolint:gosec // wraps on purpose
		}
		f = netip.AddrFrom16(o)
	case !a.IsPrivate() && !a.IsLinkLocalUnicast() && !netip.MustParsePrefix("100.64.0.0/10").Contains(a):
		f = netip.AddrFrom4([4]byte{203, 0, 113, a.As4()[3]})
	default:
		b := a.As4()
		net := [2]byte{b[0], b[1]}
		x, ok := n.nets[net]
		if !ok {
			for n.used10[x] && x < 255 {
				x++
			}
			n.used10[x] = true
			n.nets[net], n.thirds[net] = x, map[byte]byte{}
		}
		th, ok := n.thirds[net][b[2]]
		if !ok {
			th = byte(len(n.thirds[net])) //nolint:gosec // at most 256 of them
			n.thirds[net][b[2]] = th
		}
		f = netip.AddrFrom4([4]byte{10, x, th, b[3]})
	}
	n.fakeIP[a], n.fakes[f] = f, true
	return f
}

const fakeMAC = "02:00:00:"

func (n *Names) mac(s string) string {
	m := model.MustMAC(s)
	if m == "" || strings.HasPrefix(m, "00:00:00:00:00") || strings.HasPrefix(m, "ff:ff:ff:ff:ff") {
		return s
	}
	if f, ok := n.macs[m]; ok {
		return f
	}
	for i := len(n.macs) + 1; ; i++ {
		f := fmt.Sprintf("%s%02x:%02x:%02x", fakeMAC, byte(i>>16), byte(i>>8), byte(i)) //nolint:gosec // a counter's bytes
		if n.realMAC[f] || n.macs[f] != "" {
			continue // somebody has it, or it is taken
		}
		n.macs[m], n.macs[f] = f, f
		return f
	}
}

func (n *Names) serial(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if f, ok := n.serials[s]; ok {
		return f
	}
	f := fmt.Sprintf("SN%06d", len(n.serials)+1)
	n.serials[s] = f
	if len(s) >= 5 && !n.isPlain(s) {
		n.needle(needle{real: s, fake: f, what: "a serial number"})
	}
	return f
}

// --- domains ---

// localTLDs are suffixes that name no one's domain.
var localTLDs = map[string]bool{"local": true, "lan": true, "home": true, "internal": true, "localdomain": true,
	"arpa": true, "intranet": true, "corp": true, "private": true, "test": true, "example": true, "invalid": true,
	"localhost": true, "box": true, "router": true}

// exampleDomains belong to nobody (RFC 2606).
var exampleDomains = []string{"example.com", "example.net", "example.org"}

// splitDomain cuts a name into its first labels and the part people register.
func splitDomain(d string) (sub []string, reg string) {
	labels := strings.Split(d, ".")
	k := 2
	if len(labels) >= 3 && len(labels[len(labels)-1]) == 2 && len(labels[len(labels)-2]) <= 3 {
		k = 3 // "example.co.uk"
	}
	k = min(k, len(labels))
	return labels[:len(labels)-k], strings.Join(labels[len(labels)-k:], ".")
}

func cleanDomain(d string) string {
	return strings.TrimPrefix(strings.Trim(strings.ToLower(strings.TrimSpace(d)), "."), "*.")
}

func (n *Names) learnDomain(d string) {
	d = cleanDomain(d)
	if d == "" || !strings.Contains(d, ".") {
		return
	}
	if _, err := netip.ParseAddr(d); err == nil {
		return
	}
	n.domain(d)
}

// domain is a made-up name for a host: "radarr.example.com". A product's first
// label stays, another becomes "site-01".
func (n *Names) domain(d string) string {
	wild := strings.HasPrefix(strings.TrimSpace(d), "*.")
	d = cleanDomain(d)
	labels := strings.Split(d, ".")
	if len(labels) < 2 {
		if f := n.named[d]; f != nil {
			return f.name
		}
		return n.name("host", d, false)
	}
	var out []string
	if last := labels[len(labels)-1]; localTLDs[last] {
		for i, l := range labels[:len(labels)-1] {
			if l == "home" && i == len(labels)-2 {
				out = append(out, l) // home.arpa
				continue
			}
			out = append(out, n.label(l))
		}
		out = append(out, last)
	} else {
		sub, reg := splitDomain(d)
		f, ok := n.domains[reg]
		if !ok {
			if f = reg; !slices.Contains(exampleDomains, reg) { // else it is one already
				switch i := len(n.domains); {
				case i < len(exampleDomains):
					f = exampleDomains[i]
				default:
					f = "example-" + strconv.Itoa(i+1) + ".com"
				}
				n.needle(needle{real: reg, fake: f, what: "a domain"})
			}
			n.domains[reg] = f
		}
		for _, l := range sub {
			out = append(out, n.label(l))
		}
		out = append(out, f)
	}
	s := strings.Join(out, ".")
	if wild {
		s = "*." + s
	}
	return s
}

func (n *Names) label(l string) string {
	if f := n.named[l]; f != nil {
		return f.name
	}
	return n.name("site", l, false)
}

// --- texts ---

var (
	reMAC   = regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:-])[0-9a-f]{2}(?:[:-][0-9a-f]{2}){4}\b|\b[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}\b`)
	reIPv4  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	reIPv6  = regexp.MustCompile(`(?i)\b[0-9a-f]{1,4}(?::[0-9a-f]{0,4}){2,7}(?:%\w+)?|::[0-9a-f]{1,4}\b`)
	reURL   = regexp.MustCompile(`\b[a-z][a-z0-9+.-]*://[^\s"'<>()]+`)
	reEmail = regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+\w`)
)

// Masked stands for something that is left out.
const Masked = "•••"

// hides reports an IPv4 address that must not be shown: a private one, or a public one the lab uses.
func (n *Names) hides(a netip.Addr) bool {
	return nameable(a) && (n.realIP[a] || a.IsPrivate())
}

// text rewrites every identifier in a sentence.
func (n *Names) text(s string, o Options) string {
	if s == "" {
		return s
	}
	s = n.id(s)
	s = reURL.ReplaceAllStringFunc(s, n.host)
	s = reEmail.ReplaceAllString(s, "someone@example.com")
	s = reMAC.ReplaceAllStringFunc(s, n.mac)
	addr := func(x string) string {
		a, err := netip.ParseAddr(x)
		if err != nil || !nameable(a) || (!a.Is6() && !n.hides(a)) {
			return x
		}
		if !o.Addresses {
			return Masked
		}
		return n.ip(a).String()
	}
	s = reIPv4.ReplaceAllStringFunc(s, addr)
	if strings.Count(s, ":") >= 2 {
		s = reIPv6.ReplaceAllStringFunc(s, addr)
	}
	return n.swap(n.needles, s, o)
}

// host cuts a web address in a sentence down to its host, with a made-up
// domain; an IP address is left to text.
func (n *Names) host(u string) string {
	scheme, rest, _ := strings.Cut(u, "://")
	h, path, cut := strings.Cut(rest, "/")
	h = h[strings.LastIndex(h, "@")+1:]
	name, port, has := strings.Cut(h, ":")
	end := ""
	if !cut {
		name = strings.TrimRight(name, ".,;")
	} else if path != "" {
		end = u[len(strings.TrimRight(u, ".,;:")):]
	}
	if _, err := netip.ParseAddr(name); err != nil && strings.Contains(name, ".") {
		name = n.domain(name)
	}
	if has {
		name += ":" + port
	}
	if cut {
		name += "/"
	}
	return scheme + "://" + name + end
}

// swap replaces the names n knows, whole words only.
func (n *Names) swap(m map[string][]needle, s string, o Options) string {
	var b strings.Builder
	last := 0
	n.scan(m, s, func(from, to int, x *needle) {
		b.WriteString(s[last:from])
		b.WriteString(x.shown(o))
		last = to
	})
	if last == 0 {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

func (x *needle) shown(o Options) string {
	if x.dev == nil {
		return x.fake
	}
	return x.dev.shown(o)
}

func (f *fakeDevice) shown(o Options) string {
	if o.HideNames {
		return f.title
	}
	return f.name
}

// scan calls hit for every known name in s, the longest at each word.
func (n *Names) scan(m map[string][]needle, s string, hit func(from, to int, x *needle)) {
	prev := ' '
	for i := 0; i < len(s); {
		r, size := rune(s[i]), 1
		if r >= 0x80 {
			for _, q := range s[i:] {
				r = q
				break
			}
			size = len(string(r))
		}
		if !wordRune(r) || wordRune(prev) {
			prev = r
			i += size
			continue
		}
		j := i
		for _, q := range s[i:] {
			if !wordRune(q) {
				break
			}
			j += len(string(q))
		}
		var best *needle
		ns := m[strings.ToLower(s[i:j])]
		for k := range ns {
			x := &ns[k]
			end := i + len(x.real)
			if best != nil && len(x.real) < len(best.real) {
				break
			}
			if end > len(s) || (s[i:end] != x.real && (!x.fold || best != nil || !strings.EqualFold(s[i:end], x.real))) {
				continue
			}
			if after := []rune(s[end:min(len(s), end+4)]); len(after) > 0 && wordRune(after[0]) {
				continue
			}
			best = x
			if s[i:end] == x.real {
				break // spelled exactly like it: "Fern" and "fern" can be two devices
			}
		}
		if best != nil {
			end := i + len(best.real)
			hit(i, end, best)
			i = end
		} else {
			i = j
		}
		prev = 'x'
	}
}

// Find lists what in s identifies the lab: a name, domain or serial that isn't
// an ordinary word, a private or known address, any MAC but the made-up ones.
// Empty = safe to show.
func (n *Names) Find(s string) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.find(s, true)
}

func (n *Names) find(s string, inside bool) []string {
	var out []string
	n.scan(n.needles, s, func(from, to int, x *needle) {
		if x.guard {
			out = append(out, x.what+" ("+s[from:to]+")")
		}
	})
	for _, m := range reMAC.FindAllString(s, -1) {
		if norm := model.MustMAC(m); norm != "" && (n.realMAC[norm] || !strings.HasPrefix(norm, fakeMAC)) && !strings.HasPrefix(norm, "ff:ff:ff") && !strings.HasPrefix(norm, "00:00:00:00") {
			out = append(out, "a MAC address ("+m+")")
		}
	}
	for _, x := range reIPv4.FindAllString(s, -1) {
		if a, err := netip.ParseAddr(x); err == nil && n.hides(a) && !n.fakes[a] {
			out = append(out, "an IP address ("+x+")")
		}
	}
	if strings.Count(s, ":") >= 2 {
		for _, x := range reIPv6.FindAllString(s, -1) {
			if a, err := netip.ParseAddr(x); err == nil && n.realIP[a.Unmap().WithZone("")] && !n.fakes[a] {
				out = append(out, "an IP address ("+x+")")
			}
		}
	}
	if inside {
		low := strings.ToLower(s)
		for _, l := range n.long {
			if strings.Contains(low, l) {
				out = append(out, "a name ("+l+")")
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
