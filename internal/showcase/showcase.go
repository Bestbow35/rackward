// Package showcase draws pictures of the lab to show off (M25, decision 0041):
// the map, a rack or a stats card, as SVG, scrubbed by default. It draws only
// what its own input types carry, so nothing else (IDs, port labels, notes)
// can reach an image, and Guard searches every scrubbed image for every
// identifier the store holds before it leaves the server.
package showcase

import (
	"cmp"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

// Device is a device as an image may show it. ID links map links and rack
// items to it and is never drawn.
type Device struct {
	ID      string
	Name    string
	Kind    string // switch | router | ap | server | nas | unmanaged | client | other
	Vendor  string
	Model   string
	IP      string // the management address
	Status  string // up | down | unknown
	Guests  int    // present guests on a host
	Running int    // of which running
	X, Y    float64
	Placed  bool // X, Y are its map position
}

// Link is a cable (or a bond-level link) between two devices on the map.
type Link struct {
	A, B      string // device IDs
	SpeedMbps int
	Source    string // lldp | lacp | fdb | manual
	Down      bool
}

// Map is what the map image shows: the devices on the map and their links.
type Map struct {
	Devices []Device
	Links   []Link
}

// RackItem is one thing in a rack, U Position .. Position+Height-1 (U1 at
// the bottom). A linked item's name comes from its device.
type RackItem struct {
	Kind     string
	Label    string
	Model    string
	DeviceID string
	Position int
	Height   int
	Slot     int  // on a shelf: its place, 0 = left, of Slots
	Slots    int  // 0 = not on a shelf
	Rear     bool // on the rear rails: seen only where nothing in front hides it
}

// Rack is a rack elevation. Index numbers racks for their fake names.
type Rack struct {
	Index int // 1-based, in the order the racks are listed
	Name  string
	Units int
	Width int // inches: 19 or 10
	Items []RackItem
}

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

// Options say how an image is drawn.
type Options struct {
	Scrub     bool   // replace identifiers (on by default in the API)
	HideNames bool   // scrub mode: no device names at all, only kinds
	Models    bool   // show vendors and models
	Addresses bool   // show management addresses (fake ones when scrubbed)
	Dark      bool   // dark theme
	Title     string // the stats card's / share page's heading
}

// DefaultTitle is the stats card's heading when none is given.
const DefaultTitle = "My homelab"

// kindWord names a device kind in fake names ("switch-01") and on nodes.
func kindWord(kind string) string {
	switch kind {
	case "switch", "unmanaged":
		return "switch"
	case "router", "server", "nas", "client":
		return kind
	case "ap":
		return "ap"
	}
	return "device"
}

// KindTitle is a device kind as a heading ("Access point").
func KindTitle(kind string) string {
	switch kind {
	case "switch":
		return "Switch"
	case "unmanaged":
		return "Unmanaged switch"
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

// rackKindTitle names an unlinked rack item when scrubbed.
var rackKindTitle = map[string]string{"server": "Server", "storage": "Storage", "switch": "Switch", "router": "Router",
	"patch": "Patch panel", "ups": "UPS", "battery": "Battery pack", "pdu": "PDU", "kvm": "KVM", "console": "Console",
	"shelf": "Shelf", "cable": "Cable management", "blank": "Blank panel", "fan": "Fan", "computer": "Computer", "other": "Other"}

// RackKindTitle is a rack item kind as people say it.
func RackKindTitle(kind string) string {
	if t, ok := rackKindTitle[kind]; ok {
		return t
	}
	return "Other"
}

// reFake matches the names the scrubber hands out; a real device already named
// like that identifies nothing.
var reFake = regexp.MustCompile(`(?i)^(switch|router|ap|server|nas|client|device)-\d+$|^rack \d+$`)

// Scrubber replaces identifiers, the same way in every image of one export.
type Scrubber struct {
	on    bool
	hide  bool
	names map[string]string // device ID → fake name
	ips   map[string]string // real → fake
	devs  map[string]*Device
}

// NewScrubber numbers devices per kind in a stable order (by map position,
// then ID), so the preview and the download agree. devices are every device
// any image may name; on = false draws real values.
func NewScrubber(on, hideNames bool, devices []Device) *Scrubber {
	s := &Scrubber{on: on, hide: hideNames, names: map[string]string{}, ips: map[string]string{}, devs: map[string]*Device{}}
	ds := slices.Clone(devices)
	slices.SortStableFunc(ds, func(a, b Device) int {
		return cmp.Or(cmp.Compare(kindWord(a.Kind), kindWord(b.Kind)), boolCmp(b.Placed, a.Placed),
			cmp.Compare(a.Y, b.Y), cmp.Compare(a.X, b.X), cmp.Compare(a.ID, b.ID))
	})
	// A fake name is never one a device really has ("nas-01" on another box).
	real := map[string]bool{}
	for _, d := range ds {
		real[strings.ToLower(strings.TrimSpace(d.Name))] = true
	}
	count := map[string]int{}
	for i := range ds {
		d := &ds[i]
		if _, dup := s.devs[d.ID]; dup {
			continue
		}
		s.devs[d.ID] = d
		w := kindWord(d.Kind)
		for {
			count[w]++
			if f := fmt.Sprintf("%s-%02d", w, count[w]); !real[f] {
				s.names[d.ID] = f
				break
			}
		}
	}
	s.fakeAddresses(ds)
	return s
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

// fakeAddresses maps every IPv4 /24 a device sits in to a 10.x.y /24 that no
// real address is in, keeping the host octet: devices in one subnet still
// look like it.
func (s *Scrubber) fakeAddresses(ds []Device) {
	used := map[[3]byte]bool{}
	var reals []netip.Addr
	for _, d := range ds {
		a, err := netip.ParseAddr(d.IP)
		if err != nil || !a.Is4() {
			continue
		}
		b := a.As4()
		used[[3]byte{b[0], b[1], b[2]}] = true
		reals = append(reals, a)
	}
	slices.SortFunc(reals, func(a, b netip.Addr) int { return a.Compare(b) })
	nets := map[[3]byte][3]byte{}
	next := 0
	for _, a := range reals {
		b := a.As4()
		k := [3]byte{b[0], b[1], b[2]}
		f, ok := nets[k]
		if !ok {
			for {
				f = [3]byte{10, byte(next / 256), byte(next % 256)}
				next++
				if !used[f] {
					break
				}
			}
			nets[k] = f
		}
		s.ips[a.String()] = fmt.Sprintf("%d.%d.%d.%d", f[0], f[1], f[2], b[3])
	}
}

// Name is a device's name as drawn: "" when names are hidden.
func (s *Scrubber) Name(d *Device) string {
	if !s.on {
		return d.Name
	}
	if s.hide {
		return ""
	}
	if f, ok := s.names[d.ID]; ok {
		return f
	}
	return kindWord(d.Kind)
}

// IP is an address as drawn: a fake one when scrubbed, "" for anything that
// isn't IPv4 (an IPv6 address is never drawn scrubbed).
func (s *Scrubber) IP(ip string) string {
	if !s.on {
		return ip
	}
	return s.ips[ip]
}

// FakeIPs are the addresses the scrubber hands out (the guard allows them).
func (s *Scrubber) FakeIPs() []string {
	out := make([]string, 0, len(s.ips))
	for _, f := range s.ips {
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}

// RackName is a rack's name as drawn.
func (s *Scrubber) RackName(r *Rack) string {
	if !s.on {
		return r.Name
	}
	return fmt.Sprintf("Rack %d", r.Index)
}

// Item is a rack item's text as drawn, and its device if it has one.
func (s *Scrubber) Item(it *RackItem) (string, *Device) {
	d := s.devs[it.DeviceID]
	if s.on {
		if d != nil {
			if n := s.Name(d); n != "" {
				return n, d
			}
			return KindTitle(d.Kind), d
		}
		return RackKindTitle(it.Kind), nil
	}
	if d != nil {
		return firstNonEmpty(it.Label, d.Name, it.Model, RackKindTitle(it.Kind)), d
	}
	return firstNonEmpty(it.Label, it.Model, RackKindTitle(it.Kind)), nil
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
