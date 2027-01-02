// Package floorplan works out what the floor plans mean (M23, decision
// 0038): where each wall jack's cable ends (through patch panels to a switch
// port and what discovery sees on it) and an estimate of Wi-Fi coverage from
// where the access points are and how well they hear the clients placed near
// them. Pure: no I/O, the API passes everything in.
package floorplan

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/store"
)

// Input is everything the floor plans are read against.
type Input struct {
	Floors []store.Floor
	Racks  []store.Rack
	Rooms  []store.HomeRoom
	Cables []store.RackCable
	BMCs   []store.BMC
	State  *diff.State
	// Socket names a port of a rack item's exact model as it is printed (decision 0119); "" = not known, nil = no library.
	Socket func(it store.RackItem, port string) string
}

// Hop is one step of a jack's trace.
type Hop struct {
	Kind     string `json:"kind"` // jack | run | panel | cord | port
	Text     string `json:"text"`
	RackID   int64  `json:"rack_id,omitempty"`
	ItemID   int64  `json:"item_id,omitempty"`
	Port     string `json:"port,omitempty"`
	CableID  int64  `json:"cable_id,omitempty"`
	Color    string `json:"color,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
	Iface    string `json:"iface,omitempty"`
}

// Peer is what discovery sees at the far side of the end port.
type Peer struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	Kind     string `json:"kind,omitempty"`
	Iface    string `json:"iface,omitempty"`
	Source   string `json:"source,omitempty"`
	Up       bool   `json:"up"`
}

// End is where a jack's cable ends: a device's port (live), or a rack item's
// port when the item isn't linked to a device.
type End struct {
	DeviceID  string  `json:"device_id,omitempty"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind,omitempty"`
	Iface     string  `json:"iface,omitempty"`
	Label     string  `json:"label,omitempty"`
	Known     bool    `json:"known"` // the port is one the device reports
	Up        bool    `json:"up"`
	SpeedMbps int     `json:"speed_mbps,omitempty"`
	PoEWatts  float64 `json:"poe_watts,omitempty"`
	ItemID    int64   `json:"item_id,omitempty"`
	Port      string  `json:"port,omitempty"`
	Peers     []Peer  `json:"peers"`
}

// Trace is a wall jack port's cable, hop by hop.
type Trace struct {
	JackID  int64  `json:"jack_id"`
	Port    int    `json:"port"`
	Jack    string `json:"jack"`
	Floor   string `json:"floor"`
	Hops    []Hop  `json:"hops"`
	End     *End   `json:"end,omitempty"`
	Problem string `json:"problem,omitempty"`
}

type tracer struct {
	in       Input
	items    map[int64]*store.RackItem
	racks    map[int64]*store.Rack
	rooms    map[int64]*store.HomeRoom
	byPort   map[portKey]*store.RackCable
	devices  map[string]*diff.Device
	ifaces   map[portRef]*ifaceInfo
	byDevice map[string][]*ifaceInfo
	bmcOf    map[string]string // host device → controller device
	bmcItem  map[int64]string  // host rack item → controller device
}

type portKey struct {
	item int64
	port string
}

type portRef struct{ dev, iface string }

type ifaceInfo struct {
	name, label, bond string
	index             int
	up                bool
	speed             int
	poe               float64
}

func newTracer(in Input) *tracer {
	t := &tracer{in: in, items: map[int64]*store.RackItem{}, racks: map[int64]*store.Rack{}, rooms: map[int64]*store.HomeRoom{}, byPort: map[portKey]*store.RackCable{},
		devices: map[string]*diff.Device{}, ifaces: map[portRef]*ifaceInfo{}, byDevice: map[string][]*ifaceInfo{},
		bmcOf: map[string]string{}, bmcItem: map[int64]string{}}
	for i := range in.Racks {
		r := &in.Racks[i]
		t.racks[r.ID] = r
		for j := range r.Items {
			t.items[r.Items[j].ID] = &r.Items[j]
		}
	}
	for i := range in.Rooms {
		r := &in.Rooms[i]
		t.rooms[r.ID] = r
		for j := range r.Items {
			t.items[r.Items[j].ID] = &r.Items[j]
		}
	}
	for i := range in.Cables {
		c := &in.Cables[i]
		t.byPort[portKey{c.AItem, c.APort}] = c
		if c.BItem != 0 {
			t.byPort[portKey{c.BItem, c.BPort}] = c
		}
	}
	for _, b := range in.BMCs {
		if b.HostDeviceID != "" {
			t.bmcOf[b.HostDeviceID] = b.DeviceID
		} else if b.HostItemID != 0 {
			t.bmcItem[b.HostItemID] = b.DeviceID
		}
	}
	if in.State != nil {
		for i := range in.State.Devices {
			d := &in.State.Devices[i]
			t.devices[d.ID] = d
		}
		for _, x := range in.State.Interfaces {
			if x.Name == "" {
				continue
			}
			info := &ifaceInfo{name: x.Name, label: x.Label, bond: x.BondParent, index: x.PortIndex, up: x.OperUp,
				speed: x.SpeedMbps, poe: x.PoEWatts}
			t.ifaces[portRef{x.DeviceID, x.Name}] = info
			t.byDevice[x.DeviceID] = append(t.byDevice[x.DeviceID], info)
		}
	}
	return t
}

// Traces follows every wall jack port on every floor.
func Traces(in Input) []Trace {
	t := newTracer(in)
	out := []Trace{}
	for _, f := range in.Floors {
		for _, it := range f.Items {
			if it.Kind != "jack" {
				continue
			}
			for _, jp := range it.JackPorts {
				out = append(out, t.trace(f.Name, it, jp))
			}
		}
	}
	return out
}

func jackName(it store.FloorItem, port int) string {
	if it.Ports > 1 {
		return it.Label + " / " + strconv.Itoa(port)
	}
	return it.Label
}

func (t *tracer) itemName(it *store.RackItem) string {
	if it.DeviceID != "" {
		if d := t.devices[it.DeviceID]; d != nil && d.Name != "" {
			return d.Name
		}
	}
	if it.Label != "" {
		return it.Label
	}
	if it.Model != "" {
		return it.Model
	}
	return it.Kind
}

func (t *tracer) where(it *store.RackItem) string {
	name := t.itemName(it)
	if r := t.racks[it.RackID]; r != nil {
		return fmt.Sprintf("%s (%s, %s)", name, r.Name, r.Spot(*it))
	}
	if r := t.rooms[it.RoomID]; r != nil {
		return fmt.Sprintf("%s (%s)", name, r.Where(*it))
	}
	return name
}

func (t *tracer) trace(floor string, jack store.FloorItem, jp store.JackPort) Trace {
	tr := Trace{JackID: jack.ID, Port: jp.Port, Jack: jackName(jack, jp.Port), Floor: floor}
	tr.Hops = append(tr.Hops, Hop{Kind: "jack", Text: "Wall jack " + tr.Jack + " (" + floor + ")"})
	switch {
	case jp.DeviceID != "":
		tr.Hops = append(tr.Hops, Hop{Kind: "run", Text: "In-wall cable"})
		tr.End = t.deviceEnd(jp.DeviceID, jp.Iface)
		tr.Hops = append(tr.Hops, t.portHop(tr.End))
		return tr
	case jp.CableID == 0:
		tr.Problem = "not wired: say where its cable goes"
		return tr
	}
	run := t.cable(jp.CableID)
	if run == nil {
		tr.Problem = "its in-wall cable is gone"
		return tr
	}
	tr.Hops = append(tr.Hops, Hop{Kind: "run", Text: "In-wall cable", CableID: run.ID, Color: run.Color})
	item, port := run.AItem, run.APort
	seen := map[portKey]bool{}
	for range 16 {
		it := t.items[item]
		if it == nil {
			tr.Problem = "the rack item it ends on is gone"
			return tr
		}
		if seen[portKey{item, port}] {
			tr.Problem = "the cables go round in a loop"
			return tr
		}
		seen[portKey{item, port}] = true
		if it.Kind != "patch" {
			tr.End = t.rackEnd(it, port)
			h := t.portHop(tr.End)
			h.RackID, h.ItemID, h.Port = it.RackID, it.ID, port
			if r := t.rooms[it.RoomID]; r != nil {
				h.Text += " (" + r.Where(*it) + ")"
			}
			tr.Hops = append(tr.Hops, h)
			if tr.End.DeviceID == "" {
				tr.Problem = t.itemName(it) + " isn't linked to a device, so its port's state isn't known"
			}
			return tr
		}
		// Through the patch panel: back rN ↔ front N.
		other, otherSide := "r"+port, "back"
		if n, ok := strings.CutPrefix(port, "r"); ok {
			other, otherSide = n, "front"
		}
		number := it.PanelID + strings.TrimPrefix(other, "r")
		tr.Hops = append(tr.Hops, Hop{Kind: "panel", RackID: it.RackID, ItemID: it.ID, Port: other,
			Text: fmt.Sprintf("%s port %s (%s)", t.where(it), number, otherSide)})
		c := t.byPort[portKey{item, other}]
		if c == nil {
			tr.Problem = fmt.Sprintf("nothing is plugged into %s's %s port %s", t.itemName(it), otherSide, number)
			return tr
		}
		nextItem, nextPort := c.BItem, c.BPort
		if c.AItem != item || c.APort != other {
			nextItem, nextPort = c.AItem, c.APort
		}
		if nextItem == 0 {
			tr.Hops = append(tr.Hops, Hop{Kind: "cord", Text: "Cable out of the rack to " + c.Exit, CableID: c.ID, Color: c.Color})
			tr.Problem = "the cable leaves the rack again (" + c.Exit + ")"
			return tr
		}
		tr.Hops = append(tr.Hops, Hop{Kind: "cord", Text: cordText(c), CableID: c.ID, Color: c.Color})
		item, port = nextItem, nextPort
	}
	tr.Problem = "too many patch panels in a row"
	return tr
}

func cordText(c *store.RackCable) string {
	s := "Patch cord"
	if c.Color != "" {
		s += " (" + c.Color + ")"
	}
	if c.Label != "" {
		s += " " + c.Label
	}
	return s
}

func (t *tracer) cable(id int64) *store.RackCable {
	for i := range t.in.Cables {
		if t.in.Cables[i].ID == id {
			return &t.in.Cables[i]
		}
	}
	return nil
}

func (t *tracer) portHop(e *End) Hop {
	text := e.Name
	switch {
	case e.Label != "":
		text += " " + e.Label
	case e.Iface != "":
		text += " " + e.Iface
	case e.Port != "":
		text += " port " + strings.TrimLeft(e.Port, "ps")
	}
	return Hop{Kind: "port", Text: text, DeviceID: e.DeviceID, Iface: e.Iface}
}

// rackEnd is a cable's end on a rack item that isn't a patch panel.
func (t *tracer) rackEnd(it *store.RackItem, port string) *End {
	switch port {
	case "bmc":
		dev := t.bmcOf[it.DeviceID]
		if it.DeviceID == "" {
			dev = t.bmcItem[it.ID]
		}
		if dev != "" {
			return t.deviceEnd(dev, "")
		}
	case "nic":
		if it.DeviceID != "" {
			return t.deviceEnd(it.DeviceID, "")
		}
	}
	if it.DeviceID == "" {
		return &End{Name: t.itemName(it), ItemID: it.ID, Port: port, Label: t.socket(it, port), Peers: []Peer{}}
	}
	e := t.deviceEnd(it.DeviceID, t.resolve(it.DeviceID, port))
	e.ItemID, e.Port = it.ID, port
	if !e.Known {
		e.Label = t.socket(it, port)
	}
	return e
}

func (t *tracer) socket(it *store.RackItem, port string) string {
	if t.in.Socket == nil {
		return ""
	}
	return t.in.Socket(*it, port)
}

// resolve maps a drawn port key to an interface: its own name, or "p7" as
// drawn on library gear (the port at index 7).
func (t *tracer) resolve(dev, port string) string {
	if t.ifaces[portRef{dev, port}] != nil {
		return port
	}
	if n, err := strconv.Atoi(strings.TrimPrefix(port, "p")); strings.HasPrefix(port, "p") && err == nil {
		for _, x := range t.byDevice[dev] {
			if x.index == n {
				return x.name
			}
		}
	}
	return port
}

func (t *tracer) deviceEnd(id, iface string) *End {
	e := &End{DeviceID: id, Name: id, Iface: iface, Peers: []Peer{}}
	if d := t.devices[id]; d != nil {
		e.Name, e.Kind = nameOr(d.Name, d.ID), string(d.Kind)
		if iface == "" {
			e.Up = d.Status == "up"
		}
	}
	x := t.ifaces[portRef{id, iface}]
	if x != nil {
		e.Known, e.Up, e.SpeedMbps, e.PoEWatts = true, x.up, x.speed, x.poe
		if x.label != "" && x.label != x.name {
			e.Label = x.name + " (" + x.label + ")"
		}
	}
	if t.in.State == nil {
		return e
	}
	for _, l := range t.in.State.Links {
		var me, far = l.A, l.B
		if me.DeviceID != id {
			me, far = l.B, l.A
		}
		if me.DeviceID != id {
			continue
		}
		if iface != "" && me.Interface != iface && (x == nil || x.bond == "" || me.Interface != x.bond) {
			continue
		}
		p := Peer{DeviceID: far.DeviceID, Name: far.DeviceID, Iface: far.Interface, Source: string(l.Source), Up: l.Status == diff.LinkUp}
		if d := t.devices[far.DeviceID]; d != nil {
			p.Name, p.Kind = nameOr(d.Name, d.ID), string(d.Kind)
		}
		e.Peers = append(e.Peers, p)
	}
	slices.SortFunc(e.Peers, func(a, b Peer) int { return strings.Compare(a.Name, b.Name) })
	return e
}

func nameOr(name, id string) string {
	if name != "" {
		return name
	}
	return id
}

// JackRef names a wall jack port whose cable ends at a device's port.
type JackRef struct {
	FloorID int64  `json:"floor_id"`
	Floor   string `json:"floor"`
	JackID  int64  `json:"jack_id"`
	Port    int    `json:"port"`
	Jack    string `json:"jack"`
}

// JacksAt maps "device/interface" to the wall jacks whose cable ends there:
// what a switch port's page shows.
func JacksAt(in Input, traces []Trace) map[string][]JackRef {
	floorOf := map[int64]int64{}
	for _, f := range in.Floors {
		for _, it := range f.Items {
			floorOf[it.ID] = f.ID
		}
	}
	out := map[string][]JackRef{}
	for _, tr := range traces {
		if tr.End == nil || tr.End.DeviceID == "" || tr.End.Iface == "" {
			continue
		}
		k := tr.End.DeviceID + "/" + tr.End.Iface
		out[k] = append(out[k], JackRef{FloorID: floorOf[tr.JackID], Floor: tr.Floor, JackID: tr.JackID, Port: tr.Port, Jack: tr.Jack})
	}
	return out
}
