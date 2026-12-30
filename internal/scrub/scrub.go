// Package scrub turns real API captures into committable fixtures
// (testdata/README.md): it prunes each file to the fields the parser reads,
// replaces every identifier with a deterministic fake, and then checks that
// no real value survives in any encoding (plain, upper-case, separator-free,
// hex-encoded, little-endian).
//
// The real→fake mapping persists in a JSON file under lab/ (gitignored), so
// the same real MAC becomes the same fake MAC in every collector's fixtures
// and correlation tests stay meaningful.
package scrub

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/model"
)

// Map is the persistent real → fake mapping.
type Map struct {
	MACs    map[string]string `json:"macs"`
	IPv4    map[string]string `json:"ipv4"`
	Nets    map[string]string `json:"nets"` // real "a.b.c" (/24) → fake "10.x.y"
	IPv6    map[string]string `json:"ipv6"`
	Names   map[string]string `json:"names"`
	Labels  map[string]string `json:"labels"`
	Serials map[string]string `json:"serials"`
	// IDs are record identifiers (UUIDs, object IDs, torrent hashes, key
	// fingerprints): random, but unique to the lab, so they're replaced too.
	IDs map[string]string `json:"ids"`
	// Allow lists real names that may appear in output anyway (e.g. a client
	// named after its vendor, which also appears as the vendor/OUI string).
	Allow []string `json:"allow,omitempty"`

	// roots are path segments of mount points / root folders (scrub:"root"),
	// kept as they are inside scrub:"path" values. Not persisted.
	roots map[string]bool
}

// NewMap returns an empty mapping.
func NewMap() *Map {
	return &Map{MACs: map[string]string{}, IPv4: map[string]string{}, Nets: map[string]string{},
		IPv6: map[string]string{}, Names: map[string]string{}, Labels: map[string]string{}, Serials: map[string]string{},
		IDs: map[string]string{}}
}

// Load reads a mapping file; a missing file yields an empty mapping.
func Load(path string) (*Map, error) {
	m := NewMap()
	b, err := os.ReadFile(path) //nolint:gosec // dev tool: the mapping file path
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, p := range []*map[string]string{&m.MACs, &m.IPv4, &m.Nets, &m.IPv6, &m.Names, &m.Labels, &m.Serials, &m.IDs} {
		if *p == nil {
			*p = map[string]string{}
		}
	}
	return m, nil
}

// Save writes the mapping (mode 0600: it holds the real values).
func (m *Map) Save(path string) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

// MAC maps a MAC (any format) to a fake locally-administered MAC.
func (m *Map) MAC(real string) string {
	n := model.MustMAC(real)
	if n == "" || n == "00:00:00:00:00:00" || n == "ff:ff:ff:ff:ff:ff" {
		return real
	}
	if f, ok := m.MACs[n]; ok {
		return f
	}
	i := len(m.MACs) + 1
	f := fmt.Sprintf("02:00:00:%02x:%02x:%02x", (i>>16)&0xff, (i>>8)&0xff, i&0xff)
	m.MACs[n] = f
	return f
}

// IP maps an IPv4/IPv6 address. Private IPv4 lands in a fake 10.x.y.0/24 per
// real /24, so subnets still line up, with an unrelated last number (.1 and
// .254, the usual gateway addresses, stay).
func (m *Map) IP(real string) string {
	a, err := netip.ParseAddr(real)
	if err != nil || a.IsUnspecified() || a.IsLoopback() {
		return real
	}
	if a.Is4() {
		s := a.String()
		if strings.HasPrefix(s, "255.") {
			return real // netmask
		}
		if f, ok := m.IPv4[s]; ok {
			return f
		}
		b := a.As4()
		var f string
		if a.IsPrivate() || (b[0] == 100 && b[1]&0xc0 == 64) || a.IsLinkLocalUnicast() {
			net := fmt.Sprintf("%d.%d.%d", b[0], b[1], b[2])
			fn, ok := m.Nets[net]
			if !ok {
				n := len(m.Nets) + 1
				fn = fmt.Sprintf("10.%d.%d", n/256, n%256)
				m.Nets[net] = fn
			}
			f = m.host(fn, int(b[3]))
		} else {
			n := len(m.IPv4) + 1
			f = fmt.Sprintf("10.250.%d.%d", n/250, n%250+1)
		}
		m.IPv4[s] = f
		return f
	}
	s := a.String()
	if f, ok := m.IPv6[s]; ok {
		return f
	}
	n := len(m.IPv6) + 1
	f := fmt.Sprintf("fd00::%x", n)
	if a.IsLinkLocalUnicast() {
		f = fmt.Sprintf("fe80::%x", n)
	}
	m.IPv6[s] = f
	return f
}

// host picks the address a real host number gets inside the fake network net:
// the first free one from .10 up that isn't the real number.
func (m *Map) host(net string, real int) string {
	if real == 0 || real == 1 || real >= 254 {
		return fmt.Sprintf("%s.%d", net, real)
	}
	used := map[string]bool{}
	for _, f := range m.IPv4 {
		used[f] = true
	}
	for n := 10; n < 254; n++ {
		if f := fmt.Sprintf("%s.%d", net, n); n != real && !used[f] {
			return f
		}
	}
	// A full /24: continue in a spare fake network.
	m.Nets[net+" overflow"] = fmt.Sprintf("10.%d.%d", (len(m.Nets)+1)/256, (len(m.Nets)+1)%256)
	return m.host(m.Nets[net+" overflow"], real)
}

// ID maps a record identifier to a fake of the same shape.
func (m *Map) ID(real string) string {
	key := strings.ToLower(real)
	if isFakeID(key) {
		return real
	}
	if f, ok := m.IDs[key]; ok {
		return f
	}
	n := len(m.IDs) + 1
	var f string
	switch {
	case strings.HasPrefix(key, "keyid:"):
		f = fmt.Sprintf("keyid:f4000000%08d", n)
	case strings.Contains(key, "-"):
		f = fmt.Sprintf("f4000000-0000-4000-8000-%012d", n)
	default:
		f = fmt.Sprintf("f4%0*d", len(key)-2, n)
	}
	m.IDs[key] = f
	return f
}

// isFakeID: a value ID made, or a hand-written placeholder.
func isFakeID(s string) bool { return reFakeID.MatchString(strings.ToLower(s)) }

func (m *Map) fake(tbl map[string]string, prefix, real string) string {
	if strings.TrimSpace(real) == "" {
		return real
	}
	if f, ok := tbl[real]; ok {
		return f
	}
	f := fmt.Sprintf("%s-%02d", prefix, len(tbl)+1)
	tbl[real] = f
	return f
}

// fakeNumbers start here: a number at or above it is one number made.
const fakeNumbers = 900_000_000

// number maps a public catalogue number (a movie's TMDB ID) to a fake one:
// which titles a library holds is the owner's own business.
func (m *Map) number(real int64) int64 {
	if real >= fakeNumbers {
		return real
	}
	key := "num:" + strconv.FormatInt(real, 10)
	if f, ok := m.IDs[key]; ok {
		n, err := strconv.ParseInt(f, 10, 64)
		if err == nil {
			return n
		}
	}
	n := fakeNumbers + int64(len(m.IDs)) + 1
	m.IDs[key] = strconv.FormatInt(n, 10)
	return n
}

var reGUID = regexp.MustCompile(`^((?:[a-z0-9.]+://)?(?:[a-z]+/)?(?:tt)?)([0-9a-fA-F]+)(.*)$`)

// GUID maps a catalogue reference ("tmdb://603", "imdb://tt0133093",
// "tt0133093") keeping its shape, with the same fake number the plain number
// gets, so the apps' libraries still match each other. Anything else becomes a
// label.
func (m *Map) GUID(real string) string {
	g := reGUID.FindStringSubmatch(real)
	if g == nil {
		return m.Label(real)
	}
	n, err := strconv.ParseInt(g[2], 10, 64)
	if err != nil || g[3] != "" { // a hash ("plex://movie/5d77…")
		return g[1] + m.fake(m.Labels, "label", g[2]+g[3])
	}
	return g[1] + strconv.FormatInt(m.number(n), 10)
}

// Name maps a device / host name ("dev-01").
func (m *Map) Name(real string) string { return m.fake(m.Names, "dev", real) }

// Serial maps a serial number ("SN-FAKE-0001").
func (m *Map) Serial(real string) string {
	if strings.TrimSpace(real) == "" {
		return real
	}
	if f, ok := m.Serials[real]; ok {
		return f
	}
	f := fmt.Sprintf("SN-FAKE-%04d", len(m.Serials)+1)
	m.Serials[real] = f
	return f
}

// defaultLabel matches factory port names, which identify nothing and are
// kept so fixtures stay realistic ("Port 25", "SFP+ 1", "MGMT").
var defaultLabel = regexp.MustCompile(`^(?i:port ?\d+|sfp\+? ?\d+|sfp28 ?\d+|qsfp\S* ?\d+|mgmt|eth\d+|ether\d+|sfp-sfpplus\d+|lan ?\d*|wan ?\d*|` +
	// FortiOS and FortiSwitchOS.
	`x\d+|ha|modem|fortilink|internal|(?:port\d+|internal)\(primary\)|` +
	// CentecOS.
	`eth-\d+-\d+(?:/\d+)?|vlan\d+|` +
	// EdgeOS (Linux), with or without a VLAN.
	`(?:lo|(?:switch|itf|imq)\d+)(?:\.\d+)?|` +
	// Junos, with or without a logical unit.
	`(?:(?:ge|xe|et)-\d+/\d+/\d+|ae\d+|me0|vme|bme0|lo0|vlan|lsi|dsc|tap|gre|ipip|pime|pimd|mtun)(?:\.\d+)?)$`)

// Label maps a user port label ("label-01"); factory names are kept.
func (m *Map) Label(real string) string {
	if defaultLabel.MatchString(strings.TrimSpace(real)) {
		return real
	}
	return m.fake(m.Labels, "label", real)
}

// --- typed walk (scrub:"name|host|label|serial" struct tags) ---

// Struct replaces tagged string fields anywhere inside v (a pointer).
func (m *Map) Struct(v any) { m.walk(reflect.ValueOf(v), "") }

func (m *Map) walk(v reflect.Value, tag string) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			m.walk(v.Elem(), tag)
		}
	case reflect.Struct:
		t := v.Type()
		for i := range v.NumField() {
			if t.Field(i).IsExported() {
				m.walk(v.Field(i), t.Field(i).Tag.Get("scrub"))
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			m.walk(v.Index(i), tag)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			e := reflect.New(v.Type().Elem()).Elem()
			e.Set(v.MapIndex(k))
			m.walk(e, tag)
			v.SetMapIndex(k, e)
		}
	case reflect.Int, reflect.Int64:
		if tag == "id" && v.CanSet() && v.Int() > 0 {
			v.SetInt(m.number(v.Int()))
		}
	case reflect.String:
		if !v.CanSet() || v.String() == "" {
			return
		}
		switch tag {
		case "guid":
			v.SetString(m.GUID(v.String()))
		case "name", "host":
			v.SetString(m.Name(v.String()))
		case "label":
			v.SetString(m.Label(v.String()))
		case "serial":
			v.SetString(m.Serial(v.String()))
		case "path":
			v.SetString(m.PathLabels(v.String()))
		}
	}
}

// CollectRoots registers the segments of every scrub:"root" path inside v
// (a pointer). Call it on every document before Struct.
func (m *Map) CollectRoots(v any) { m.collect(reflect.ValueOf(v), "") }

func (m *Map) collect(v reflect.Value, tag string) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			m.collect(v.Elem(), tag)
		}
	case reflect.Struct:
		t := v.Type()
		for i := range v.NumField() {
			if t.Field(i).IsExported() {
				m.collect(v.Field(i), t.Field(i).Tag.Get("scrub"))
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			m.collect(v.Index(i), tag)
		}
	case reflect.String:
		if tag == "root" {
			if m.roots == nil {
				m.roots = map[string]bool{}
			}
			for _, seg := range strings.Split(v.String(), "/") {
				if seg != "" {
					m.roots[seg] = true
				}
			}
		}
	}
}

var reExt = regexp.MustCompile(`^\.[A-Za-z0-9]{1,5}$`)

// PathLabels maps every segment of a path that isn't a root folder's (a title,
// a release name) to a label, keeping a file's extension: the same real
// folder maps to the same fake one everywhere, so files still match across apps.
func (m *Map) PathLabels(p string) string {
	segs := strings.Split(p, "/")
	for i, seg := range segs {
		if seg == "" || m.roots[seg] || (i == 1 && segs[0] == "" && seg == "mnt") {
			continue // a pool, or TrueNAS's /mnt mount root
		}
		ext := path.Ext(seg)
		if !reExt.MatchString(ext) {
			ext = ""
		}
		segs[i] = m.fake(m.Labels, "label", strings.TrimSuffix(seg, ext)) + ext
	}
	return strings.Join(segs, "/")
}

// --- text pass ---

var (
	reMACsep = regexp.MustCompile(`(?i)\b[0-9a-f]{2}(?::[0-9a-f]{2}){5}\b|\b[0-9a-f]{2}(?:-[0-9a-f]{2}){5}\b`)
	reIPv4   = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	reIPv6   = regexp.MustCompile(`(?i)[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,7}`)
	reEnx    = regexp.MustCompile(`(?i)enx([0-9a-f]{12})`)
	// reID: UUIDs, 24-digit object IDs, 40-digit hashes and the media
	// collector's key fingerprints.
	reID = regexp.MustCompile(`(?i)keyid:[0-9a-f]{16}\b|\b(?:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{40}|[0-9a-f]{24})\b`)
	// reFakeID: what ID produces (f4…), and fixtures' obvious placeholders.
	reFakeID = regexp.MustCompile(`^(?:keyid:)?f4000000|^f400|^[0-9a-f]000000`)
)

// CollectText registers every MAC, IP address and record ID that appears in s.
func (m *Map) CollectText(s string) {
	for _, x := range reID.FindAllString(s, -1) {
		m.ID(x)
	}
	for _, x := range reMACsep.FindAllString(s, -1) {
		m.MAC(x)
	}
	for _, x := range reEnx.FindAllStringSubmatch(s, -1) {
		m.MAC(x[1])
	}
	for _, x := range reIPv4.FindAllString(s, -1) {
		m.IP(x)
	}
	for _, x := range reIPv6.FindAllString(s, -1) {
		if a, err := netip.ParseAddr(x); err == nil && a.Is6() && !a.Is4In6() {
			m.IP(x)
		}
	}
}

// Text replaces every known MAC (with or without separators, any case), every
// IP address and every record ID in s.
func (m *Map) Text(s string) string {
	s = reID.ReplaceAllStringFunc(s, m.ID)
	s = reMACsep.ReplaceAllStringFunc(s, func(x string) string {
		n := model.MustMAC(x)
		f, ok := m.MACs[n]
		if !ok {
			return x
		}
		switch {
		case strings.Contains(x, "-"):
			f = strings.ReplaceAll(f, ":", "-")
		}
		if x == strings.ToUpper(x) {
			f = strings.ToUpper(f)
		}
		return f
	})
	s = replaceHexMACs(s, m.MACs)
	s = reIPv4.ReplaceAllStringFunc(s, func(x string) string {
		if _, err := netip.ParseAddr(x); err != nil {
			return x
		}
		return m.IP(x)
	})
	s = reIPv6.ReplaceAllStringFunc(s, func(x string) string {
		a, err := netip.ParseAddr(x)
		if err != nil || !a.Is6() || a.Is4In6() {
			return x
		}
		return m.IP(x)
	})
	return s
}

// replaceHexMACs replaces 12-hex-digit runs that are known MACs
// (SwitchOS strings, "enx…" interface names).
func replaceHexMACs(s string, macs map[string]string) string {
	isHex := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
	var b strings.Builder
	i := 0
	for i < len(s) {
		if !isHex(s[i]) {
			b.WriteByte(s[i])
			i++
			continue
		}
		j := i
		for j < len(s) && isHex(s[j]) {
			j++
		}
		run := s[i:j]
		if len(run) == 12 {
			if f, ok := macs[model.MustMAC(run)]; ok {
				f = strings.ReplaceAll(f, ":", "")
				if run == strings.ToUpper(run) {
					f = strings.ToUpper(f)
				}
				run = f
			}
		}
		b.WriteString(run)
		i = j
	}
	return b.String()
}

// Path maps path segments that are known names (e.g. Proxmox node names).
func (m *Map) Path(p string) string {
	parts := strings.Split(p, "/")
	for i, x := range parts {
		if f, ok := m.Names[x]; ok {
			parts[i] = f
		}
	}
	return strings.Join(parts, "/")
}

// FreeText replaces known names and labels inside free text (case-insensitive).
func (m *Map) FreeText(s string) string {
	s = m.Text(s)
	type pair struct{ real, fake string }
	var ps []pair
	for r, f := range m.Names {
		ps = append(ps, pair{r, f})
	}
	for r, f := range m.Labels {
		ps = append(ps, pair{r, f})
	}
	sort.Slice(ps, func(i, j int) bool { return len(ps[i].real) > len(ps[j].real) })
	for _, p := range ps {
		if len(p.real) < 3 {
			continue
		}
		re := regexp.MustCompile(`(?i)` + regexp.QuoteMeta(p.real))
		s = re.ReplaceAllLiteralString(s, p.fake)
	}
	return s
}
