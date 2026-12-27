// Package assets judges what the lab owns (M24, decision 0039): each asset's
// warranty and end-of-life state, the lab's total cost, the spare-parts bins,
// the devices with no asset record yet, and which warranties to announce
// (warranty_ending). Pure, except Watch, which runs the announcement.
package assets

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Defaults and limits.
const (
	DefaultWarrantyDays = 30  // announce a warranty this many days before it ends
	MaxWarrantyDays     = 365 // the longest warning window
	EOLSoonDays         = 180 // end of life within this many days is "soon"
)

// Warranty and end-of-life states.
const (
	StateNone   = "none"   // no date recorded
	StateOK     = "ok"     // further away than the window
	StateEnding = "ending" // within the window (warranty) / EOLSoonDays (end of life)
	StateEnded  = "ended"  // the date has passed
)

// Why an accepted end of life doesn't hold any more.
const (
	LapsedDate   = "date"   // the date was changed
	LapsedReview = "review" // the day to look at it again has come
)

// acceptedEOL: the user said this asset's end of life is fine, and that still holds; else why not ("" = never said).
func acceptedEOL(a *store.Asset, today time.Time) (holds bool, lapsed string) {
	acc := a.EOLAccepted
	if acc == nil || a.EOL == "" {
		return false, ""
	}
	if acc.For != a.EOL {
		return false, LapsedDate
	}
	if n, ok := DaysUntil(acc.Review, today); ok && n <= 0 {
		return false, LapsedReview
	}
	return true, ""
}

// Device is what the page knows about an inventory device.
type Device struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Kind     model.DeviceKind `json:"kind"`
	Vendor   string           `json:"vendor,omitempty"`
	Model    string           `json:"model,omitempty"`
	Serial   string           `json:"serial,omitempty"`
	Present  bool             `json:"present"`
	Guest    bool             `json:"guest,omitempty"`
	Location string           `json:"location,omitempty"` // its rack, when it's in one
}

// Input is what Build judges.
type Input struct {
	Assets       []store.Asset
	Devices      []Device
	Today        time.Time // the local day (its time of day is ignored)
	WarrantyDays int
}

// Item is one asset as listed.
type Item struct {
	store.Asset
	DeviceName   string `json:"device_name,omitempty"`
	DeviceKind   string `json:"device_kind,omitempty"`
	DeviceGone   bool   `json:"device_gone,omitempty"` // linked to a device no longer in the inventory
	Rack         string `json:"rack,omitempty"`        // where its device is mounted ("rack-01 · U12")
	Discovered   *Facts `json:"discovered,omitempty"`  // what discovery says about its device
	Warranty     string `json:"warranty"`              // none | ok | ending | ended
	WarrantyDays *int   `json:"warranty_days,omitempty"`
	EOLState     string `json:"eol_state"`
	EOLDays      *int   `json:"eol_days,omitempty"`
	EOLLapsed    string `json:"eol_lapsed,omitempty"`  // why its accepted end of life counts again: date | review
	TotalCents   *int64 `json:"total_cents,omitempty"` // price × quantity
	AgeMonths    *int   `json:"age_months,omitempty"`
}

// Facts are a device's vendor, model and serial as discovered.
type Facts struct {
	Vendor string `json:"vendor,omitempty"`
	Model  string `json:"model,omitempty"`
	Serial string `json:"serial,omitempty"`
}

// Money is a sum and how many assets it counts.
type Money struct {
	Cents    int64 `json:"cents"`
	Count    int   `json:"count"`    // assets (records) counted
	Units    int   `json:"units"`    // their quantities added up
	Unpriced int   `json:"unpriced"` // assets without a price (not in Cents)
}

func (m *Money) add(it Item) {
	m.Count++
	m.Units += it.Quantity
	if it.TotalCents == nil {
		m.Unpriced++
		return
	}
	m.Cents += *it.TotalCents
}

// Totals are the lab's costs by status. Owned = in use + spare.
type Totals struct {
	InUse   Money `json:"in_use"`
	Spare   Money `json:"spare"`
	Owned   Money `json:"owned"`
	Retired Money `json:"retired"`
	All     Money `json:"all"`
}

// Group is a location's or a bin's assets.
type Group struct {
	Name  string  `json:"name"` // "" = not recorded
	Cost  Money   `json:"cost"`
	Items []int64 `json:"items"` // asset IDs
}

// View is the Assets page.
type View struct {
	Items        []Item   `json:"items"`
	Totals       Totals   `json:"totals"`
	Warranties   []int64  `json:"warranties"` // assets with a warranty date, not retired, soonest end first
	EndOfLife    []int64  `json:"end_of_life"`
	Locations    []Group  `json:"locations"` // owned assets by location
	Bins         []Group  `json:"bins"`      // spares by bin
	Untracked    []Device `json:"untracked"` // physical devices with no asset record
	Devices      []Device `json:"devices"`   // every non-guest device (for the form)
	WarrantyDays int      `json:"warranty_window_days"`
	Counts       Counts   `json:"counts"`
}

// Counts sum up the warranties and end-of-life dates.
type Counts struct {
	WarrantyActive int `json:"warranty_active"`
	WarrantyEnding int `json:"warranty_ending"`
	WarrantyEnded  int `json:"warranty_ended"`
	WarrantyNone   int `json:"warranty_none"`
	EOLSoon        int `json:"eol_soon"`
	EOLPast        int `json:"eol_past"`
	EOLAccepted    int `json:"eol_accepted"` // near or past it and fine (decision 0163): in neither of the others
}

// day is a date's day number, for differences in whole days.
func day(t time.Time) int {
	y, m, d := t.Date()
	return int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

// DaysUntil is how many days from today until a YYYY-MM-DD date (negative =
// past); ok false when the date is empty or invalid.
func DaysUntil(date string, today time.Time) (int, bool) {
	if date == "" {
		return 0, false
	}
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return 0, false
	}
	return day(t) - day(today), true
}

// WarrantyState of a date with the warning window.
func WarrantyState(until string, today time.Time, window int) (string, *int) {
	n, ok := DaysUntil(until, today)
	switch {
	case !ok:
		return StateNone, nil
	case n < 0:
		return StateEnded, &n
	case n <= window:
		return StateEnding, &n
	}
	return StateOK, &n
}

// Window is a stored warning window, or the default.
func Window(v string) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 1 || n > MaxWarrantyDays {
		return DefaultWarrantyDays
	}
	return n
}

// Build judges the assets.
func Build(in Input) View {
	window := in.WarrantyDays
	if window < 1 || window > MaxWarrantyDays {
		window = DefaultWarrantyDays
	}
	v := View{Items: []Item{}, Warranties: []int64{}, EndOfLife: []int64{}, Locations: []Group{}, Bins: []Group{},
		Untracked: []Device{}, Devices: []Device{}, WarrantyDays: window}
	devs := map[string]Device{}
	for _, d := range in.Devices {
		devs[d.ID] = d
		if !d.Guest {
			v.Devices = append(v.Devices, d)
		}
	}
	slices.SortFunc(v.Devices, func(a, b Device) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	tracked := map[string]bool{}
	loc, bins := map[string]*Group{}, map[string]*Group{}
	for _, a := range in.Assets {
		it := Item{Asset: a}
		if a.DeviceID != "" {
			tracked[a.DeviceID] = true
			if d, ok := devs[a.DeviceID]; ok {
				it.DeviceName, it.DeviceKind, it.DeviceGone, it.Rack = d.Name, string(d.Kind), !d.Present, d.Location
				if d.Vendor != "" || d.Model != "" || d.Serial != "" {
					it.Discovered = &Facts{Vendor: d.Vendor, Model: d.Model, Serial: d.Serial}
				}
			} else {
				it.DeviceGone = true
			}
		}
		if a.PriceCents != nil {
			t := *a.PriceCents * int64(a.Quantity)
			it.TotalCents = &t
		}
		if n, ok := DaysUntil(a.Purchased, in.Today); ok && n <= 0 {
			m := months(a.Purchased, in.Today)
			it.AgeMonths = &m
		}
		it.Warranty, it.WarrantyDays = WarrantyState(a.WarrantyUntil, in.Today, window)
		it.EOLState, it.EOLDays = WarrantyState(a.EOL, in.Today, EOLSoonDays)
		fine, lapsed := acceptedEOL(&a, in.Today)
		it.EOLLapsed = lapsed
		if a.Status != store.AssetRetired {
			switch it.Warranty {
			case StateOK:
				v.Counts.WarrantyActive++
			case StateEnding:
				v.Counts.WarrantyEnding++
			case StateEnded:
				v.Counts.WarrantyEnded++
			default:
				v.Counts.WarrantyNone++
			}
			switch {
			case fine && (it.EOLState == StateEnding || it.EOLState == StateEnded):
				v.Counts.EOLAccepted++
			case it.EOLState == StateEnding:
				v.Counts.EOLSoon++
			case it.EOLState == StateEnded:
				v.Counts.EOLPast++
			}
		}
		v.Items = append(v.Items, it)

		v.Totals.All.add(it)
		switch a.Status {
		case store.AssetInUse:
			v.Totals.InUse.add(it)
			v.Totals.Owned.add(it)
		case store.AssetSpare:
			v.Totals.Spare.add(it)
			v.Totals.Owned.add(it)
		default:
			v.Totals.Retired.add(it)
		}
		if a.Status == store.AssetRetired {
			continue
		}
		where := a.Location
		if where == "" && a.DeviceID != "" {
			where = devs[a.DeviceID].Location
		}
		addTo(loc, where, it)
		if a.Status == store.AssetSpare || a.Bin != "" {
			addTo(bins, a.Bin, it)
		}
	}
	byID := map[int64]Item{}
	for _, it := range v.Items {
		byID[it.ID] = it
		if it.Status == store.AssetRetired {
			continue
		}
		if it.WarrantyDays != nil {
			v.Warranties = append(v.Warranties, it.ID)
		}
		if it.EOLDays != nil {
			v.EndOfLife = append(v.EndOfLife, it.ID)
		}
	}
	soonest := func(days func(Item) *int) func(a, b int64) int {
		return func(a, b int64) int { return cmp.Or(cmp.Compare(*days(byID[a]), *days(byID[b])), cmp.Compare(a, b)) }
	}
	slices.SortFunc(v.Warranties, soonest(func(it Item) *int { return it.WarrantyDays }))
	slices.SortFunc(v.EndOfLife, soonest(func(it Item) *int { return it.EOLDays }))
	v.Locations, v.Bins = groups(loc), groups(bins)
	for _, d := range v.Devices {
		if !tracked[d.ID] && d.Present && d.Kind != model.KindClient {
			v.Untracked = append(v.Untracked, d)
		}
	}
	return v
}

func addTo(m map[string]*Group, name string, it Item) {
	g := m[name]
	if g == nil {
		g = &Group{Name: name, Items: []int64{}}
		m[name] = g
	}
	g.Cost.add(it)
	g.Items = append(g.Items, it.ID)
}

// groups sorted by name, the unnamed one last.
func groups(m map[string]*Group) []Group {
	out := make([]Group, 0, len(m))
	for _, g := range m {
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b Group) int {
		if (a.Name == "") != (b.Name == "") {
			if a.Name == "" {
				return 1
			}
			return -1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// months from a YYYY-MM-DD date to today, whole months.
func months(date string, today time.Time) int {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return 0
	}
	y, m, d := today.Date()
	n := (y-t.Year())*12 + int(m) - int(t.Month())
	if d < t.Day() {
		n--
	}
	return max(n, 0)
}

// Due are the warranty_ending events to raise now: an asset that isn't
// retired, whose warranty ends within the window (or ended in the last
// window's days, after it was recorded: nobody was told) and whose date wasn't
// announced yet.
func Due(list []store.Asset, now time.Time, window int) []store.WarrantyMark {
	if window < 1 || window > MaxWarrantyDays {
		window = DefaultWarrantyDays
	}
	today := now.Local()
	var out []store.WarrantyMark
	for _, a := range list {
		if a.Status == store.AssetRetired || a.WarrantyUntil == "" || a.WarnedFor == a.WarrantyUntil {
			continue
		}
		n, ok := DaysUntil(a.WarrantyUntil, today)
		if !ok || n > window || n < -window {
			continue
		}
		if n < 0 && a.CreatedAt.Local().Format(time.DateOnly) > a.WarrantyUntil {
			continue // typed in after it ended: nothing to warn about
		}
		var when string
		switch {
		case n > 1:
			when = fmt.Sprintf("ends in %d days (%s)", n, a.WarrantyUntil)
		case n == 1:
			when = "ends tomorrow (" + a.WarrantyUntil + ")"
		case n == 0:
			when = "ends today (" + a.WarrantyUntil + ")"
		default:
			when = "ended on " + a.WarrantyUntil
		}
		out = append(out, store.WarrantyMark{AssetID: a.ID, Until: a.WarrantyUntil, Event: model.Event{
			TS: now, Kind: model.EventWarrantyEnding, DeviceID: a.DeviceID, Subject: Subject(a.ID),
			Summary: a.Name + ": warranty " + when,
			After:   map[string]any{"warranty_until": a.WarrantyUntil, "days_left": n, "name": a.Name},
		}})
	}
	return out
}

// Subject names an asset in events.
func Subject(id int64) string { return "asset:" + strconv.FormatInt(id, 10) }
