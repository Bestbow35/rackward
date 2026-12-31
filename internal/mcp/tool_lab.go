package mcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

func init() {
	tools = append(tools,
		&tool{Name: "search", Title: "Search the lab",
			About: "Find devices, services and notes by name, address, MAC, model or serial. Start here when a name isn't exact.",
			Params: append([]param{{Name: "query", Type: "string", Required: true,
				About: "Text to look for, e.g. a name, an IP address or a MAC."}}, pageParams...),
			run: searchTool},
		&tool{Name: "device", Title: "One device",
			About: "Everything Rackward knows about one device: identity, addresses, ports and cables, Wi-Fi, where it is " +
				"(rack, floor, host), guests, services, health, versions and notes.",
			Params: []param{{Name: "device", Type: "string", Required: true, About: "The device's name, address, MAC or ID."}},
			run:    deviceTool},
		&tool{Name: "what_changed", Title: "What changed",
			About: "Changes Rackward recorded, newest first: devices appearing or going, cables moving, addresses, versions, " +
				"configs, services going down and up. For the whole lab or one device.",
			Params: append([]param{
				{Name: "since", Type: "string", About: "How far back: 24h, 7d, 30d, or a date (2026-12-01). Default 7d."},
				{Name: "device", Type: "string", About: "Only this device (name, address or ID)."},
			}, pageParams...),
			run: whatChangedTool},
		&tool{Name: "impact", Title: "Blast radius",
			About: "What goes down if a device or service dies: the devices cut off or running on it, the services, media " +
				"apps and domains with them, and devices that lose one of two paths.",
			Params: []param{
				{Name: "device", Type: "string", About: "The device that dies (name, address or ID)."},
				{Name: "service", Type: "string", About: "Or the service that dies (\"device · name\", or its number)."},
			},
			run: impactTool},
		&tool{Name: "why_down", Title: "Why is it down",
			About: "Why a device or service is down: its status and since when, the open alerts with their root cause, what " +
				"it hangs off (cables, host) and its latest events. Without arguments: everything down now.",
			Params: []param{
				{Name: "device", Type: "string", About: "A device (name, address or ID)."},
				{Name: "service", Type: "string", About: "Or a service (\"device · name\", or its number)."},
			},
			run: whyDownTool},
		&tool{Name: "alerts", Title: "Alerts",
			About:  "Incidents: what went wrong, the root cause Rackward found, when it opened and cleared.",
			Params: append([]param{{Name: "open_only", Type: "boolean", About: "Only incidents not resolved yet (default true)."}}, pageParams...),
			run:    alertsTool},
		&tool{Name: "find", Title: "Find an address",
			About: "Who has an IP address or MAC: the device, its subnet and DHCP lease, the switch port it's plugged into " +
				"and the wall jack on the way, or its Wi-Fi access point.",
			Params: []param{{Name: "address", Type: "string", Required: true, About: "An IPv4/IPv6 address or a MAC."}},
			run:    findTool},
	)
}

func searchTool(ctx context.Context, r Reader, a args) (O, error) {
	text := a.str("query")
	low := strings.ToLower(text)
	devs, err := devices(ctx, r, text)
	if err != nil {
		return nil, err
	}
	var dv []O
	for _, d := range devs {
		dv = append(dv, O{{"name", d.Name}, {"kind", d.kind()}, {"model", d.model()}, {"address", d.MgmtIP},
			{"status", d.status()}, {"id", d.ID}})
	}
	svcs, _, err := services(ctx, r)
	if err != nil {
		return nil, err
	}
	var sv []O
	for _, v := range svcs {
		if strings.Contains(strings.ToLower(v.label()), low) || strings.Contains(strings.ToLower(v.Check.Target), low) {
			sv = append(sv, O{{"name", v.label()}, {"status", v.Check.Status}, {"check", v.Check.Kind + " " + v.Check.Target}, {"id", v.ID}})
		}
	}
	var notes struct {
		Notes []note `json:"notes"`
	}
	if err := getJSON(ctx, r, q("/api/notes", "q", text), &notes); err != nil && !unavailable(err) {
		return nil, err
	}
	var nv []O
	for _, n := range notes.Notes {
		nv = append(nv, O{{"title", n.Title}, {"about", n.about()}, {"snippet", n.Snippet}, {"id", n.ID}})
	}
	dp, df, err := page(a, dv)
	if err != nil {
		return nil, err
	}
	sp, _, _ := page(args{"limit": a["limit"]}, sv)
	np, _, _ := page(args{"limit": a["limit"]}, nv)
	out := O{{"query", text}, {"devices", dp}}
	out = append(out, prefixed("devices_", df)...)
	return append(out, F{"services", sp}, F{"services_total", len(sv)}, F{"notes", np}, F{"notes_total", len(nv)}), nil
}

func prefixed(p string, fs []F) []F {
	out := make([]F, len(fs))
	for i, f := range fs {
		out[i] = F{p + f.K, f.V}
	}
	return out
}

// unavailable: a part of the store this Rackward doesn't have (503).
func unavailable(err error) bool {
	var he *HTTPError
	return errors.As(err, &he) && he.Status == http.StatusServiceUnavailable
}

type end struct {
	DeviceID  string `json:"device_id"`
	Label     string `json:"label"`
	SpeedMbps int    `json:"speed_mbps"`
}

type deviceLink struct {
	Status     string `json:"status"`
	SpeedMbps  int    `json:"speed_mbps"`
	Local      end    `json:"local"`
	Remote     end    `json:"remote"`
	RemoteName string `json:"remote_name"`
}

type wireless struct {
	APName     string `json:"ap_name"`
	DeviceName string `json:"device_name"`
	DeviceID   string `json:"device_id"`
	Band       string `json:"band"`
	SignalDBm  int    `json:"signal_dbm"`
	Quality    string `json:"quality"`
}

// signal is nil when nothing measured it (decision 0136).
func (w wireless) signal() any {
	if w.SignalDBm == 0 {
		return nil
	}
	return w.SignalDBm
}

type detail struct {
	listDevice
	OS         string `json:"os"`
	OSVersion  string `json:"os_version"`
	ParentName string `json:"parent_name"`
	Sources    []string
	FirstSeen  string `json:"first_seen"`
	LastSeen   string `json:"last_seen"`
	Place      *struct {
		Rack  string `json:"rack"`
		Floor string `json:"floor"`
	} `json:"place"`
	Addresses []struct {
		IP        string `json:"ip"`
		PrefixLen int    `json:"prefix_len"`
		Interface string `json:"interface"`
		VLAN      int    `json:"vlan"`
	} `json:"addresses"`
	Links    []deviceLink `json:"links"`
	Guests   []listDevice `json:"guests"`
	Services []service    `json:"services"`
	Health   []struct {
		Kind    string `json:"kind"`
		Name    string `json:"name"`
		Status  string `json:"status"`
		Summary string `json:"summary"`
	} `json:"health"`
	Wireless  []wireless `json:"wireless"`
	ChecksOff bool       `json:"checks_off"`
}

func deviceDetail(ctx context.Context, r Reader, id string) (detail, error) {
	var d detail
	err := getJSON(ctx, r, "/api/devices/"+pathEscape(id), &d)
	return d, err
}

func pathEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "%", "%25"), "/", "%2F")
}

func linkO(l deviceLink) O {
	local := l.Local.Label
	if local == "" {
		local = "port unknown"
	}
	far := l.Remote.Label
	if far == "" {
		far = "port unknown"
	}
	var speed any
	if l.SpeedMbps > 0 {
		speed = speedText(l.SpeedMbps)
	}
	return O{{"port", local}, {"to", l.RemoteName + " " + far}, {"speed", speed}, {"status", l.Status}}
}

func speedText(mbps int) string {
	if mbps >= 1000 {
		return strconv.FormatFloat(float64(mbps)/1000, 'f', -1, 64) + " Gb/s"
	}
	return strconv.Itoa(mbps) + " Mb/s"
}

const maxListed = 40 // items a single-device answer lists per section

func capped[T any](list []T) ([]T, any) {
	if len(list) <= maxListed {
		return list, nil
	}
	return list[:maxListed], fmt.Sprintf("%d more", len(list)-maxListed)
}

func deviceTool(ctx context.Context, r Reader, a args) (O, error) {
	ld, err := resolveDevice(ctx, r, a.str("device"))
	if err != nil {
		return nil, err
	}
	d, err := deviceDetail(ctx, r, ld.ID)
	if err != nil {
		return nil, err
	}
	var addrs []string
	for _, x := range d.Addresses {
		s := x.IP
		if x.PrefixLen > 0 {
			s += "/" + strconv.Itoa(x.PrefixLen)
		}
		if x.Interface != "" {
			s += " on " + x.Interface
		}
		if x.VLAN > 0 {
			s += " (VLAN " + strconv.Itoa(x.VLAN) + ")"
		}
		addrs = append(addrs, s)
	}
	var links []O
	for _, l := range d.Links {
		links = append(links, linkO(l))
	}
	links, moreLinks := capped(links)
	var wifi []O
	for _, w := range d.Wireless {
		if w.DeviceID == d.ID {
			wifi = append(wifi, O{{"access_point", w.APName}, {"band", w.Band}, {"signal_dbm", w.signal()}, {"quality", w.Quality}})
		} else {
			wifi = append(wifi, O{{"client", w.DeviceName}, {"band", w.Band}, {"signal_dbm", w.signal()}})
		}
	}
	wifi, moreWifi := capped(wifi)
	var guests []O
	for _, g := range d.Guests {
		guests = append(guests, O{{"name", g.Name}, {"kind", g.kind()}, {"status", g.status()}, {"in_use", g.Usage.o()}})
	}
	guests, moreGuests := capped(guests)
	var svcs []O
	for _, v := range d.Services {
		svcs = append(svcs, O{{"name", v.label()}, {"status", v.Check.Status}, {"uptime_24h", pct(v.Uptime["24h"])},
			{"check", v.Check.Kind + " " + v.Check.Target}, {"id", v.ID}})
	}
	svcs, moreSvcs := capped(svcs)
	var health []O
	ok := 0
	for _, h := range d.Health {
		if h.Status == "ok" {
			ok++
			continue
		}
		health = append(health, O{{"name", h.Name}, {"kind", h.Kind}, {"status", h.Status}, {"summary", h.Summary}})
	}
	health, moreHealth := capped(health)
	var versions struct {
		Items []struct {
			Name    string `json:"name"`
			Kind    string `json:"kind"`
			Version string `json:"version"`
			Status  string `json:"status"`
			Latest  string `json:"latest"`
		} `json:"items"`
	}
	if err := getJSON(ctx, r, "/api/devices/"+pathEscape(d.ID)+"/versions", &versions); err != nil && !unavailable(err) {
		return nil, err
	}
	var vers []O
	for _, v := range versions.Items {
		vers = append(vers, O{{"name", v.Name}, {"kind", v.Kind}, {"version", v.Version}, {"status", v.Status}, {"latest", v.Latest}})
	}
	vers, moreVers := capped(vers)
	var notes struct {
		Notes     []note `json:"notes"`
		Mentioned []note `json:"mentioned"`
	}
	if err := getJSON(ctx, r, q("/api/notes", "device", d.ID), &notes); err != nil && !unavailable(err) {
		return nil, err
	}
	var ns []O
	for _, n := range append(notes.Notes, notes.Mentioned...) {
		ns = append(ns, O{{"title", n.Title}, {"kind", n.Kind}, {"id", n.ID}})
	}
	ns, moreNotes := capped(ns)
	var place O
	if d.Place != nil {
		place = O{{"rack", d.Place.Rack}, {"floor", d.Place.Floor}}
	}
	osText := strings.TrimSpace(d.OS + " " + d.OSVersion)
	out := O{{"name", d.Name}, {"kind", d.kind()}, {"model", d.model()}, {"serial", d.Serial}, {"os", osText},
		{"status", d.status()}, {"host", d.ParentName}, {"in_use", d.Usage.o()}, {"place", place}, {"addresses", addrs}, {"macs", d.MACs},
		{"cables", links}, {"cables_more", moreLinks}, {"wifi", wifi}, {"wifi_more", moreWifi},
		{"guests", guests}, {"guests_more", moreGuests}, {"services", svcs}, {"services_more", moreSvcs}}
	if d.ChecksOff {
		out = append(out, F{"service_checks", "off in Rackward's config: statuses are paused"})
	}
	if len(d.Health) > 0 {
		out = append(out, F{"health_ok", ok}, F{"health_problems", health}, F{"health_more", moreHealth})
	}
	return append(out, F{"versions", vers}, F{"versions_more", moreVers}, F{"notes", ns}, F{"notes_more", moreNotes},
		F{"sources", d.Sources}, F{"first_seen", d.FirstSeen}, F{"last_seen", d.LastSeen}, F{"id", d.ID}), nil
}

type event struct {
	ID       int64  `json:"id"`
	TS       string `json:"ts"`
	Kind     string `json:"kind"`
	DeviceID string `json:"device_id"`
	Summary  string `json:"summary"`
}

// parseSince reads "24h", "7d", "2w" or a date.
func parseSince(s string, now time.Time) (time.Time, error) {
	if s == "" {
		s = "7d"
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	if n, err := strconv.Atoi(s[:len(s)-1]); err == nil && n > 0 {
		switch s[len(s)-1] {
		case 'm':
			return now.Add(-time.Duration(n) * time.Minute), nil
		case 'h':
			return now.Add(-time.Duration(n) * time.Hour), nil
		case 'd':
			return now.AddDate(0, 0, -n), nil
		case 'w':
			return now.AddDate(0, 0, -7*n), nil
		}
	}
	return time.Time{}, badArg("since must be like 24h, 7d, 2w or a date (2026-12-01), not %q", s)
}

// maxEvents caps how far back what_changed reads.
const maxEvents = 2000

// eventsSince reads events newest first until they're older than since.
func eventsSince(ctx context.Context, r Reader, device string, since time.Time) ([]event, bool, error) {
	var out []event
	before := ""
	for len(out) < maxEvents {
		var resp struct {
			Events     []event `json:"events"`
			NextBefore int64   `json:"next_before"`
		}
		if err := getJSON(ctx, r, q("/api/events", "device", device, "limit", "500", "before", before), &resp); err != nil {
			return nil, false, err
		}
		for _, e := range resp.Events {
			t, err := time.Parse(time.RFC3339Nano, e.TS)
			if err == nil && t.Before(since) {
				return out, false, nil
			}
			out = append(out, e)
		}
		if resp.NextBefore == 0 {
			return out, false, nil
		}
		before = strconv.FormatInt(resp.NextBefore, 10)
	}
	return out, true, nil
}

func whatChangedTool(ctx context.Context, r Reader, a args) (O, error) {
	since, err := parseSince(a.str("since"), time.Now())
	if err != nil {
		return nil, err
	}
	devID, devName := "", ""
	if ref := a.str("device"); ref != "" {
		d, err := resolveDevice(ctx, r, ref)
		if err != nil {
			return nil, err
		}
		devID, devName = d.ID, d.Name
	}
	evs, cut, err := eventsSince(ctx, r, devID, since)
	if err != nil {
		return nil, err
	}
	all, err := devices(ctx, r, "")
	if err != nil {
		return nil, err
	}
	nm := names(all)
	kinds := map[string]int{}
	var list []O
	for _, e := range evs {
		kinds[e.Kind]++
		list = append(list, O{{"when", e.TS}, {"kind", e.Kind}, {"device", nm[e.DeviceID]}, {"summary", e.Summary}})
	}
	pg, pf, err := page(a, list)
	if err != nil {
		return nil, err
	}
	out := O{{"since", since.UTC().Format(time.RFC3339)}, {"device", devName}, {"by_kind", kinds}, {"changes", pg}}
	out = append(out, pf...)
	if cut {
		out = append(out, F{"note", fmt.Sprintf("only the latest %d changes were read; ask for a shorter time", maxEvents)})
	}
	return out, nil
}

// subject turns the device / service arguments into an impact subject.
func subject(ctx context.Context, r Reader, a args) (kind, id, name string, err error) {
	switch {
	case a.str("device") != "" && a.str("service") != "":
		return "", "", "", badArg("give a device or a service, not both")
	case a.str("device") != "":
		d, err := resolveDevice(ctx, r, a.str("device"))
		return "device", d.ID, d.Name, err
	case a.str("service") != "":
		v, err := resolveService(ctx, r, a.str("service"))
		return "service", strconv.FormatInt(v.ID, 10), v.label(), err
	}
	return "", "", "", nil
}

func impactTool(ctx context.Context, r Reader, a args) (O, error) {
	kind, id, name, err := subject(ctx, r, a)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		return nil, badArg("impact needs a device or a service")
	}
	var im struct {
		Devices []struct {
			Name   string `json:"name"`
			Kind   string `json:"kind"`
			Guest  bool   `json:"guest"`
			Reason string `json:"reason"`
			Via    string `json:"via"`
			Status string `json:"status"`
		} `json:"devices"`
		Degraded []struct {
			Name  string   `json:"name"`
			Via   string   `json:"via"`
			Still []string `json:"still"`
		} `json:"degraded"`
		Services []struct {
			Name       string `json:"name"`
			DeviceName string `json:"device_name"`
		} `json:"services"`
		Apps    []string `json:"apps"`
		Domains []struct {
			Host string `json:"host"`
		} `json:"domains"`
	}
	if err := getJSON(ctx, r, q("/api/impact", "subject", kind+":"+id), &im); err != nil {
		return nil, err
	}
	reasons := map[string]string{"runs_on": "runs on", "cut_off": "cut off behind", "power": "loses power with"}
	var devs []O
	guests := 0
	for _, d := range im.Devices {
		if d.Guest {
			guests++
		}
		why := reasons[d.Reason]
		if why == "" {
			why = d.Reason
		}
		devs = append(devs, O{{"name", d.Name}, {"kind", d.Kind}, {"why", why + " " + d.Via}, {"status_now", d.Status}})
	}
	devs, moreDevs := capped(devs)
	var deg []O
	for _, d := range im.Degraded {
		deg = append(deg, O{{"name", d.Name}, {"loses", d.Via}, {"keeps", d.Still}})
	}
	deg, moreDeg := capped(deg)
	var svcs []string
	for _, v := range im.Services {
		if v.DeviceName != "" {
			svcs = append(svcs, v.DeviceName+" · "+v.Name)
		} else {
			svcs = append(svcs, v.Name)
		}
	}
	svcs, moreSvcs := capped(svcs)
	var doms []string
	for _, d := range im.Domains {
		doms = append(doms, d.Host)
	}
	doms, moreDoms := capped(doms)
	return O{{"if_down", name}, {"devices_down", len(im.Devices)}, {"of_them_guests", guests},
		{"services_down", len(im.Services)}, {"domains_down", len(im.Domains)},
		{"devices", devs}, {"devices_more", moreDevs}, {"degraded", deg}, {"degraded_more", moreDeg},
		{"services", svcs}, {"services_more", moreSvcs}, {"media_apps", im.Apps}, {"domains", doms}, {"domains_more", moreDoms}}, nil
}

type incident struct {
	ID         int64   `json:"id"`
	Title      string  `json:"title"`
	Cause      string  `json:"cause"`
	State      string  `json:"state"`
	Notice     bool    `json:"notice"`
	DeviceID   string  `json:"device_id"`
	ServiceID  int64   `json:"service_id"`
	OpenedAt   string  `json:"opened_at"`
	ClearedAt  *string `json:"cleared_at"`
	ResolvedAt *string `json:"resolved_at"`
	Note       string  `json:"note"`
	Warning    bool    `json:"warning"`
	AckedAt    *string `json:"acked_at"`
	Alerts     []struct {
		Summary string `json:"summary"`
		State   string `json:"state"`
	} `json:"alerts"`
}

func incidents(ctx context.Context, r Reader, open bool, limit int) ([]incident, int, error) {
	var out struct {
		Open      int        `json:"open"`
		Incidents []incident `json:"incidents"`
	}
	o := ""
	if open {
		o = "1"
	}
	err := getJSON(ctx, r, q("/api/alerts", "open", o, "limit", strconv.Itoa(limit)), &out)
	return out.Incidents, out.Open, err
}

func incidentO(i incident) O {
	var alerts []string
	for _, a := range i.Alerts {
		alerts = append(alerts, a.Summary)
	}
	alerts, more := capped(alerts)
	return O{{"title", i.Title}, {"cause", i.Cause}, {"state", i.State}, {"opened", i.OpenedAt}, {"cleared", i.ClearedAt},
		{"resolved", i.ResolvedAt}, {"note", i.Note}, {"only_a_warning", i.Warning}, {"acknowledged", i.AckedAt}, {"alerts", alerts}, {"alerts_more", more}, {"id", i.ID}}
}

func alertsTool(ctx context.Context, r Reader, a args) (O, error) {
	open := a.boolean("open_only", true)
	list, openN, err := incidents(ctx, r, open, 500)
	if err != nil {
		return nil, err
	}
	var all []O
	for _, i := range list {
		all = append(all, incidentO(i))
	}
	pg, pf, err := page(a, all)
	if err != nil {
		return nil, err
	}
	out := O{{"open", openN}, {"incidents", pg}}
	return append(out, pf...), nil
}

const recentEvents = 10

func whyDownTool(ctx context.Context, r Reader, a args) (O, error) {
	kind, id, name, err := subject(ctx, r, a)
	if err != nil {
		return nil, err
	}
	open, _, err := incidents(ctx, r, true, 500)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "device":
		return whyDevice(ctx, r, id, open)
	case "service":
		return whyService(ctx, r, id, name, open)
	}
	// Everything down now.
	devs, err := devices(ctx, r, "")
	if err != nil {
		return nil, err
	}
	var down []O
	for _, d := range devs {
		if d.Present && d.Status == "down" {
			down = append(down, O{{"name", d.Name}, {"kind", d.kind()}, {"id", d.ID}})
		}
	}
	svcs, checksOff, err := services(ctx, r)
	if err != nil {
		return nil, err
	}
	var sdown []O
	for _, v := range svcs {
		if v.Check.Status == "down" {
			sdown = append(sdown, O{{"name", v.label()}, {"since", v.Check.Since}, {"last_result", v.Check.LastDetail}, {"id", v.ID}})
		}
	}
	var inc []O
	for _, i := range open {
		if !i.Warning { // it works: not down
			inc = append(inc, incidentO(i))
		}
	}
	down, moreDown := capped(down)
	sdown, moreS := capped(sdown)
	inc, moreInc := capped(inc)
	out := O{{"devices_down", down}, {"devices_down_more", moreDown}, {"services_down", sdown}, {"services_down_more", moreS},
		{"open_incidents", inc}, {"open_incidents_more", moreInc}}
	if checksOff {
		out = append(out, F{"service_checks", "off in Rackward's config: no service is checked"})
	}
	if len(down)+len(sdown)+len(inc) == 0 {
		out = append(out, F{"summary", "nothing is down and no incident is open"})
	}
	return out, nil
}

func whyDevice(ctx context.Context, r Reader, id string, open []incident) (O, error) {
	d, err := deviceDetail(ctx, r, id)
	if err != nil {
		return nil, err
	}
	svc := map[int64]bool{}
	for _, v := range d.Services {
		svc[v.ID] = true
	}
	var inc []O
	for _, i := range open {
		if i.DeviceID == id || svc[i.ServiceID] {
			inc = append(inc, incidentO(i))
		}
	}
	var upstream []O
	if d.ParentName != "" {
		p, err := deviceDetail(ctx, r, d.ParentID)
		if err == nil {
			upstream = append(upstream, O{{"host", p.Name}, {"status", p.status()}})
		}
	}
	for _, l := range d.Links {
		upstream = append(upstream, linkO(l))
	}
	for _, w := range d.Wireless {
		if w.DeviceID == d.ID {
			upstream = append(upstream, O{{"access_point", w.APName}, {"signal_dbm", w.signal()}})
		}
	}
	upstream, more := capped(upstream)
	var down []string
	for _, v := range d.Services {
		if v.Check.Status == "down" {
			down = append(down, v.label())
		}
	}
	evs, err := lastEvents(ctx, r, id)
	if err != nil {
		return nil, err
	}
	return O{{"name", d.Name}, {"status", d.status()}, {"last_seen", d.LastSeen}, {"open_incidents", inc},
		{"depends_on", upstream}, {"depends_on_more", more}, {"services_down", down}, {"recent_events", evs}, {"id", d.ID}}, nil
}

func whyService(ctx context.Context, r Reader, id, name string, open []incident) (O, error) {
	var v struct {
		service
		DevicePresent bool `json:"device_present"`
		Results       []struct {
			TS     string `json:"ts"`
			OK     bool   `json:"ok"`
			Detail string `json:"detail"`
		} `json:"results"`
	}
	if err := getJSON(ctx, r, "/api/services/"+id, &v); err != nil {
		return nil, err
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	var inc []O
	for _, i := range open {
		if i.ServiceID == n || (v.DeviceID != "" && i.DeviceID == v.DeviceID) {
			inc = append(inc, incidentO(i))
		}
	}
	var results []O
	for _, x := range v.Results[:min(len(v.Results), 5)] {
		state := "failed"
		if x.OK {
			state = "ok"
		}
		results = append(results, O{{"when", x.TS}, {"result", state}, {"detail", x.Detail}})
	}
	out := O{{"name", name}, {"status", v.Check.Status}, {"since", v.Check.Since}, {"failures_in_a_row", v.Check.Fails},
		{"check", v.Check.Kind + " " + v.Check.Target}, {"last_result", v.Check.LastDetail}, {"recent_checks", results},
		{"open_incidents", inc}}
	if v.DeviceID != "" {
		d, err := deviceDetail(ctx, r, v.DeviceID)
		if err == nil {
			out = append(out, F{"device", O{{"name", d.Name}, {"status", d.status()}, {"host", d.ParentName}}})
		}
		evs, err := lastEvents(ctx, r, v.DeviceID)
		if err != nil {
			return nil, err
		}
		out = append(out, F{"device_events", evs})
	}
	return append(out, F{"id", n}), nil
}

func lastEvents(ctx context.Context, r Reader, device string) ([]O, error) {
	var resp struct {
		Events []event `json:"events"`
	}
	if err := getJSON(ctx, r, q("/api/events", "device", device, "limit", strconv.Itoa(recentEvents)), &resp); err != nil {
		return nil, err
	}
	var out []O
	for _, e := range resp.Events {
		out = append(out, O{{"when", e.TS}, {"kind", e.Kind}, {"summary", e.Summary}})
	}
	return out, nil
}

// --- find ---

type ipamIP struct {
	IP      string `json:"ip"`
	Use     string `json:"use"`
	Active  bool   `json:"active"`
	Devices []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Interface string `json:"interface"`
	} `json:"devices"`
	Lease *struct {
		MAC      string `json:"mac"`
		Hostname string `json:"hostname"`
		Static   bool   `json:"static"`
		Expires  string `json:"expires"`
		Source   string `json:"source"`
	} `json:"lease"`
	Conflict bool `json:"conflict"`
	Record   *struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"record"`
}

// written is what someone wrote down about the address: a name, and whether
// it is in use or planned. The rest isn't for programs (decision 0199).
func (x ipamIP) written() any {
	if x.Record == nil {
		return nil
	}
	return O{{"name", x.Record.Name}, {"status", x.Record.Status}}
}

type ipamReport struct {
	Subnets []struct {
		CIDR     string   `json:"cidr"`
		Name     string   `json:"name"`
		Reported string   `json:"reported"` // what its sources call it, when someone gave it Name
		Role     string   `json:"role"`
		VLAN     int      `json:"vlan"`
		Gateway  string   `json:"gateway"`
		Size     int64    `json:"size"`
		Used     int      `json:"used"`
		FreeAll  int64    `json:"free_all"`
		NextFree string   `json:"next_free"`
		IPv6     bool     `json:"ipv6"`
		Sources  []string `json:"sources"`
		IPs      []ipamIP `json:"ips"`
		Free     []struct {
			Start  string `json:"start"`
			End    string `json:"end"`
			Count  int64  `json:"count"`
			InPool bool   `json:"in_pool"`
		} `json:"free"`
		Pools []struct {
			Start  string `json:"start"`
			End    string `json:"end"`
			Source string `json:"source"`
		} `json:"pools"`
	} `json:"subnets"`
	Outside   []ipamIP `json:"outside"`
	Conflicts []struct {
		IP      string `json:"ip"`
		Devices []struct {
			Name string `json:"name"`
		} `json:"devices"`
		Since string `json:"since"`
	} `json:"conflicts"`
}

func findTool(ctx context.Context, r Reader, a args) (O, error) {
	addr := a.str("address")
	ip := net.ParseIP(addr)
	mac := normMAC(addr)
	if ip == nil && mac == "" {
		return nil, badArg("%q is neither an IP address nor a MAC", addr)
	}
	var rep ipamReport
	if err := getJSON(ctx, r, "/api/ipam", &rep); err != nil {
		return nil, err
	}
	ids := []string{}
	var subnet, lease O
	var written any
	consider := func(x ipamIP, sub O) {
		hit := ip != nil && x.IP == ip.String()
		if mac != "" && x.Lease != nil && normMAC(x.Lease.MAC) == mac {
			hit = true
		}
		if !hit {
			return
		}
		if subnet == nil {
			subnet = sub
		}
		for _, d := range x.Devices {
			if d.ID != "" && !slices.Contains(ids, d.ID) {
				ids = append(ids, d.ID)
			}
		}
		if x.Lease != nil && lease == nil {
			lease = O{{"ip", x.IP}, {"hostname", x.Lease.Hostname}, {"mac", x.Lease.MAC}, {"reserved", x.Lease.Static},
				{"expires", x.Lease.Expires}, {"from", x.Lease.Source}}
		}
		if ip != nil && x.IP == ip.String() {
			written = x.written()
		}
		if x.Conflict {
			subnet = append(subnet, F{"conflict", "this address is in an open IP conflict"})
		}
	}
	for _, s := range rep.Subnets {
		sub := O{{"cidr", s.CIDR}, {"name", s.Name}, {"vlan", nonZero(s.VLAN)}, {"gateway", s.Gateway}}
		for _, x := range s.IPs {
			consider(x, sub)
		}
		if ip != nil && subnet == nil {
			if _, n, err := net.ParseCIDR(s.CIDR); err == nil && n.Contains(ip) {
				subnet = sub
			}
		}
	}
	for _, x := range rep.Outside {
		consider(x, O{{"cidr", "in no known subnet"}})
	}
	if mac != "" {
		list, err := devices(ctx, r, "")
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			if slices.ContainsFunc(d.MACs, func(m string) bool { return normMAC(m) == mac }) && !slices.Contains(ids, d.ID) {
				ids = append(ids, d.ID)
			}
		}
	}
	var found []O
	for _, id := range ids[:min(len(ids), 10)] {
		o, err := placeOf(ctx, r, id)
		if err != nil {
			return nil, err
		}
		found = append(found, o)
	}
	out := O{{"address", addr}, {"subnet", subnet}, {"lease", lease}, {"written_down", written}, {"devices", found}}
	if len(found) == 0 {
		out = append(out, F{"summary", "no device Rackward knows has this address"})
	}
	return out, nil
}

func nonZero(n int) any {
	if n == 0 {
		return nil
	}
	return n
}

// networkKinds are the devices others plug into.
var networkKinds = []string{"switch", "router", "ap", "unmanaged"}

// placeOf says where a device is plugged in: its switch ports with the wall
// jacks on the way, its access point, its host.
func placeOf(ctx context.Context, r Reader, id string) (O, error) {
	d, err := deviceDetail(ctx, r, id)
	if err != nil {
		return nil, err
	}
	network := slices.Contains(networkKinds, d.Kind)
	kinds := map[string]string{}
	if len(d.Links) > 0 {
		list, err := devices(ctx, r, "")
		if err != nil {
			return nil, err
		}
		for _, x := range list {
			kinds[x.ID] = x.Kind
		}
	}
	var plugged []O
	for _, l := range d.Links {
		if !slices.Contains(networkKinds, kinds[l.Remote.DeviceID]) || network {
			continue
		}
		o := O{{"switch", l.RemoteName}, {"port", l.Remote.Label}, {"status", l.Status}}
		if jacks := jacksAt(ctx, r, l.Remote.DeviceID, l.Remote.Label); len(jacks) > 0 {
			o = append(o, F{"through_wall_jacks", jacks})
		}
		plugged = append(plugged, o)
	}
	var ap any
	for _, w := range d.Wireless {
		if w.DeviceID == d.ID {
			ap = O{{"access_point", w.APName}, {"band", w.Band}, {"signal_dbm", w.signal()}}
		}
	}
	var place O
	if d.Place != nil {
		place = O{{"rack", d.Place.Rack}, {"floor", d.Place.Floor}}
	}
	return O{{"name", d.Name}, {"kind", d.kind()}, {"status", d.status()}, {"host", d.ParentName}, {"plugged_into", plugged},
		{"wifi", ap}, {"place", place}, {"id", d.ID}}, nil
}

// jacksAt lists the wall jacks whose cable ends at a switch port (M23).
func jacksAt(ctx context.Context, r Reader, sw, label string) []string {
	var ports struct {
		Ports []struct {
			Display string `json:"display"`
			Jacks   []struct {
				Floor string `json:"floor"`
				Jack  string `json:"jack"`
				Port  int    `json:"port"`
			} `json:"jacks"`
		} `json:"ports"`
	}
	if label == "" || getJSON(ctx, r, "/api/devices/"+pathEscape(sw)+"/ports", &ports) != nil {
		return nil
	}
	var out []string
	for _, p := range ports.Ports {
		if p.Display != label {
			continue
		}
		for _, j := range p.Jacks {
			out = append(out, fmt.Sprintf("%s port %d (%s)", j.Jack, j.Port, j.Floor))
		}
	}
	return out
}

// usage is what a machine uses now (decision 0156).
type usage struct {
	CPUPct   *float64 `json:"cpu_pct"`
	CPUs     int      `json:"cpus"`
	MemUsed  int64    `json:"mem_used"`
	MemTotal int64    `json:"mem_total"`
	MemPct   *float64 `json:"mem_pct"`
	Started  string   `json:"started"`
	ReadAt   string   `json:"read_at"`
}

func (u *usage) o() O {
	if u == nil {
		return nil
	}
	some := func(n int64) any { // 0 = the source doesn't say
		if n == 0 {
			return nil
		}
		return n
	}
	return O{{"cpu", pct(u.CPUPct)}, {"cores", some(int64(u.CPUs))}, {"memory", pct(u.MemPct)}, {"memory_used_bytes", some(u.MemUsed)},
		{"memory_bytes", some(u.MemTotal)}, {"started", u.Started}, {"read_at", u.ReadAt}}
}
