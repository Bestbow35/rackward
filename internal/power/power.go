// Package power turns UPS, PDU, plug and server readings into what the Power
// page shows (M21, decision 0036): watts per device, rack and lab, energy and
// cost from the hourly rollups, what each UPS powers (from the feeds the user
// typed in), and the order things shut down in a power cut. Assess is pure;
// Watch (watch.go) is the only I/O here.
//
// Counting rule (no double counting): a reading is a "meter" (UPS output, PDU,
// plug) or a server's own draw. The lab is the sum of meters nothing upstream
// measures (a PDU on a UPS is inside the UPS's output) plus servers on no
// meter. A device draws its own reading, else the plug or PDU outlet that
// feeds only it. A UPS that reports only its load percentage is load × its
// rated power (the UPS's, or the one set on the page): marked estimated.
package power

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// HoursPerMonth is an average month (365.25 × 24 / 12).
const HoursPerMonth = 730.5

// Feed: a device or a rack item (not linked to one) plugged into a UPS, PDU
// or plug, at an outlet if known.
type Feed struct {
	ID         int64  `json:"id"`
	Feed       string `json:"feed"`
	Outlet     string `json:"outlet,omitempty"`
	DeviceID   string `json:"device_id,omitempty"`
	RackItemID int64  `json:"rack_item_id,omitempty"`
}

// Item is a rack item. One in a room has no RackID, and the room's name as Rack.
type Item struct {
	ID       int64  `json:"id"`
	RackID   int64  `json:"rack_id"`
	Rack     string `json:"rack"`
	Kind     string `json:"kind"`
	DeviceID string `json:"device_id,omitempty"`
	Label    string `json:"label,omitempty"`
}

// Rollup is one reading's hour (store.PowerRollup).
type Rollup struct {
	Subject  string
	Hour     time.Time
	WSamples int
	SumW     float64
	LSamples int
	SumLoad  float64
}

// Input is everything Assess needs.
type Input struct {
	Readings []diff.PowerState
	Devices  []diff.Device
	Feeds    []Feed
	Items    []Item
	// Addresses maps an IP to its device (NUT clients).
	Addresses map[string]string
	// Rated is the rated power set on the page, by reading key.
	Rated   map[string]float64
	Rollups []Rollup
	Price   float64 // per kWh
	Now     time.Time
}

// Target is one thing on a feed, with what hangs off it.
type Target struct {
	DeviceID   string   `json:"device_id,omitempty"`
	RackItemID int64    `json:"rack_item_id,omitempty"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"` // the device's kind or the rack item's
	Outlet     string   `json:"outlet,omitempty"`
	Watts      *float64 `json:"watts,omitempty"`
	Up         bool     `json:"up"`
	// Feed is set when the target is itself a PDU or plug (its key).
	Feed     string   `json:"feed,omitempty"`
	Children []Target `json:"children,omitempty"`
}

// Step is one stage of a power cut.
type Step struct {
	At      string   `json:"at"`                // "now", "at low battery", "when the battery is empty"
	AfterS  *float64 `json:"after_s,omitempty"` // from the moment the mains goes, at the current load
	What    string   `json:"what"`
	Targets []string `json:"targets"`
}

// Meter is a reading with its effective watts and what it powers.
type Meter struct {
	diff.PowerState
	DeviceName string   `json:"device_name"`
	Draw       *float64 `json:"draw_w,omitempty"` // effective watts now
	Estimated  bool     `json:"estimated,omitempty"`
	RatedSet   *float64 `json:"rated_set,omitempty"` // rated power set on the page
	Powers     []Target `json:"powers,omitempty"`
	// UPS only.
	Clients  []string `json:"clients,omitempty"` // device names watching it
	Shutdown []Step   `json:"shutdown,omitempty"`
	Avg24h   *float64 `json:"avg_24h_w,omitempty"`
}

// DeviceDraw is what one device (or unlinked rack item) draws.
type DeviceDraw struct {
	DeviceID   string   `json:"device_id,omitempty"`
	RackItemID int64    `json:"rack_item_id,omitempty"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Watts      *float64 `json:"watts,omitempty"`
	Via        string   `json:"via,omitempty"`  // the reading's key
	UPS        []string `json:"ups,omitempty"`  // the UPS keys it is on (through PDUs and plugs)
	Rack       string   `json:"rack,omitempty"` // rack name
	Estimated  bool     `json:"estimated,omitempty"`
}

// Total is a sum of watts.
type Total struct {
	Watts     float64 `json:"watts"`
	Estimated bool    `json:"estimated,omitempty"`
	Meters    int     `json:"meters"` // readings counted
}

// RackTotal is one rack's draw.
type RackTotal struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Total Total  `json:"total"`
	Items int    `json:"items"`
	// Unmeasured counts items with a device that no reading covers.
	Unmeasured int `json:"unmeasured"`
}

// Hour is the lab's average draw in one hour.
type Hour struct {
	Hour  time.Time `json:"hour"`
	Watts float64   `json:"watts"`
}

// View is the Power page.
type View struct {
	Lab       Total        `json:"lab"`
	KWh30d    float64      `json:"kwh_30d"`
	Hours30d  int          `json:"hours_30d"` // hours with data in the last 30 days
	AvgW30d   float64      `json:"avg_w_30d"`
	KWhMonth  float64      `json:"kwh_month"`  // at the 30-day average
	CostMonth float64      `json:"cost_month"` // KWhMonth × price
	UPS       []Meter      `json:"ups"`
	Meters    []Meter      `json:"meters"` // PDUs, plugs, servers
	Devices   []DeviceDraw `json:"devices"`
	Racks     []RackTotal  `json:"racks"`
	// NoUPS: infrastructure that no UPS feeds: it goes off the moment the
	// mains does (or nobody said what powers it).
	NoUPS   []DeviceDraw `json:"no_ups"`
	History []Hour       `json:"history"` // last 7 days, hourly
}

// Watts is a reading's effective watts now: measured, or load × rated.
func Watts(p *diff.PowerState, rated map[string]float64) (*float64, bool) {
	if p.Watts != nil {
		return p.Watts, false
	}
	if r := ratedOf(p, rated); r > 0 && p.LoadPct != nil {
		return model.F(math.Round(*p.LoadPct * r / 100)), true
	}
	return nil, false
}

func ratedOf(p *diff.PowerState, rated map[string]float64) float64 {
	if r, ok := rated[p.Key()]; ok && r > 0 {
		return r
	}
	if p.RatedW != nil {
		return *p.RatedW
	}
	return 0
}

// isFeed: readings that power other things.
func isFeed(kind string) bool {
	return kind == model.PowerUPS || kind == model.PowerPDU || kind == model.PowerPlug
}

type assess struct {
	in      Input
	dev     map[string]*diff.Device
	item    map[int64]*Item
	itemOf  map[string]*Item           // device → its rack item
	reading map[string]*Meter          // key → meter
	byDev   map[string][]*Meter        // device → its feed meters (UPS / PDU / plug)
	server  map[string]*Meter          // device → its own reading
	feeds   map[string][]Feed          // feed key → rows
	onFeed  map[string][]Feed          // target ("d:<id>" / "i:<id>") → rows
	ups     map[string]map[string]bool // target → UPS keys upstream
}

func tkey(f Feed) string {
	if f.DeviceID != "" {
		return "d:" + f.DeviceID
	}
	return fmt.Sprintf("i:%d", f.RackItemID)
}

// Assess builds the Power page.
func Assess(in Input) View {
	a := &assess{in: in, dev: map[string]*diff.Device{}, item: map[int64]*Item{}, itemOf: map[string]*Item{},
		reading: map[string]*Meter{}, byDev: map[string][]*Meter{}, server: map[string]*Meter{},
		feeds: map[string][]Feed{}, onFeed: map[string][]Feed{}, ups: map[string]map[string]bool{}}
	for i := range in.Devices {
		a.dev[in.Devices[i].ID] = &in.Devices[i]
	}
	for i := range in.Items {
		it := &in.Items[i]
		a.item[it.ID] = it
		if it.DeviceID != "" {
			a.itemOf[it.DeviceID] = it
		}
	}
	var meters []*Meter
	for i := range in.Readings {
		p := in.Readings[i]
		m := &Meter{PowerState: p, DeviceName: a.name(p.DeviceID)}
		m.Draw, m.Estimated = Watts(&m.PowerState, in.Rated)
		if r, ok := in.Rated[p.Key()]; ok {
			m.RatedSet = model.F(r)
		}
		a.reading[p.Key()] = m
		meters = append(meters, m)
		if isFeed(p.Kind) {
			a.byDev[p.DeviceID] = append(a.byDev[p.DeviceID], m)
		} else if a.server[p.DeviceID] == nil {
			a.server[p.DeviceID] = m
		}
	}
	for _, f := range in.Feeds {
		a.feeds[f.Feed] = append(a.feeds[f.Feed], f)
		a.onFeed[tkey(f)] = append(a.onFeed[tkey(f)], f)
	}
	a.upstream()

	var v View
	for _, m := range meters {
		if isFeed(m.Kind) {
			m.Powers = a.tree(m.Key(), map[string]bool{m.Key(): true})
		}
		if m.Kind == model.PowerUPS {
			a.shutdown(m)
			v.UPS = append(v.UPS, *m)
		} else {
			v.Meters = append(v.Meters, *m)
		}
	}
	v.Lab = a.total(func(string, int64) bool { return true })
	v.Devices = a.draws()
	v.Racks = a.racks()
	v.NoUPS = a.noUPS()
	a.history(&v)
	for i := range v.UPS {
		v.UPS[i].Avg24h = a.avg(v.UPS[i].Key(), 24)
	}
	for i := range v.Meters {
		v.Meters[i].Avg24h = a.avg(v.Meters[i].Key(), 24)
	}
	return v
}

func (a *assess) name(id string) string {
	if d := a.dev[id]; d != nil {
		for _, s := range []string{d.Name, d.Hostname, d.MgmtIP} {
			if s != "" {
				return s
			}
		}
	}
	return id
}

func (a *assess) itemName(it *Item) string {
	if it.Label != "" {
		return it.Label
	}
	return it.Kind + " in " + it.Rack
}

// upstream finds, for every target, the UPSes above it (through PDUs and
// plugs that are themselves on a UPS).
func (a *assess) upstream() {
	var walk func(feed, ups string, seen map[string]bool)
	walk = func(feed, ups string, seen map[string]bool) {
		for _, f := range a.feeds[feed] {
			t := tkey(f)
			if a.ups[t] == nil {
				a.ups[t] = map[string]bool{}
			}
			a.ups[t][ups] = true
			if f.DeviceID != "" {
				for _, m := range a.byDev[f.DeviceID] {
					if !seen[m.Key()] {
						seen[m.Key()] = true
						walk(m.Key(), ups, seen)
					}
				}
			}
		}
	}
	for k, m := range a.reading {
		if m.Kind == model.PowerUPS {
			walk(k, k, map[string]bool{k: true})
		}
	}
	// A feed whose reading is gone still feeds its targets: keep the key.
	for k := range a.feeds {
		if strings.HasPrefix(k, model.PowerUPS+":") && a.reading[k] == nil {
			walk(k, k, map[string]bool{k: true})
		}
	}
}

// tree lists what a feed powers, with what hangs off PDUs and plugs on it.
func (a *assess) tree(feed string, seen map[string]bool) []Target {
	var out []Target
	for _, f := range a.feeds[feed] {
		t := Target{DeviceID: f.DeviceID, RackItemID: f.RackItemID, Outlet: f.Outlet}
		if f.DeviceID != "" {
			d := a.dev[f.DeviceID]
			t.Name = a.name(f.DeviceID)
			if d != nil {
				t.Kind, t.Up = string(d.Kind), d.Present && d.Status != model.StatusDown
			}
			t.Watts = a.drawOf(f.DeviceID, 0)
			for _, m := range a.byDev[f.DeviceID] {
				if seen[m.Key()] {
					continue
				}
				seen[m.Key()] = true
				t.Feed = m.Key()
				t.Children = append(t.Children, a.tree(m.Key(), seen)...)
				if t.Watts == nil {
					t.Watts = m.Draw
				}
			}
		} else if it := a.item[f.RackItemID]; it != nil {
			t.Name, t.Kind, t.Up = a.itemName(it), it.Kind, true
			t.Watts = a.drawOf("", f.RackItemID)
		} else {
			continue
		}
		out = append(out, t)
	}
	slices.SortStableFunc(out, func(x, y Target) int {
		if c := strings.Compare(x.Outlet, y.Outlet); c != 0 && x.Outlet != "" && y.Outlet != "" {
			return c
		}
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return out
}

// drawOf is what one device or item draws: its own reading, else the plug or
// PDU outlet that feeds only it.
func (a *assess) drawOf(devID string, itemID int64) *float64 {
	w, _, _ := a.draw(devID, itemID)
	return w
}

func (a *assess) draw(devID string, itemID int64) (*float64, string, bool) {
	if devID != "" {
		if m := a.server[devID]; m != nil && m.Draw != nil {
			return m.Draw, m.Key(), m.Estimated
		}
	}
	k := "d:" + devID
	if devID == "" {
		k = fmt.Sprintf("i:%d", itemID)
	}
	for _, f := range a.onFeed[k] {
		m := a.reading[f.Feed]
		if m == nil {
			continue
		}
		switch {
		case m.Kind == model.PowerPlug && len(a.feeds[f.Feed]) == 1 && m.Draw != nil:
			return m.Draw, m.Key(), m.Estimated
		case m.Kind == model.PowerPDU && f.Outlet != "":
			alone := 0
			for _, g := range a.feeds[f.Feed] {
				if g.Outlet == f.Outlet {
					alone++
				}
			}
			for _, o := range m.Outlets {
				if (o.ID == f.Outlet || o.Name == f.Outlet) && o.Watts != nil && alone == 1 {
					return o.Watts, m.Key() + "#" + o.ID, false
				}
			}
		}
	}
	return nil, "", false
}

// fedByMeter: a device sits behind another feed meter (so that meter
// already counts it), directly or through PDUs and plugs, with that meter
// within the scope.
func (a *assess) fedByMeter(t string, in func(string, int64) bool) bool {
	seen := map[string]bool{}
	var up func(t string) bool
	up = func(t string) bool {
		for _, f := range a.onFeed[t] {
			if seen[f.Feed] {
				continue
			}
			seen[f.Feed] = true
			m := a.reading[f.Feed]
			if m == nil {
				continue
			}
			if m.Draw != nil && in(m.DeviceID, 0) || up("d:"+m.DeviceID) {
				return true
			}
		}
		return false
	}
	return up(t)
}

// total sums the roots within a scope (a device ID or rack item ID is in it).
func (a *assess) total(in func(devID string, itemID int64) bool) Total {
	var t Total
	add := func(w *float64, est bool) {
		if w != nil {
			t.Watts += *w
			t.Meters++
			t.Estimated = t.Estimated || est
		}
	}
	for _, m := range a.reading {
		if !in(m.DeviceID, 0) {
			continue
		}
		if a.fedByMeter("d:"+m.DeviceID, in) {
			continue
		}
		if isFeed(m.Kind) {
			add(m.Draw, m.Estimated)
		} else if a.server[m.DeviceID] == m {
			add(m.Draw, m.Estimated)
		}
	}
	// Unlinked rack items measured by a plug / outlet of their own, with
	// that meter outside the scope.
	for id := range a.item {
		if it := a.item[id]; it.DeviceID == "" && in("", id) && !a.fedByMeter(fmt.Sprintf("i:%d", id), in) {
			if w, _, est := a.draw("", id); w != nil {
				add(w, est)
			}
		}
	}
	t.Watts = math.Round(t.Watts)
	return t
}

func (a *assess) draws() []DeviceDraw {
	var out []DeviceDraw
	seen := map[string]bool{}
	add := func(devID string, itemID int64) {
		w, via, est := a.draw(devID, itemID)
		d := DeviceDraw{DeviceID: devID, RackItemID: itemID, Watts: w, Via: via, Estimated: est}
		k := "d:" + devID
		if devID != "" {
			d.Name = a.name(devID)
			if x := a.dev[devID]; x != nil {
				d.Kind = string(x.Kind)
			}
			if it := a.itemOf[devID]; it != nil {
				d.Rack = it.Rack
			}
		} else if it := a.item[itemID]; it != nil {
			k = fmt.Sprintf("i:%d", itemID)
			d.Name, d.Kind, d.Rack = a.itemName(it), it.Kind, it.Rack
		}
		if seen[k] {
			return
		}
		seen[k] = true
		for u := range a.ups[k] {
			d.UPS = append(d.UPS, u)
		}
		slices.Sort(d.UPS)
		if d.Watts == nil && len(d.UPS) == 0 && len(a.onFeed[k]) == 0 {
			return
		}
		out = append(out, d)
	}
	for id := range a.server {
		add(id, 0)
	}
	for _, f := range a.in.Feeds {
		add(f.DeviceID, f.RackItemID)
	}
	slices.SortStableFunc(out, func(x, y DeviceDraw) int {
		xw, yw := -1.0, -1.0
		if x.Watts != nil {
			xw = *x.Watts
		}
		if y.Watts != nil {
			yw = *y.Watts
		}
		if xw != yw {
			if xw > yw {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return out
}

func (a *assess) racks() []RackTotal {
	byRack := map[int64]*RackTotal{}
	var order []int64
	for _, it := range a.in.Items {
		if it.RackID == 0 {
			continue // in a room
		}
		r := byRack[it.RackID]
		if r == nil {
			r = &RackTotal{ID: it.RackID, Name: it.Rack}
			byRack[it.RackID] = r
			order = append(order, it.RackID)
		}
		r.Items++
	}
	var out []RackTotal
	for _, id := range order {
		r := byRack[id]
		in := func(devID string, itemID int64) bool {
			if devID != "" {
				it := a.itemOf[devID]
				return it != nil && it.RackID == id
			}
			it := a.item[itemID]
			return it != nil && it.RackID == id
		}
		r.Total = a.total(in)
		for _, it := range a.in.Items {
			if it.RackID != id || it.DeviceID == "" {
				continue
			}
			if w, _, _ := a.draw(it.DeviceID, 0); w == nil && len(a.byDev[it.DeviceID]) == 0 && !a.fedByMeter("d:"+it.DeviceID, in) {
				r.Unmeasured++
			}
		}
		out = append(out, *r)
	}
	return out
}

// infra: kinds that matter in a power cut.
var infra = map[model.DeviceKind]bool{model.KindSwitch: true, model.KindRouter: true, model.KindServer: true,
	model.KindNAS: true, model.KindAP: true}

func (a *assess) noUPS() []DeviceDraw {
	var out []DeviceDraw
	for _, d := range a.in.Devices {
		if !d.Present || d.Observed || d.ParentID != "" || !infra[d.Kind] || len(a.ups["d:"+d.ID]) > 0 {
			continue
		}
		if len(a.byDev[d.ID]) > 0 {
			continue // a UPS / PDU / plug itself
		}
		w, via, est := a.draw(d.ID, 0)
		x := DeviceDraw{DeviceID: d.ID, Name: a.name(d.ID), Kind: string(d.Kind), Watts: w, Via: via, Estimated: est}
		if it := a.itemOf[d.ID]; it != nil {
			x.Rack = it.Rack
		}
		out = append(out, x)
	}
	slices.SortStableFunc(out, func(x, y DeviceDraw) int { return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
	return out
}

// shutdown lays out a power cut for one UPS: what goes off at once, what
// shuts itself down on low battery (machines watching the UPS, their guests
// first), and what loses power when the battery is empty.
func (a *assess) shutdown(m *Meter) {
	clients := map[string]bool{}
	for _, ip := range m.PowerState.Clients {
		if id := a.in.Addresses[ip]; id != "" {
			clients[id] = true
			m.Clients = append(m.Clients, a.name(id))
		} else {
			m.Clients = append(m.Clients, ip)
		}
	}
	var on []Target
	var flat func(ts []Target)
	flat = func(ts []Target) {
		for _, t := range ts {
			on = append(on, t)
			flat(t.Children)
		}
	}
	flat(m.Powers)

	var steps []Step
	if len(a.noUPS()) > 0 {
		var names []string
		for _, d := range a.noUPS() {
			names = append(names, d.Name)
		}
		steps = append(steps, Step{At: "now", AfterS: model.F(0), What: "not on a UPS: off at once", Targets: names})
	}
	var lowAt, emptyAt *float64
	if m.RuntimeS != nil {
		emptyAt = model.F(*m.RuntimeS)
		low := 0.0
		if m.LowRuntimeS != nil {
			low = *m.LowRuntimeS
		}
		lowAt = model.F(math.Max(0, *m.RuntimeS-low))
	}
	var guests, hosts, rest []string
	for _, t := range on {
		if t.DeviceID != "" && clients[t.DeviceID] {
			for _, g := range a.in.Devices {
				if g.ParentID == t.DeviceID && g.Present && g.Status == model.StatusUp {
					guests = append(guests, a.name(g.ID))
				}
			}
			hosts = append(hosts, t.Name)
			continue
		}
		rest = append(rest, t.Name)
	}
	// Clients the user hasn't put on the UPS still shut down on its signal.
	for id := range clients {
		found := false
		for _, t := range on {
			found = found || t.DeviceID == id
		}
		if !found {
			hosts = append(hosts, a.name(id))
		}
	}
	slices.Sort(hosts)
	if len(guests) > 0 {
		slices.Sort(guests)
		steps = append(steps, Step{At: "at low battery", AfterS: lowAt,
			What: "guests on those hosts stop first", Targets: guests})
	}
	if len(hosts) > 0 {
		steps = append(steps, Step{At: "at low battery", AfterS: lowAt,
			What: "machines watching this UPS shut down", Targets: hosts})
	}
	if len(rest) > 0 {
		steps = append(steps, Step{At: "when the battery is empty", AfterS: emptyAt,
			What: "everything else on it loses power", Targets: rest})
	}
	m.Shutdown = steps
}

// series: per reading key, hour → average watts.
func (a *assess) series() map[string]map[time.Time]float64 {
	out := map[string]map[time.Time]float64{}
	for _, r := range a.in.Rollups {
		m := a.reading[r.Subject]
		var w float64
		switch {
		case r.WSamples > 0:
			w = r.SumW / float64(r.WSamples)
		case r.LSamples > 0 && m != nil && ratedOf(&m.PowerState, a.in.Rated) > 0:
			w = r.SumLoad / float64(r.LSamples) * ratedOf(&m.PowerState, a.in.Rated) / 100
		default:
			continue
		}
		if out[r.Subject] == nil {
			out[r.Subject] = map[time.Time]float64{}
		}
		out[r.Subject][r.Hour.UTC()] = w
	}
	return out
}

func (a *assess) avg(key string, hours int) *float64 {
	s := a.series()[key]
	from := a.in.Now.Add(-time.Duration(hours) * time.Hour)
	var sum float64
	n := 0
	for h, w := range s {
		if !h.Before(from) {
			sum += w
			n++
		}
	}
	if n == 0 {
		return nil
	}
	return model.F(math.Round(sum / float64(n)))
}

// history: the lab's hourly draw (today's counting rule over each hour's
// averages), the last 30 days' energy and the monthly cost.
func (a *assess) history(v *View) {
	s := a.series()
	roots := map[string]bool{}
	all := func(string, int64) bool { return true }
	for k, m := range a.reading {
		if a.fedByMeter("d:"+m.DeviceID, all) {
			continue
		}
		if isFeed(m.Kind) || a.server[m.DeviceID] == m {
			roots[k] = true
		}
	}
	byHour := map[time.Time]float64{}
	for k := range roots {
		for h, w := range s[k] {
			byHour[h] += w
		}
	}
	from30 := a.in.Now.Add(-30 * 24 * time.Hour)
	from7 := a.in.Now.Add(-7 * 24 * time.Hour)
	var sum float64
	for h, w := range byHour {
		if !h.Before(from30) {
			sum += w
			v.Hours30d++
		}
		if !h.Before(from7) {
			v.History = append(v.History, Hour{Hour: h, Watts: math.Round(w)})
		}
	}
	slices.SortFunc(v.History, func(x, y Hour) int { return x.Hour.Compare(y.Hour) })
	v.KWh30d = math.Round(sum/1000*10) / 10
	if v.Hours30d > 0 {
		v.AvgW30d = math.Round(sum / float64(v.Hours30d))
	} else {
		v.AvgW30d = v.Lab.Watts
	}
	v.KWhMonth = math.Round(v.AvgW30d*HoursPerMonth/1000*10) / 10
	v.CostMonth = math.Round(v.KWhMonth*a.in.Price*100) / 100
}
