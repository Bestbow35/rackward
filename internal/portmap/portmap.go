// Package portmap is the port map export (decision 0044): what is plugged in
// where, where each cable goes and how many there are, as a document (PDF) and
// as spreadsheets (CSV). Pure: no I/O. The API gathers the facts; nothing here
// guesses one that is missing.
package portmap

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Map is a whole port map, or one device's.
type Map struct {
	Generated time.Time
	Version   string // Rackward's
	Device    string // "" = the whole lab, else the one device it is about
	Cables    []Cable
	// Runs are connections between ports that travel over cables already
	// counted (a patch cord, a panel, a wall jack): not extra wires.
	Runs    []Run
	Devices []Device
}

// End is one end of a cable.
type End struct {
	Device string
	Port   string // "" = the port isn't known
	Where  string // rack and unit, "" = not racked
}

// Text is "device · port".
func (e End) Text() string {
	if e.Port == "" {
		return e.Device
	}
	return e.Device + " · " + e.Port
}

// How Rackward knows about a cable.
const (
	FoundLLDP   = "LLDP"
	FoundLACP   = "LACP"
	FoundMAC    = "MAC table"
	FoundManual = "added by hand"
	FoundRack   = "drawn in a rack"
)

// Cable is one wire.
type Cable struct {
	Ref       string // C1, C2…: how the port tables point at it
	A, B      End
	SpeedMbps int    // 0 = not known
	Status    string // up | down | "" (not watched: a cord only drawn in a rack)
	Found     string
	Media     string // copper | fiber | dac | "" (not recorded)
	Color     string
	Label     string
	LAG       string
	Leaves    bool // runs out of the rack to somewhere that isn't a port
	Note      string
}

// Run is a connection carried by cables.
type Run struct {
	A, B      End
	SpeedMbps int
	Status    string
	Found     string
	LAG       string
	Over      []string // the cable refs it travels over
}

// Port is one physical port.
type Port struct {
	Name      string
	Type      string // RJ45, SFP+…
	Up        *bool  // nil = not watched (a patch panel's port)
	SpeedMbps int
	Cables    []Plug
	Connected []Plug // what discovery sees on the other end, over any number of cables
	VLAN      int
	Tagged    []int
	AllVLANs  bool
	PoEWatts  float64
	LAG       string
	// Bonded: in a link group that reaches other ports, though not which cable
	// is in this one (a note says what is reached).
	Bonded bool
	Jacks  []string
	Notes  []string
}

// Plug is something on a port: a cable (with its ref) or a connection.
type Plug struct {
	Ref  string // "" for a connection
	To   End
	Over []string // a connection's cables, when it travels over drawn ones
}

// Used says something is on the port.
func (p *Port) Used() bool { return p.Bonded || len(p.Cables) > 0 || len(p.Connected) > 0 }

// Free: nothing known on it and no link.
func (p *Port) Free() bool { return !p.Used() && (p.Up == nil || !*p.Up) && len(p.Notes) == 0 }

// Device is a device or a patch panel with ports.
type Device struct {
	Name    string
	Kind    string
	Model   string
	Address string
	Where   string
	Panel   bool // a patch panel: passive, two sides
	Ports   []Port
	// Unplaced are connections whose port on this device isn't known.
	Unplaced []End
}

// Counts of a device's ports: with something on them, up with nothing known,
// and free.
func (d *Device) Counts() (used, unknown, free int) {
	for i := range d.Ports {
		switch p := &d.Ports[i]; {
		case p.Used():
			used++
		case p.Free():
			free++
		default:
			unknown++
		}
	}
	return used, unknown, free
}

// Count is one line of a breakdown.
type Count struct {
	Name string
	N    int
}

// Summary is the map in numbers.
type Summary struct {
	Devices, Panels                    int
	Ports, Used, Unknown, Free         int // devices' ports; panels aren't counted
	Cables, Down, Leaving, Runs        int
	ByFound, BySpeed, ByMedia, ByColor []Count
	LAGs, PoEPorts                     int
	PoEWatts                           float64
}

// Summarize counts the map.
func (m *Map) Summarize() Summary {
	s := Summary{Cables: len(m.Cables), Runs: len(m.Runs)}
	found, speed, media, color := map[string]int{}, map[int]int{}, map[string]int{}, map[string]int{}
	lags := map[string]bool{}
	for _, c := range m.Cables {
		if c.Status == "down" {
			s.Down++
		}
		if c.Leaves {
			s.Leaving++
		}
		if c.LAG != "" {
			lags[c.LAG] = true
		}
		found[c.Found]++
		speed[c.SpeedMbps]++
		media[cmp.Or(c.Media, "not recorded")]++
		if c.Color != "" {
			color[c.Color]++
		}
	}
	for _, r := range m.Runs {
		if r.LAG != "" {
			lags[r.LAG] = true
		}
	}
	s.LAGs = len(lags)
	for i := range m.Devices {
		d := &m.Devices[i]
		if d.Panel {
			s.Panels++
			continue
		}
		s.Devices++
		s.Ports += len(d.Ports)
		used, unknown, free := d.Counts()
		s.Used += used
		s.Unknown += unknown
		s.Free += free
		for _, p := range d.Ports {
			if p.PoEWatts > 0 {
				s.PoEPorts++
				s.PoEWatts += p.PoEWatts
			}
		}
	}
	s.ByFound, s.ByMedia, s.ByColor = counts(found), counts(media), counts(color)
	speeds := make([]int, 0, len(speed))
	for k := range speed {
		speeds = append(speeds, k)
	}
	slices.SortFunc(speeds, func(a, b int) int { return b - a })
	for _, k := range speeds {
		s.BySpeed = append(s.BySpeed, Count{cmp.Or(Speed(k), "not known"), speed[k]})
	}
	return s
}

// counts lists a tally, largest first.
func counts(m map[string]int) []Count {
	out := make([]Count, 0, len(m))
	for k, n := range m {
		out = append(out, Count{k, n})
	}
	slices.SortFunc(out, func(a, b Count) int { return cmp.Or(b.N-a.N, strings.Compare(a.Name, b.Name)) })
	return out
}

// Speed writes a link speed: 10G, 2.5G, 100M; "" when unknown.
func Speed(mbps int) string {
	switch {
	case mbps <= 0:
		return ""
	case mbps >= 1000:
		return strconv.FormatFloat(float64(mbps)/1000, 'f', -1, 64) + "G"
	}
	return strconv.Itoa(mbps) + "M"
}

// VLANText writes a port's VLANs: "1 untagged, 20 30 tagged".
func (p *Port) VLANText() string {
	var parts []string
	if p.VLAN > 0 {
		parts = append(parts, strconv.Itoa(p.VLAN)+" untagged")
	}
	switch {
	case p.AllVLANs:
		parts = append(parts, "every tag")
	case len(p.Tagged) > 0:
		parts = append(parts, ints(p.Tagged)+" tagged")
	}
	return strings.Join(parts, ", ")
}

func ints(v []int) string {
	s := make([]string, len(v))
	for i, n := range v {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, " ")
}

// State is a port in a word.
func (p *Port) State() string {
	switch {
	case p.Up == nil:
		if p.Used() {
			return "patched"
		}
		return "free"
	case *p.Up:
		return "up"
	case p.Used():
		return "down"
	}
	return "free"
}

func plugs(ps []Plug, refs bool) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.To.Text()
		if refs && p.Ref != "" {
			out[i] += " [" + p.Ref + "]"
		}
	}
	return strings.Join(out, "; ")
}

func refs(ps []Plug) string {
	var out []string
	for _, p := range ps {
		if p.Ref != "" {
			out = append(out, p.Ref)
		}
	}
	return strings.Join(out, " ")
}

// cell stops a spreadsheet from running a value as a formula.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// sheet writes rows as CSV a spreadsheet on any system opens: UTF-8 with a
// byte order mark (or Excel reads it as the local code page) and CRLF lines.
func sheet(rows [][]string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("\ufeff")
	w := csv.NewWriter(&b)
	w.UseCRLF = true
	for _, r := range rows {
		for i := range r {
			r[i] = cell(r[i])
		}
		if err := w.Write(r); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

func watts(w float64) string {
	if w <= 0 {
		return ""
	}
	return strconv.FormatFloat(w, 'f', 1, 64)
}

// PortsCSV is one row per port, free ones included.
func PortsCSV(m *Map) ([]byte, error) {
	rows := [][]string{{"Device", "Kind", "Model", "Address", "Rack position", "Port", "Port type", "State", "Speed",
		"Cable", "Plugged into", "Connected to", "Wall jack", "Cable type", "Cable color", "Cable label", "Link group",
		"Untagged VLAN", "Tagged VLANs", "PoE watts", "Notes"}}
	byRef := map[string]Cable{}
	for _, c := range m.Cables {
		byRef[c.Ref] = c
	}
	for i := range m.Devices {
		d := &m.Devices[i]
		for j := range d.Ports {
			p := &d.Ports[j]
			var media, color, label []string
			for _, pl := range p.Cables {
				c := byRef[pl.Ref]
				media, color, label = appendSet(media, c.Media), appendSet(color, c.Color), appendSet(label, c.Label)
			}
			vlan, tagged := "", ints(p.Tagged)
			if p.VLAN > 0 {
				vlan = strconv.Itoa(p.VLAN)
			}
			if p.AllVLANs {
				tagged = "all"
			}
			rows = append(rows, []string{d.Name, d.Kind, d.Model, d.Address, d.Where, p.Name, p.Type, p.State(),
				Speed(p.SpeedMbps), refs(p.Cables), plugs(p.Cables, false), plugs(p.Connected, false),
				strings.Join(p.Jacks, "; "), strings.Join(media, "; "), strings.Join(color, "; "), strings.Join(label, "; "),
				p.LAG, vlan, tagged, watts(p.PoEWatts), strings.Join(p.Notes, "; ")})
		}
		for _, e := range d.Unplaced {
			rows = append(rows, []string{d.Name, d.Kind, d.Model, d.Address, d.Where, "(port not known)", "", "", "",
				"", "", e.Text(), "", "", "", "", "", "", "", "", ""})
		}
	}
	return sheet(rows)
}

func appendSet(s []string, v string) []string {
	if v == "" || slices.Contains(s, v) {
		return s
	}
	return append(s, v)
}

// CablesCSV is one row per wire.
func CablesCSV(m *Map) ([]byte, error) {
	rows := [][]string{{"Cable", "From device", "From port", "From rack position", "To device", "To port",
		"To rack position", "Speed", "State", "Cable type", "Color", "Label", "Link group", "Known from", "Carries", "Notes"}}
	carries := map[string][]string{}
	for _, r := range m.Runs {
		for _, ref := range r.Over {
			carries[ref] = append(carries[ref], r.A.Text()+" <-> "+r.B.Text())
		}
	}
	for _, c := range m.Cables {
		rows = append(rows, []string{c.Ref, c.A.Device, c.A.Port, c.A.Where, c.B.Device, c.B.Port, c.B.Where,
			Speed(c.SpeedMbps), c.Status, c.Media, c.Color, c.Label, c.LAG, c.Found,
			strings.Join(carries[c.Ref], "; "), c.Note})
	}
	return sheet(rows)
}
