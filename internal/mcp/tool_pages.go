package mcp

import (
	"context"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

func init() {
	tools = append(tools,
		&tool{Name: "exposure", Title: "Exposure to the internet",
			About: "What the internet can reach: port forwards, UPnP, tunnels, VPNs and public domains, each graded (fix, " +
				"check, ok) with why and where it lands.",
			Params: append([]param{{Name: "level", Type: "string", Enum: []string{"danger", "warning", "ok", "all"},
				About: "Only this grade: danger (fix), warning (check), ok, or all. Default: danger and warning."}}, pageParams...),
			run: exposureTool},
		&tool{Name: "backups", Title: "Backups",
			About: "Whether every guest and dataset has a recent backup: what failed, is too old or is in no job, the jobs " +
				"and how full the backup stores are.",
			Params: append([]param{{Name: "all", Type: "boolean", About: "List everything, not only what needs attention (default false)."}}, pageParams...),
			run:    backupsTool},
		&tool{Name: "updates", Title: "Updates",
			About:  "Versions running on devices, containers and apps, which are outdated (and the newer version), and known CVEs.",
			Params: append([]param{{Name: "all", Type: "boolean", About: "List current ones too, not only outdated or vulnerable (default false)."}}, pageParams...),
			run:    updatesTool},
		&tool{Name: "certificates", Title: "Certificates",
			About:  "TLS certificates the lab's reverse proxies serve, by days left: which expire soon or have expired.",
			Params: append([]param{{Name: "days", Type: "integer", About: "Only those expiring within this many days (default 30; 0 = all)."}}, pageParams...),
			run:    certificatesTool},
		&tool{Name: "ipam", Title: "IP addresses",
			About: "Subnets with how full they are, the next free address, DHCP pools and IP conflicts. With subnet: who holds " +
				"each address in it, what the owner wrote down for it (a name, in use or planned) and the free ranges.",
			Params: append([]param{{Name: "subnet", Type: "string", About: "A subnet's CIDR (10.0.1.0/24), its name, or an address in it."}}, pageParams...),
			run:    ipamTool},
		&tool{Name: "notes", Title: "Notes and runbooks",
			About: "The lab's notes and runbooks. Without id: a list (search with query, or a device's). With id: one note's " +
				"text and what links to it.",
			Params: append([]param{
				{Name: "query", Type: "string", About: "Text to look for in titles and text."},
				{Name: "device", Type: "string", About: "Only notes about or mentioning this device."},
				{Name: "id", Type: "string", About: "One note's ID, for its text."},
			}, pageParams...),
			run: notesTool},
		&tool{Name: "dr_document", Title: "Disaster recovery plan",
			About: "The lab's disaster recovery document as Markdown: what to bring back in which order, how, where backups " +
				"are, and the runbooks. Long: read it page by page.",
			Params: []param{{Name: "cursor", Type: "string", About: "next_cursor from the previous part."}},
			run:    drTool},
	)
}

func exposureTool(ctx context.Context, r Reader, a args) (O, error) {
	var rep struct {
		Items []struct {
			Label       string   `json:"label"`
			Kind        string   `json:"kind"`
			Level       string   `json:"level"`
			Reasons     []string `json:"reasons"`
			Since       *string  `json:"since"`
			RouterName  string   `json:"router_name"`
			DeviceName  string   `json:"device_name"`
			ServiceName string   `json:"service_name"`
			App         string   `json:"app"`
			Host        string   `json:"host"`
			Login       string   `json:"login"`
			Accepted    *struct {
				Note   string `json:"note"`
				Lapsed bool   `json:"lapsed"`
			} `json:"accepted"`
		} `json:"items"`
		Blockers []struct {
			Source  string `json:"source"`
			Total   int    `json:"total"`
			Blocked []struct {
				Value string `json:"value"`
				Own   bool   `json:"own"`
			} `json:"blocked"`
			Lists *struct {
				Total int `json:"total"`
			} `json:"lists"`
		} `json:"blockers"`
		UPnP []struct {
			RouterName string `json:"router_name"`
			Source     string `json:"source"`
			Enabled    bool   `json:"enabled"`
			Mappings   int    `json:"mappings"`
		} `json:"upnp"`
		Counts struct {
			Danger   int `json:"danger"`
			Warning  int `json:"warning"`
			OK       int `json:"ok"`
			Accepted int `json:"accepted"`
		} `json:"counts"`
		Have struct {
			Routers int `json:"routers"`
			Proxies int `json:"proxies"`
			Tunnels int `json:"tunnels"`
		} `json:"have"`
	}
	if err := getJSON(ctx, r, "/api/exposure", &rep); err != nil {
		return nil, err
	}
	level := a.str("level")
	grade := map[string]string{"danger": "fix", "warning": "check", "ok": "ok"}
	var items []O
	for _, it := range rep.Items {
		accepted := it.Accepted != nil && !it.Accepted.Lapsed
		if (level == "" && (it.Level == "ok" || accepted)) || (level != "" && level != "all" && it.Level != level) {
			continue
		}
		lands := it.DeviceName
		if it.ServiceName != "" {
			lands = strings.TrimPrefix(lands+" · "+it.ServiceName, " · ")
		}
		o := O{{"what", it.Label}, {"kind", it.Kind}, {"grade", grade[it.Level]}, {"why", it.Reasons},
			{"lands_on", lands}, {"app", it.App}, {"via", it.RouterName}, {"since", it.Since}}
		switch it.Login {
		case "":
		case "none":
			o = append(o, F{"visitors_pass_first", "nothing"})
		default:
			o = append(o, F{"visitors_pass_first", it.Login})
		}
		if accepted {
			o = append(o, F{"accepted_by_the_user", true}, F{"their_comment", it.Accepted.Note})
		}
		items = append(items, o)
	}
	pg, pf, err := page(a, items)
	if err != nil {
		return nil, err
	}
	var upnp []O
	for _, u := range rep.UPnP {
		name := u.RouterName
		if name == "" {
			name = u.Source
		}
		upnp = append(upnp, O{{"router", name}, {"enabled", u.Enabled}, {"mappings", u.Mappings}})
	}
	out := O{{"fix", rep.Counts.Danger}, {"check", rep.Counts.Warning}, {"ok", rep.Counts.OK}, {"accepted", rep.Counts.Accepted}, {"items", pg}}
	out = append(out, pf...)
	out = append(out, F{"upnp", upnp})
	for _, b := range rep.Blockers {
		var own []string
		for _, x := range b.Blocked {
			if x.Own {
				own = append(own, x.Value)
			}
		}
		o := O{{"source", b.Source}, {"blocked", b.Total}, {"the_users_own_addresses_among_them", own}}
		if b.Lists != nil {
			o = append(o, F{"more_from_blocklists", b.Lists.Total})
		}
		out = append(out, F{"blocked_by_crowdsec", o})
	}
	if rep.Have.Routers+rep.Have.Proxies+rep.Have.Tunnels == 0 {
		out = append(out, F{"note", "no router, reverse proxy or tunnel is a source: Rackward can't see what is exposed"})
	}
	return out, nil
}

func backupsTool(ctx context.Context, r Reader, a args) (O, error) {
	var rep struct {
		Items []struct {
			Target      string   `json:"target"`
			Name        string   `json:"name"`
			DeviceName  string   `json:"device_name"`
			HostName    string   `json:"host_name"`
			System      string   `json:"system"`
			Status      string   `json:"status"`
			Reasons     []string `json:"reasons"`
			LastSuccess *string  `json:"last_success"`
			Flagged     bool     `json:"flagged"`
			Ignored     bool     `json:"ignored"`
		} `json:"items"`
		Jobs []struct {
			Name       string `json:"name"`
			ID         string `json:"id"`
			SystemName string `json:"system_name"`
			Schedule   string `json:"schedule"`
			Enabled    bool   `json:"enabled"`
		} `json:"jobs"`
		Stores []struct {
			Name    string   `json:"name"`
			UsedPct *float64 `json:"used_pct"`
			Level   string   `json:"level"`
			Reasons []string `json:"reasons"`
		} `json:"stores"`
		Missing  []string       `json:"missing"`
		Counts   map[string]int `json:"counts"`
		MaxAge   string         `json:"max_age"`
		CheckIns []struct {
			Name   string  `json:"name"`
			State  string  `json:"state"`
			LastAt *string `json:"last_at"`
			LastOK *string `json:"last_ok"`
		} `json:"check_ins"`
		Restores []struct {
			Name   string `json:"name"`
			Tested string `json:"tested"`
			Over   bool   `json:"over"`
		} `json:"restores"`
	}
	if err := getJSON(ctx, r, "/api/backups", &rep); err != nil {
		return nil, err
	}
	all := a.boolean("all", false)
	var items []O
	for _, it := range rep.Items {
		if !all && (it.Ignored || (!it.Flagged && it.Status == "ok")) {
			continue
		}
		name := it.DeviceName
		if name == "" {
			name = it.Name
		}
		if name == "" {
			name = it.Target
		}
		items = append(items, O{{"name", name}, {"status", it.Status}, {"why", it.Reasons}, {"last_good_copy", it.LastSuccess},
			{"on", it.HostName}, {"system", it.System}, {"ignored_by_user", it.Ignored}})
	}
	pg, pf, err := page(a, items)
	if err != nil {
		return nil, err
	}
	var stores []O
	for _, s := range rep.Stores {
		stores = append(stores, O{{"name", s.Name}, {"used", pct(s.UsedPct)}, {"level", s.Level}, {"why", s.Reasons}})
	}
	var scripts, restores []O
	for _, c := range rep.CheckIns {
		if all || c.State != "ok" {
			scripts = append(scripts, O{{"name", c.Name}, {"state", c.State}, {"last_call", c.LastAt}, {"last_good", c.LastOK}})
		}
	}
	for _, x := range rep.Restores {
		restores = append(restores, O{{"system", x.Name}, {"last_tested", x.Tested}, {"due", x.Over}})
	}
	out := O{{"counts", rep.Counts}, {"max_age", rep.MaxAge}, {"items", pg}, {"script_check_ins", scripts}, {"restore_tests", restores}}
	out = append(out, pf...)
	return append(out, F{"stores", stores}, F{"jobs", len(rep.Jobs)}, F{"not_answered", rep.Missing}), nil
}

func updatesTool(ctx context.Context, r Reader, a args) (O, error) {
	var rep struct {
		Items []struct {
			Name       string `json:"name"`
			Kind       string `json:"kind"`
			Version    string `json:"version"`
			Status     string `json:"status"`
			Latest     string `json:"latest"`
			DeviceName string `json:"device_name"`
			HostName   string `json:"host_name"`
			Packages   int    `json:"packages"`
			Ignored    string `json:"ignored"`
			CVEs       []struct {
				ID       string  `json:"id"`
				Score    float64 `json:"score"`
				Severity string  `json:"severity"`
			} `json:"cves"`
		} `json:"items"`
		Summary     map[string]any `json:"summary"`
		Online      bool           `json:"online"`
		LastChecked *string        `json:"last_checked"`
	}
	if err := getJSON(ctx, r, "/api/updates", &rep); err != nil {
		return nil, err
	}
	all := a.boolean("all", false)
	var items []O
	for _, it := range rep.Items {
		if !all && (it.Ignored != "" || (it.Status != "outdated" && len(it.CVEs) == 0)) {
			continue
		}
		var cves []string
		for _, c := range it.CVEs[:min(len(it.CVEs), 5)] {
			s := c.ID
			if c.Severity != "" {
				s += " (" + strings.ToLower(c.Severity) + ")"
			}
			cves = append(cves, s)
		}
		on := it.DeviceName
		if it.HostName != "" && it.HostName != on {
			on = strings.TrimPrefix(on+" on "+it.HostName, " on ")
		}
		items = append(items, O{{"name", it.Name}, {"on", on}, {"kind", it.Kind}, {"version", it.Version},
			{"status", it.Status}, {"latest", it.Latest}, {"packages", nonZero(it.Packages)}, {"cves", cves},
			{"cves_total", nonZero(len(it.CVEs))}, {"ignored_by_user", it.Ignored != ""}})
	}
	pg, pf, err := page(a, items)
	if err != nil {
		return nil, err
	}
	out := O{{"summary", rep.Summary}, {"online_lookups", rep.Online}, {"last_checked", rep.LastChecked}, {"items", pg}}
	return append(out, pf...), nil
}

func certificatesTool(ctx context.Context, r Reader, a args) (O, error) {
	days := 30
	if n, ok := a["days"].(int); ok {
		if n < 0 {
			return nil, badArg("days can't be negative")
		}
		days = n
	}
	var rep struct {
		Routes []struct {
			Host       string `json:"host"`
			ProxyLabel string `json:"proxy_label"`
			Cert       *struct {
				Status   string   `json:"status"`
				Issuer   string   `json:"issuer"`
				NotAfter *string  `json:"not_after"`
				DaysLeft *float64 `json:"days_left"`
				Trusted  bool     `json:"trusted"`
				Summary  string   `json:"summary"`
			} `json:"cert"`
		} `json:"routes"`
	}
	if err := getJSON(ctx, r, "/api/routes", &rep); err != nil {
		return nil, err
	}
	type row struct {
		left float64
		o    O
	}
	var rows []row
	seen := map[string]bool{}
	read := 0
	for _, rt := range rep.Routes {
		c := rt.Cert
		if c == nil || seen[rt.Host] {
			continue
		}
		seen[rt.Host] = true
		read++
		left := math.Inf(1)
		if c.DaysLeft != nil {
			left = *c.DaysLeft
		}
		if days > 0 && left > float64(days) {
			continue
		}
		var dl any
		if c.DaysLeft != nil {
			dl = math.Floor(*c.DaysLeft)
		}
		rows = append(rows, row{left, O{{"host", rt.Host}, {"status", c.Status}, {"days_left", dl}, {"expires", c.NotAfter},
			{"issuer", c.Issuer}, {"trusted", c.Trusted}, {"summary", c.Summary}, {"proxy", rt.ProxyLabel}}})
	}
	slices.SortStableFunc(rows, func(x, y row) int {
		switch {
		case x.left < y.left:
			return -1
		case x.left > y.left:
			return 1
		}
		return 0
	})
	list := make([]O, len(rows))
	for i, x := range rows {
		list[i] = x.o
	}
	pg, pf, err := page(a, list)
	if err != nil {
		return nil, err
	}
	within := "all"
	if days > 0 {
		within = strconv.Itoa(days) + " days"
	}
	out := O{{"certificates_read", read}, {"expiring_within", within}, {"certificates", pg}}
	out = append(out, pf...)
	if read == 0 {
		out = append(out, F{"note", "no reverse proxy's certificates are read: add a proxy source (Caddy, NPM, Traefik)"})
	}
	return out, nil
}

func ipamTool(ctx context.Context, r Reader, a args) (O, error) {
	var rep ipamReport
	if err := getJSON(ctx, r, "/api/ipam", &rep); err != nil {
		return nil, err
	}
	var conflicts []O
	for _, c := range rep.Conflicts {
		var ns []string
		for _, d := range c.Devices {
			ns = append(ns, d.Name)
		}
		conflicts = append(conflicts, O{{"ip", c.IP}, {"held_by", ns}, {"since", c.Since}})
	}
	want := a.str("subnet")
	if want == "" {
		var subs []O
		for _, s := range rep.Subnets {
			var size, free any
			if !s.IPv6 {
				size, free = s.Size, s.FreeAll
			}
			subs = append(subs, O{{"cidr", s.CIDR}, {"name", s.Name}, {"reported_name", s.Reported}, {"role", s.Role}, {"vlan", nonZero(s.VLAN)},
				{"gateway", s.Gateway}, {"used", s.Used}, {"size", size}, {"free", free}, {"next_free", s.NextFree}})
		}
		pg, pf, err := page(a, subs)
		if err != nil {
			return nil, err
		}
		out := O{{"subnets", pg}}
		out = append(out, pf...)
		return append(out, F{"conflicts", conflicts}, F{"outside_known_subnets", len(rep.Outside)}), nil
	}
	ip := net.ParseIP(want)
	for _, s := range rep.Subnets {
		_, n, _ := net.ParseCIDR(s.CIDR)
		if s.CIDR != want && !strings.EqualFold(s.Name, want) && !strings.EqualFold(s.Reported, want) && (ip == nil || n == nil || !n.Contains(ip)) {
			continue
		}
		var ips []O
		for _, x := range s.IPs {
			var holders []string
			for _, d := range x.Devices {
				holders = append(holders, d.Name)
			}
			var lease any
			if x.Lease != nil {
				lease = O{{"hostname", x.Lease.Hostname}, {"mac", x.Lease.MAC}, {"reserved", x.Lease.Static}}
			}
			ips = append(ips, O{{"ip", x.IP}, {"use", x.Use}, {"active", x.Active}, {"held_by", holders}, {"lease", lease},
				{"written_down", x.written()}, {"conflict", x.Conflict}})
		}
		pg, pf, err := page(a, ips)
		if err != nil {
			return nil, err
		}
		var free, pools []string
		for _, f := range s.Free {
			if !f.InPool {
				free = append(free, f.Start+"–"+f.End+" ("+strconv.FormatInt(f.Count, 10)+")")
			}
		}
		for _, p := range s.Pools {
			pools = append(pools, p.Start+"–"+p.End+" ("+p.Source+")")
		}
		free, moreFree := capped(free)
		out := O{{"cidr", s.CIDR}, {"name", s.Name}, {"reported_name", s.Reported}, {"role", s.Role}, {"vlan", nonZero(s.VLAN)}, {"gateway", s.Gateway},
			{"used", s.Used}, {"next_free", s.NextFree}, {"dhcp_pools", pools}, {"free_outside_pools", free},
			{"free_more", moreFree}, {"addresses", pg}}
		out = append(out, pf...)
		return append(out, F{"from", s.Sources}), nil
	}
	return nil, badArg("no subnet matches %q: call ipam without subnet for the list", want)
}

type note struct {
	ID            int64  `json:"id"`
	Kind          string `json:"kind"`
	Title         string `json:"title"`
	Body          string `json:"body"`
	Subject       string `json:"subject"`
	SubjectName   string `json:"subject_name"`
	SubjectGone   bool   `json:"subject_gone"`
	Snippet       string `json:"snippet"`
	SecretWarning bool   `json:"secret_warning"`
	UpdatedAt     string `json:"updated_at"`
	UpdatedBy     string `json:"updated_by"`
	Version       int    `json:"version"`
	Due           bool   `json:"due"`
	LinkedFrom    []note `json:"linked_from"`
}

func (n note) about() string {
	switch {
	case n.Subject == "":
		return "the lab"
	case n.SubjectGone:
		return n.SubjectName + " (no longer in the inventory)"
	}
	return n.SubjectName
}

// maxNoteText is the longest note text one answer holds.
const maxNoteText = 20000

func notesTool(ctx context.Context, r Reader, a args) (O, error) {
	if id := a.str("id"); id != "" {
		if _, err := strconv.ParseInt(id, 10, 64); err != nil {
			return nil, badArg("id must be a note's number, as notes lists it")
		}
		var n note
		if err := getJSON(ctx, r, "/api/notes/"+id, &n); err != nil {
			return nil, err
		}
		var from []O
		for _, l := range n.LinkedFrom {
			from = append(from, O{{"title", l.Title}, {"id", l.ID}})
		}
		out := O{{"title", n.Title}, {"kind", n.Kind}, {"about", n.about()}, {"updated", n.UpdatedAt}, {"by", n.UpdatedBy},
			{"version", n.Version}, {"due_for_review", n.Due}}
		switch {
		case n.SecretWarning:
			// Whatever this answer holds goes to the client's AI provider.
			out = append(out, F{"text_withheld", "Rackward flagged this note as possibly holding a password or key; read it in Rackward"})
		case len(n.Body) > maxNoteText:
			out = append(out, F{"text", cutUTF8(n.Body, maxNoteText)}, F{"text_cut", "the note is longer; the rest is in Rackward"})
		default:
			out = append(out, F{"text", n.Body})
		}
		return append(out, F{"linked_from", from}, F{"id", n.ID}), nil
	}
	dev := ""
	if ref := a.str("device"); ref != "" {
		d, err := resolveDevice(ctx, r, ref)
		if err != nil {
			return nil, err
		}
		dev = d.ID
	}
	var resp struct {
		Notes     []note `json:"notes"`
		Mentioned []note `json:"mentioned"`
	}
	if err := getJSON(ctx, r, q("/api/notes", "q", a.str("query"), "device", dev), &resp); err != nil {
		return nil, err
	}
	var list []O
	for _, n := range append(resp.Notes, resp.Mentioned...) {
		list = append(list, O{{"title", n.Title}, {"kind", n.Kind}, {"about", n.about()}, {"updated", n.UpdatedAt},
			{"due_for_review", n.Due}, {"snippet", n.Snippet}, {"id", n.ID}})
	}
	pg, pf, err := page(a, list)
	if err != nil {
		return nil, err
	}
	out := O{{"notes", pg}}
	return append(out, pf...), nil
}

// drPage is how much of the recovery document one answer holds.
const drPage = 16000

func drTool(ctx context.Context, r Reader, a args) (O, error) {
	b, err := r.Get(ctx, "/api/dr.md")
	if err != nil {
		return nil, err
	}
	doc := string(b)
	start := 0
	if c := a.str("cursor"); c != "" {
		n, err := strconv.Atoi(c)
		if err != nil || n < 0 || n > len(doc) {
			return nil, badArg("cursor %q isn't one this server gave", c)
		}
		start = n
	}
	end := len(doc)
	if end-start > drPage {
		end = start + drPage
		// End the part at a line break, so no line is cut in two.
		if i := strings.LastIndexByte(doc[start:end], '\n'); i > drPage/2 {
			end = start + i + 1
		}
		for end > start && end < len(doc) && !utf8Start(doc[end]) {
			end--
		}
	}
	out := O{{"part", doc[start:end]}, {"characters", len(doc)}, {"from", start}}
	if end < len(doc) {
		out = append(out, F{"next_cursor", strconv.Itoa(end)})
	}
	return append(out, F{"generated", time.Now().UTC().Format(time.RFC3339)}), nil
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8Start(s[n]) {
		n--
	}
	return s[:n]
}
