package showcase

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Options say how a picture is drawn.
type Options struct {
	HideNames bool   // no made-up names either: "Switch", "Server"
	Models    bool   // show makers and models
	Addresses bool   // show made-up addresses; off = left out
	Titles    bool   // show the real names of films, series and albums
	Dark      bool   // the stats card in dark
	Title     string // the stats card's heading
}

// Cleaned is an answer that is safe to show.
type Cleaned struct {
	Body []byte
	// Undecided are the fields without a rule, as "route: path": they were left out.
	Undecided []string
}

// Clean rewrites one of the API's answers (route as in rules.go: "topology")
// so that nothing in it identifies the lab: every text goes through its
// field's rule, and is then searched once more for everything n knows.
func (n *Names) Clean(route string, body []byte, o Options) (Cleaned, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any_
	if err := dec.Decode(&v); err != nil {
		return Cleaned{}, err
	}
	// A map zone can describe a private location. Leave the entire tree out
	// of public pictures, including its membership and geometry.
	if route == "topology" {
		if top, ok := v.(map[string]any_); ok {
			delete(top, "zones")
			delete(top, "zone_positions")
			delete(top, "no_zone")
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if route == "ipam" || route == "exposure" {
		o.Addresses = true // these pages are about addresses: made-up ones, always
	}
	c := &cleaner{n: n, o: o, route: route, undecided: map[string]bool{}}
	// Twice: the first round learns the names this answer brings, so the second
	// also finds them in its sentences.
	c.walk(v, nil, nil)
	clear(c.undecided)
	out, err := encode(c.walk(v, nil, nil))
	if err != nil {
		return Cleaned{}, err
	}
	low := strings.ToLower(string(out))
	if slices.ContainsFunc(n.long, func(l string) bool { return strings.Contains(low, l) }) {
		c.inside = true
		if out, err = encode(c.walk(v, nil, nil)); err != nil {
			return Cleaned{}, err
		}
	}
	und := make([]string, 0, len(c.undecided))
	for u := range c.undecided {
		und = append(und, u)
	}
	slices.Sort(und)
	return Cleaned{Body: out, Undecided: und}, nil
}

func encode(v any_) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	err := e.Encode(v)
	return b.Bytes(), err
}

type any_ = interface{}

type cleaner struct {
	n         *Names
	o         Options
	route     string
	inside    bool // also look for names inside longer words
	undecided map[string]bool
}

// gatewayNames are what people called their cluster's Gateways, in "Gateway internal + external on k3s" (decision 0192).
var gatewayNames = regexp.MustCompile(`^Gateway \S+(?: \+ \S+)*( on .*)?$`)

var reKey = regexp.MustCompile(`^[a-z0-9_]+$`)

func (c *cleaner) walk(v any_, path []string, parent map[string]any_) any_ {
	switch x := v.(type) {
	case map[string]any_:
		out := make(map[string]any_, len(x))
		for k, y := range x {
			out[c.field(k)] = c.walk(y, append(path[:len(path):len(path)], k), x)
		}
		if s, ok := x["name"].(string); ok && c.o.Models && x["kind"] != nil && c.rule(append(path[:len(path):len(path)], "name")).is == isName {
			if h := c.n.hardware(s); h != "" {
				out["hardware"] = h
			}
		}
		return out
	case []any_:
		out := make([]any_, len(x))
		for i, y := range x {
			out[i] = c.walk(y, path, parent)
		}
		return out
	case string:
		if x == "" || len(path) == 0 {
			return ""
		}
		if k := path[len(path)-1]; k == "proxy_label" || k == "label" && parent["kind"] == "proxy" {
			x = gatewayNames.ReplaceAllString(x, "Gateway$1")
		}
		return c.check(c.apply(c.rule(path), x, path, parent))
	case json.Number:
		if len(path) > 0 && zeroed[path[len(path)-1]] {
			return 0
		}
	}
	return v
}

// field is an object's key: a field's own name, or an identifier used as a key.
func (c *cleaner) field(k string) string {
	if reKey.MatchString(k) && !reID.MatchString(k) && c.n.owned[k] == "" && len(c.n.find(k, false)) == 0 {
		return k
	}
	if reID.MatchString(k) {
		return c.n.id(k)
	}
	if c.n.isPlain(k) {
		return k
	}
	return c.key(k)
}

// check is the last look at every text: what still identifies the lab goes.
func (c *cleaner) check(s string) string {
	if len(c.n.find(s, c.inside)) == 0 {
		return s
	}
	if s = c.n.text(s, c.o); len(c.n.find(s, c.inside)) == 0 {
		return s
	}
	return Masked
}

func (c *cleaner) rule(path []string) rule {
	k := path[len(path)-1]
	two := k
	if len(path) > 1 {
		two = path[len(path)-2] + "." + k
	}
	if open[c.route] {
		return rKeep
	}
	for _, q := range []string{c.route + ":" + two, two, c.route + ":" + k, k} {
		if r, ok := rules[q]; ok {
			return r
		}
	}
	if c.route == "racks" && len(path) > 1 && path[len(path)-2] == "parts" {
		return rKeep // slot → part, both from the gear library
	}
	c.undecided[c.route+": "+strings.Join(path, ".")] = true
	return rDrop
}

func (c *cleaner) apply(r rule, s string, path []string, parent map[string]any_) string {
	n := c.n
	str := func(k string) string { x, _ := parent[k].(string); return x }
	switch r.is {
	case isDrop:
		return ""
	case isKeep:
		if k := path[len(path)-1]; open[c.route] && (k == "name" || k == "model" || k == "brand") && strings.HasPrefix(str("id"), "my/") {
			return "Own model" // drawn by the user, named by them
		}
		return s
	case isModel:
		if !c.o.Models {
			return ""
		}
		return s
	case isName:
		if d := str("device_name"); d != "" && path[len(path)-1] == "hostname" && n.named[s] == nil {
			s = d // a DHCP lease under another name than the device's own
		}
		return c.device(s)
	case isOwn:
		if path[len(path)-1] == "name" && str("app_name") != "" {
			return str("app_name") // a card on Home, by the app it opens
		}
		if host, port, ok := strings.Cut(s, " · :"); ok && digits(port) {
			return c.device(host) + " · :" + port // a card on Home with no app: its device and port
		}
		if f := n.own[r.noun+"\x00"+s]; f != "" {
			return f
		}
		if f := n.named[s]; f != nil && (!n.isPlain(s) || r.noun == "Item" || r.noun == "UPS") {
			return f.shown(c.o)
		}
		if r.noun == "Service" && reProto.MatchString(s) {
			return s
		}
		return n.name(r.noun, s, true)
	case isText:
		if str("category") == "app_message" && path[len(path)-1] == "text" {
			return saidText
		}
		if !c.o.Titles && slices.ContainsFunc([]string{"category", "kind", "rule", "key", "subject", "cause"}, func(k string) bool {
			x := str(k)
			return x == "stalled" || strings.Contains(x, "request")
		}) {
			s = n.swap(n.titles, s, c.o)
		}
		return n.text(s, c.o)
	case isLead:
		s, _, _ = strings.Cut(s, ": ")
		if !c.ordinary(s) {
			return saidText
		}
		return n.text(s, c.o)
	case isSaid:
		return saidText
	case isAddr:
		return c.addr(s)
	case isMac:
		return n.mac(s)
	case isSerial:
		return n.serial(s)
	case isLink:
		return c.url(s, true)
	case isPlace:
		if strings.HasPrefix(s, "_") {
			return s
		}
		return c.url(s, c.o.Addresses)
	case isHost:
		return n.domain(s)
	case isId:
		return c.id(s)
	case isKey:
		return c.key(s)
	case isPort:
		return c.port(s)
	case isPath:
		return c.path(s)
	case isTitle:
		return c.title(s, strings.ToLower(str("type")+str("tone")+str("kind")+strings.Join(path, ".")+str("app")))
	case isValue:
		return c.value(s)
	case isIcon:
		if strings.HasPrefix(s, "/api/home/icons/bundled/") || (!strings.ContainsAny(s, "/:.") && n.isPlain(s)) {
			return s
		}
		return ""
	case isInHere:
		if h, _, _ := strings.Cut(s, "?"); strings.HasPrefix(h, "#/") && !strings.Contains(h, "dev_") {
			return h
		}
		return "#/"
	case isFixed:
		return r.noun
	case isRackU:
		a, b, ok := strings.Cut(s, " · ")
		if f := n.own["Room\x00"+a]; f != "" {
			return f // gear in a room: where in it is what somebody typed
		}
		if !ok {
			return n.name(r.noun, s, false)
		}
		return n.name("Rack", a, false) + " · " + c.check(n.text(b, c.o))
	case isLabel:
		if _, city, ok := strings.Cut(str("zone"), "/"); ok && strings.EqualFold(strings.ReplaceAll(city, "_", " "), s) {
			return s // a clock named after its zone
		}
		if t := n.text(s, c.o); t != s {
			return t // "<pool> used"
		}
		if !slices.ContainsFunc(tokens(s), func(t string) bool { return !n.labels[t] && !valueSet[t] && !n.plain[t] && !digits(t) }) {
			return s
		}
		return n.name("Value", s, false)
	case isImage:
		s, _, _ = strings.Cut(s, "@")
		img, tag, has := strings.Cut(s[strings.LastIndex(s, "/")+1:], ":")
		if img = n.name("image", img, true); has {
			img += ":" + tag
		}
		return img
	case isAny:
		switch k := str("kind"); {
		case k == "cert":
			return n.domain(s)
		case k == "disk" && !reDisk.MatchString(s):
			return n.name("disk", s, true)
		case k == "backup" && !n.isPlain(s):
			return n.name("job", s, true)
		}
		return c.any(s)
	}
	return ""
}

// saidText stands for another program's words: they can name anything.
const saidText = "A message from the app"

var (
	reDisk  = regexp.MustCompile(`^(/dev/)?(sd[a-z]+|nvme\d+(n\d+)?|da\d+|ada\d+|vd[a-z]+|hd[a-z]+|disk ?\d+|slot ?\d+|bay ?\d+)$`)
	reProto = regexp.MustCompile(`^[A-Z0-9/+-]+( :\d+)?$`)
	reTime  = regexp.MustCompile(`^\d{4}-\d\d-\d\d`)
)

// ordinary: a sentence that names nothing. A capital inside it, a slash or a
// name with dots in it may be a file or a title.
func (c *cleaner) ordinary(s string) bool {
	start := true
	for _, w := range strings.Fields(s) {
		if strings.ContainsAny(w, `/\_"[`) || strings.Count(strings.Trim(w, ".,()"), ".") > 0 {
			return false
		}
		ts := tokens(w)
		if first := strings.TrimLeft(w, "('"); !start && first != "" && first[0] >= 'A' && first[0] <= 'Z' &&
			slices.ContainsFunc(ts, func(t string) bool { return !c.n.plain[t] && !valueSet[t] }) {
			return false
		}
		start = strings.HasSuffix(w, ".")
	}
	return true
}

func (c *cleaner) device(s string) string {
	if f := c.n.named[strings.TrimSpace(s)]; f != nil {
		return f.shown(c.o)
	}
	if f := c.n.own["source\x00"+s]; f != "" {
		return f // a card can go by the source it comes from
	}
	if c.n.isPlain(s) {
		return s
	}
	if a, err := netip.ParseAddr(s); err == nil {
		return c.address(a)
	}
	if c.o.HideNames {
		return "Device"
	}
	if strings.Contains(s, ".") {
		return c.n.domain(s)
	}
	return c.n.name("device", s, true)
}

func (c *cleaner) address(a netip.Addr) string {
	if !nameable(a) {
		return a.String()
	}
	if !c.o.Addresses {
		return ""
	}
	return c.n.ip(a).String()
}

func (c *cleaner) addr(s string) string {
	if a, err := netip.ParseAddr(s); err == nil {
		return c.address(a)
	}
	if p, err := netip.ParsePrefix(s); err == nil {
		if !c.o.Addresses {
			return ""
		}
		return netip.PrefixFrom(c.n.ip(p.Addr()), p.Bits()).String()
	}
	if h, p, ok := strings.Cut(s, "#"); ok { // dnsmasq's "127.0.0.1#5335"
		if a, err := netip.ParseAddr(h); err == nil {
			return c.address(a) + "#" + p
		}
	}
	return c.url(s, c.o.Addresses)
}

// url is an address of a page or a service: scheme, made-up host and port,
// never what comes after them. show off = the host is left out too.
func (c *cleaner) url(s string, show bool) string {
	scheme, rest, ok := strings.Cut(s, "://")
	if !ok {
		scheme, rest = "", s
	}
	rest, _, _ = strings.Cut(rest, "/")
	if i := strings.LastIndex(rest, "@"); i >= 0 {
		rest = rest[i+1:]
	}
	h, p := rest, ""
	if u, err := url.Parse("x://" + rest); err == nil {
		h, p = u.Hostname(), u.Port()
	}
	if a, err := netip.ParseAddr(h); err == nil {
		if h = Masked; show || !nameable(a) {
			h = c.n.ip(a).String()
			if a.Is6() && !a.Is4In6() {
				h = "[" + h + "]"
			}
		}
	} else {
		h = c.n.domain(h)
	}
	if p != "" {
		h += ":" + p
	}
	if scheme == "" {
		return h
	}
	return scheme + "://" + h + "/"
}

func (c *cleaner) id(s string) string {
	if reID.MatchString(s) || digits(s) || c.n.isPlain(s) {
		return c.n.id(s)
	}
	return c.key(s)
}

var reSeg = regexp.MustCompile(`[^:|/\s]+`)

// keyWords are the parts of keys the UI looks at.
var keyWords = map[string]bool{"source": true, "service": true, "link": true, "device": true, "card": true, "app": true, "health": true,
	"group": true, "note": true, "os": true, "media": true, "container": true, "firmware": true, "version": true, "forward": true,
	"vpn": true, "route": true, "proxy": true, "snapshot": true, "dataset": true, "ups": true, "pdu": true, "plug": true, "filesystem": true}

// key replaces the parts of a key that say something and keeps equal keys equal.
func (c *cleaner) key(s string) string {
	return reSeg.ReplaceAllStringFunc(s, func(x string) string {
		if keyWords[x] || digits(x) && len(x) < 6 {
			return x
		}
		if reID.MatchString(x) {
			return c.n.id(x)
		}
		if c.n.isPlain(x) && c.n.named[x] == nil {
			return x
		}
		return "k" + c.n.hash(x)
	})
}

// rePort are the names switches, systems and catalogs give to ports.
var rePort = regexp.MustCompile(`(?i)^(port|slot|sfp|sfp\+|sfp28|qsfp|qsfp28|sfp-sfpplus|combo|ether|eth|lan|wan|mgmt|bond|lag|po|trk|vmbr|veth|tap|br|wg|tun|wlan|net|nic|bmc|idrac|ilo|ipmi|usb|r|p|j|` +
	`en[opsx][0-9a-z]*|em|igb|ixl|ix|re|ge|xe|gi|te|fa|tengigabitethernet|gigabitethernet)?[-_ ]?[\d/.:]*[a-z]?(np\d+)?$`)

// port keeps what a maker calls a port and drops what the owner wrote on it: "Port11 (NAS of Jane)" → "Port11".
func (c *cleaner) port(s string) string {
	if _, ok := c.n.own["port\x00"+s]; ok {
		return "" // what the owner wrote on it, on its own
	}
	main, note, has := strings.Cut(s, " (")
	if !rePort.MatchString(main) && !c.n.isPlain(main) {
		return c.n.name("port", s, false)
	}
	if note = strings.TrimSuffix(note, ")"); has && (rePort.MatchString(note) || c.n.isPlain(note)) {
		return s
	}
	return main
}

// path keeps the folders everybody has ("/mnt/Movies") and numbers the others:
// under a library, a folder is a film.
func (c *cleaner) path(s string) string {
	if reGuest.MatchString(s) {
		return s
	}
	segs := strings.Split(s, "/")
	for i, x := range segs {
		if x == "" || c.n.plain[squash(x)] {
			continue
		}
		if ts := tokens(x); len(ts) > 0 && !slices.ContainsFunc(ts, func(t string) bool { return !folderWords[t] }) {
			continue
		}
		segs[i] = c.n.number("folder", x, false)
	}
	return strings.Join(segs, "/")
}

// reGuest is a guest by its number on Proxmox: "ct/104".
var reGuest = regexp.MustCompile(`^(ct|vm|lxc|qemu)/\d+$`)

// folderWords are the plain words without the products: "Drive" may be a film.
var folderWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(plainWords) {
		m[w] = true
	}
	return m
}()

func (c *cleaner) title(s, kind string) string {
	if c.o.Titles {
		return s
	}
	s, part, has := strings.Cut(s, " · ")
	noun := "Title"
	switch {
	case strings.Contains(kind, "movie"), strings.Contains(kind, "radarr"):
		noun = "Movie"
	case strings.Contains(kind, "tv"), strings.Contains(kind, "show"), strings.Contains(kind, "series"), strings.Contains(kind, "episode"), strings.Contains(kind, "sonarr"):
		noun = "Series"
	case strings.Contains(kind, "music"), strings.Contains(kind, "album"), strings.Contains(kind, "artist"), strings.Contains(kind, "lidarr"):
		noun = "Album"
	case strings.Contains(kind, "book"):
		noun = "Book"
	}
	f := c.n.title(noun, s)
	if has && reEpisode.MatchString(part) {
		f += " · " + part
	}
	return f
}

var (
	reEpisode = regexp.MustCompile(`^S\d+(\s?E\d+)?$`)
	reCode    = regexp.MustCompile(`^[a-z]?\d+[a-z]{0,3}$`)
	valueSet  = func() map[string]bool {
		m := map[string]bool{}
		for _, w := range strings.Fields(valueWords) {
			m[w] = true
		}
		return m
	}()
)

// value keeps a figure ("88 %", "12.4 TiB", "S3 E5", "Partly cloudy") and masks any other text.
func (c *cleaner) value(s string) string {
	if reTime.MatchString(s) {
		if _, err := time.Parse(time.RFC3339, s); err == nil || len(s) == 10 {
			return s
		}
	}
	parts := strings.Split(s, " · ")
	for i, p := range parts {
		for _, t := range tokens(p) {
			if !valueSet[t] && !reCode.MatchString(t) && !c.n.plain[t] {
				parts[i] = Masked
				break
			}
		}
	}
	return strings.Join(parts, " · ")
}

// any finds out by its looks what a text is.
func (c *cleaner) any(s string) string {
	n := c.n
	if f := n.named[s]; f != nil {
		return f.shown(c.o)
	}
	if f, ok := n.owned[s]; ok {
		return f
	}
	switch {
	case reTime.MatchString(s), n.isPlain(s), s == "/":
		return s
	case strings.Contains(s, "://"):
		return c.url(s, c.o.Addresses)
	case model.MustMAC(s) != "":
		return n.mac(s)
	case strings.HasPrefix(s, "/"), strings.Contains(s, "/") && !strings.Contains(s, " "):
		return c.path(s)
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return c.addr(s)
	}
	if rePort.MatchString(s) {
		return s
	}
	if t := n.text(s, c.o); t != s {
		return t
	}
	return n.name("Item", s, true)
}
