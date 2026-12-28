// Rackward's own widgets (decision 0101): cards people put on Home that read
// no app. They send no request: the clock and note are drawn by the page,
// "needs attention" from what Home already carries, and the overview counts
// what Rackward holds.

package widgets

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/Bestbow35/rackward/internal/diff"
	"github.com/Bestbow35/rackward/internal/model"
)

// Clock is a clock's value: the page draws it, ticking.
type Clock struct {
	Zone    string `json:"zone"`  // "" = the browser's own
	Hours   string `json:"hours"` // auto | 24 | 12
	Seconds bool   `json:"seconds"`
	Label   string `json:"label,omitempty"`
}

// attentionRows is how many problems the card lists unless told otherwise.
const attentionRows = 5

// Attention is what the "needs attention" card lists: how many rows, and the
// kinds of problem it can leave out (decision 0114). Home's answer carries the
// problems themselves; the page picks from them.
type Attention struct {
	Max         int  `json:"max"`
	Stalled     bool `json:"stalled"`
	AppMessages bool `json:"app_messages"`
}

// switchedOn reads a bool input that is on unless told otherwise; YAML written
// by hand may say off or no.
func switchedOn(c *Conf, name string) bool {
	switch strings.ToLower(strings.TrimSpace(c.In(name))) {
	case "false", "off", "no":
		return false
	}
	return true
}

// maxNote is how long a note's text may be (bytes).
const maxNote = 4000

var zoneName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+/-]{1,60}$`)

// clockExtra are the clock's places beside the first.
var clockExtra = []string{"zone2", "zone3"}

func clockOfZone(zone, label string, c *Conf) (any, error) {
	if zone != "" {
		if !zoneName.MatchString(zone) { // whether it exists, the browser knows: the server may have no zone list
			return nil, errorText("a time zone is written like Europe/Berlin")
		}
		if label == "" {
			_, city, _ := strings.Cut(zone, "/")
			label = strings.ReplaceAll(defaultStr(city, zone), "_", " ")
		}
	}
	return Clock{Zone: zone, Hours: defaultStr(c.In("hours"), "auto"), Seconds: c.In("seconds") == "true", Label: label}, nil
}

// page is an adapter for what the page itself draws.
var page = AdapterFunc(func(context.Context, *Client, *Conf, []string) (Docs, error) { return Docs{"page": true}, nil })

func init() {
	from := []string{"page"}
	clock := []Field{{Key: "clock", Label: "Clock", Format: FClock, Default: true, From: from, Value: func(_ Docs, c *Conf) (any, error) {
		return clockOfZone(strings.TrimSpace(c.In("zone")), strings.TrimSpace(c.In("label")), c)
	}}}
	for i, in := range clockExtra {
		clock = append(clock, Field{Key: "clock" + itoa(i+2), Label: "Clock " + itoa(i+2), Format: FClock, Default: true, Optional: true,
			From: from, Value: func(_ Docs, c *Conf) (any, error) {
				z := strings.TrimSpace(c.In(in))
				if z == "" {
					return nil, errAbsent
				}
				return clockOfZone(z, "", c)
			}})
	}
	register(&Def{
		Slug: "clock", Name: "Clock", Own: true, Local: true, NoURL: true, Upstream: "Rackward", MinInterval: 900,
		Inputs: []Input{
			{Name: "zone", Label: "Time zone", Type: "zone", Help: "Empty: the time where you are."},
			{Name: "label", Label: "Name", Type: "text", Help: "Shown under the time (optional)."},
			{Name: "zone2", Label: "Second time zone", Type: "zone"},
			{Name: "zone3", Label: "Third time zone", Type: "zone"},
			{Name: "hours", Label: "Hours", Type: "select", Options: []string{"auto", "24", "12"}, Default: "auto"},
			{Name: "seconds", Label: "Show seconds", Type: "bool", Default: "false"},
		},
		Adapter: page, Fields: clock,
		Guide: Guide{
			Needs:    "Nothing.",
			Steps:    []string{"Pick a time zone, or leave it empty for the time where you are. Add up to two more places."},
			ReadOnly: "No request is sent: your browser draws the time from its own clock.",
			Failures: []string{"The time is off: the clock of the device you look at it on is off."},
		},
	})
	register(&Def{
		Slug: "note", Name: "Note", Own: true, Local: true, NoURL: true, Upstream: "Rackward", MinInterval: 900,
		Inputs:  []Input{required(Input{Name: "text", Label: "Text", Type: "textarea", Help: "Web addresses in it become links."})},
		Adapter: page,
		Fields: []Field{{Key: "note", Label: "Note", Format: FNote, Default: true, From: from, Value: func(_ Docs, c *Conf) (any, error) {
			return strings.TrimSpace(c.In("text")), nil
		}}},
		Guide: Guide{
			Needs:    "Nothing.",
			Steps:    []string{"Type what should be on the card. For longer notes with history, use Rackward's Notes page."},
			ReadOnly: "No request is sent. Everyone who can open Rackward can read it: don't keep passwords in it.",
			Failures: []string{"It is cut short: a note here holds up to 4,000 characters."},
		},
	})
	register(&Def{
		Slug: "attention", Name: "Needs attention", Own: true, Local: true, NoURL: true, Upstream: "Rackward",
		Inputs: []Input{
			{Name: "stalled", Label: "Stalled downloads", Type: "bool", Default: "true", Help: "Media requests that are stuck."},
			{Name: "app_messages", Label: "App messages", Type: "bool", Default: "true", Help: "What media apps report about themselves."},
		},
		Adapter: page, ListLen: attentionRows,
		Fields: []Field{{Key: "attention", Label: "Needs attention", Format: FAttention, Default: true, From: from,
			Value: func(_ Docs, c *Conf) (any, error) {
				n := c.ListLen
				if n <= 0 {
					n = attentionRows
				}
				return Attention{Max: n, Stalled: switchedOn(c, "stalled"), AppMessages: switchedOn(c, "app_messages")}, nil
			}}},
		Guide: Guide{
			Needs: "Nothing: it lists what Rackward found wrong, with or without alert rules.",
			Steps: []string{"Add it. It shows what is down, full, failing or stuck now, the most important first, and says so when all is well.",
				"Turn off Stalled downloads or App messages to leave those out of this card. The Media page and your alerts don't change."},
			ReadOnly: "No request is sent: it shows what Rackward already holds.",
			Failures: []string{"Something is missing: only what a source or media app you set up reports can show here.",
				"It says some are hidden: Stalled downloads or App messages is off in the card's settings."},
		},
	})

	lab := []string{"lab"}
	register(&Def{
		Slug: "overview", Name: "Network overview", Own: true, Info: true, Local: true, NoURL: true, Upstream: "Rackward",
		Adapter: AdapterFunc(func(ctx context.Context, _ *Client, c *Conf, _ []string) (Docs, error) {
			st := &diff.State{} // nothing found yet
			if c.Store != nil {
				var err error
				if st, err = c.Store.LoadState(ctx); err != nil {
					return nil, err
				}
			}
			return Docs{"lab": overview(st)}, nil
		}),
		Fields: []Field{
			{Key: "devices", Label: "Devices", Format: FText, Default: true, From: lab, Path: "devices"},
			{Key: "offline", Label: "Offline", Format: FNumber, From: lab, Path: "offline"},
			{Key: "guests", Label: "Guests", Format: FText, Default: true, From: lab, Path: "guests"},
			{Key: "ports", Label: "Ports", Format: FText, From: lab, Path: "ports"},
			{Key: "wifi", Label: "Wi-Fi", Format: FNumber, Default: true, From: lab, Path: "wifi"},
			{Key: "leases", Label: "Leases", Format: FNumber, From: lab, Path: "leases"},
			{Key: "fullest", Label: "Storage", Format: FPercent, Default: true, From: lab, Optional: true, Value: func(d Docs, _ *Conf) (any, error) {
				v, ok := num(get(d, "lab", "fullest"))
				if !ok {
					return nil, errAbsent
				}
				return v, nil
			}},
			{Key: "health", Label: "Warnings", Format: FNumber, From: lab, Path: "health"},
		},
		Guide: Guide{
			Needs:    "Nothing: it counts what Rackward holds.",
			Steps:    []string{"Add it and pick the figures to show."},
			ReadOnly: "No request is sent: it shows what Rackward already holds.",
			Failures: []string{"Devices, guests and ports read as up / all; Storage is the fullest pool.", "A figure is 0 or missing: no source you set up reports it."},
		},
	})
}

// overview counts what Rackward holds about the whole network.
func overview(st *diff.State) map[string]any {
	var devUp, dev, off, run, guests, up, ports, wifi, leases, warn int
	for _, d := range st.Devices {
		switch {
		case !d.Present && !d.IsGuest():
			continue
		case d.IsGuest():
			if d.Present && d.GuestKind != model.GuestApp {
				guests++
				if d.Status == model.StatusUp {
					run++
				}
			}
			continue
		}
		dev++
		if d.Status == model.StatusUp {
			devUp++
		}
		if d.Status == model.StatusDown {
			off++
		}
	}
	for _, f := range st.Interfaces {
		if f.PortIndex > 0 {
			ports++
			if f.OperUp {
				up++
			}
		}
	}
	wifi, _ = st.CountWiFi(func(*diff.WiFiState) bool { return true })
	for _, r := range st.Routers {
		leases += len(r.Leases)
	}
	for _, d := range st.DNS {
		if d.DHCP {
			leases += len(d.Leases)
		}
	}
	m := map[string]any{}
	for _, h := range st.Health {
		if h.Status == model.HealthWarning || h.Status == model.HealthDegraded {
			warn++
		}
		if (h.Kind == model.HealthPool || h.Kind == model.HealthStorage) && h.UsedPct != nil {
			if f, ok := m["fullest"].(float64); !ok || *h.UsedPct > f {
				m["fullest"] = *h.UsedPct
			}
		}
	}
	of := func(a, b int) string { return fmt.Sprintf("%d / %d", a, b) }
	m["devices"], m["guests"], m["ports"] = of(devUp, dev), of(run, guests), of(up, ports)
	m["offline"], m["wifi"], m["leases"], m["health"] = float64(off), float64(wifi), float64(leases), float64(warn)
	return m
}
