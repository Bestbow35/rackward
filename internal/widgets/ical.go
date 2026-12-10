package widgets

// A small iCalendar (RFC 5545) reader for the calendar widget (M35):
// VEVENTs with their summary, start, location and link, repeated by the
// RRULE forms calendars use (DAILY, WEEKLY with BYDAY, MONTHLY by day of
// month or nth weekday, YEARLY), minus EXDATEs, with moved occurrences
// (RECURRENCE-ID) shown where they moved to. Homepage uses ical.js; rules
// with parts not read here (BYSETPOS, BYWEEKNO, BYHOUR…) show their first
// occurrence only.

import (
	"bufio"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// icalEvent is one VEVENT.
type icalEvent struct {
	UID, Summary, Location, URL, Status string
	Start                               time.Time
	AllDay                              bool
	RRule                               map[string]string
	ExDates                             []time.Time
	RecurrenceID                        time.Time // a moved occurrence of UID's series
}

// maxICalEvents and maxRepeats bound what one calendar costs.
const (
	maxICalEvents = 5000
	maxRepeats    = 2000
)

// icalLines unfolds a calendar's lines (a line starting with a space or tab
// continues the one before).
func icalLines(s string) []string {
	var out []string
	sc := bufio.NewScanner(strings.NewReader(s))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		l := strings.TrimRight(sc.Text(), "\r")
		if (strings.HasPrefix(l, " ") || strings.HasPrefix(l, "\t")) && len(out) > 0 {
			out[len(out)-1] += l[1:]
			continue
		}
		out = append(out, l)
	}
	return out
}

// icalProp splits "NAME;PARAM=x:value".
func icalProp(l string) (name string, params map[string]string, value string) {
	head, value, ok := strings.Cut(l, ":")
	if !ok {
		return "", nil, ""
	}
	// A quoted parameter may hold ':'; calendars rarely do, and a wrong cut only loses that line.
	parts := strings.Split(head, ";")
	params = map[string]string{}
	for _, p := range parts[1:] {
		if k, v, ok := strings.Cut(p, "="); ok {
			params[strings.ToUpper(k)] = strings.Trim(v, `"`)
		}
	}
	return strings.ToUpper(parts[0]), params, value
}

func icalText(s string) string {
	r := strings.NewReplacer(`\n`, " ", `\N`, " ", `\,`, ",", `\;`, ";", `\\`, `\`)
	return strings.TrimSpace(r.Replace(s))
}

// icalTime reads a DATE or DATE-TIME value: UTC ("Z"), in TZID, or floating
// (local time). all is true for a DATE.
func icalTime(v string, params map[string]string, local *time.Location) (t time.Time, all bool, ok bool) {
	v = strings.TrimSpace(v)
	if params["VALUE"] == "DATE" || len(v) == 8 {
		t, err := time.ParseInLocation("20060102", v, local)
		return t, true, err == nil
	}
	if strings.HasSuffix(v, "Z") {
		t, err := time.Parse("20060102T150405Z", v)
		return t, false, err == nil
	}
	loc := local
	if tz := params["TZID"]; tz != "" {
		if l, err := time.LoadLocation(tz); err == nil {
			loc = l
		}
	}
	t, err := time.ParseInLocation("20060102T150405", v, loc)
	return t, false, err == nil
}

// parseICal reads a calendar's events.
func parseICal(s string, local *time.Location) ([]icalEvent, error) {
	if !strings.Contains(s, "BEGIN:VCALENDAR") {
		return nil, errorText("not an iCal calendar (no BEGIN:VCALENDAR)")
	}
	var out []icalEvent
	var cur *icalEvent
	depth := 0 // nested components (VALARM) inside an event
	for _, l := range icalLines(s) {
		name, params, value := icalProp(l)
		switch {
		case name == "BEGIN" && strings.EqualFold(value, "VEVENT"):
			cur, depth = &icalEvent{}, 0
			continue
		case name == "END" && strings.EqualFold(value, "VEVENT"):
			if cur != nil && !cur.Start.IsZero() && len(out) < maxICalEvents {
				out = append(out, *cur)
			}
			cur = nil
			continue
		case cur == nil:
			continue
		case name == "BEGIN":
			depth++
			continue
		case name == "END":
			depth--
			continue
		case depth > 0:
			continue
		}
		switch name {
		case "UID":
			cur.UID = value
		case "SUMMARY":
			cur.Summary = icalText(value)
		case "LOCATION":
			cur.Location = icalText(value)
		case "URL":
			cur.URL = value
		case "STATUS":
			cur.Status = strings.ToUpper(value)
		case "DTSTART":
			if t, all, ok := icalTime(value, params, local); ok {
				cur.Start, cur.AllDay = t, all
			}
		case "RRULE":
			cur.RRule = map[string]string{}
			for _, p := range strings.Split(value, ";") {
				if k, v, ok := strings.Cut(p, "="); ok {
					cur.RRule[strings.ToUpper(k)] = strings.ToUpper(v)
				}
			}
		case "EXDATE":
			for _, v := range strings.Split(value, ",") {
				if t, _, ok := icalTime(v, params, local); ok {
					cur.ExDates = append(cur.ExDates, t)
				}
			}
		case "RECURRENCE-ID":
			if t, _, ok := icalTime(value, params, local); ok {
				cur.RecurrenceID = t
			}
		}
	}
	return out, nil
}

var icalDays = map[string]time.Weekday{"SU": time.Sunday, "MO": time.Monday, "TU": time.Tuesday, "WE": time.Wednesday,
	"TH": time.Thursday, "FR": time.Friday, "SA": time.Saturday}

// byDay is one BYDAY entry: a weekday and its ordinal in the month (0 = every).
type byDay struct {
	n   int
	day time.Weekday
}

func parseByDay(s string) ([]byDay, bool) {
	var out []byDay
	for _, p := range strings.Split(s, ",") {
		if len(p) < 2 {
			return nil, false
		}
		d, ok := icalDays[p[len(p)-2:]]
		if !ok {
			return nil, false
		}
		n := 0
		if num := p[:len(p)-2]; num != "" {
			v, err := strconv.Atoi(strings.TrimPrefix(num, "+"))
			if err != nil {
				return nil, false
			}
			n = v
		}
		out = append(out, byDay{n, d})
	}
	return out, true
}

// occurrences lists an event's starts in [from, to): its own start, or every
// repeat of its rule (COUNT counted from the first), minus EXDATEs.
func (e icalEvent) occurrences(from, to time.Time) []time.Time {
	in := func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	if e.RRule == nil {
		if in(e.Start) {
			return []time.Time{e.Start}
		}
		return nil
	}
	r := e.RRule
	interval, _ := strconv.Atoi(r["INTERVAL"])
	interval = max(interval, 1)
	count, _ := strconv.Atoi(r["COUNT"])
	var until time.Time
	if u := r["UNTIL"]; u != "" {
		if t, _, ok := icalTime(u, map[string]string{}, e.Start.Location()); ok {
			until = t
			if len(u) == 8 { // a date: the whole day
				until = until.Add(24*time.Hour - time.Second)
			}
		}
	}
	for k := range r {
		switch k {
		case "FREQ", "INTERVAL", "COUNT", "UNTIL", "BYDAY", "BYMONTHDAY", "BYMONTH", "WKST":
		default:
			if in(e.Start) {
				return []time.Time{e.Start} // a rule part not read here: the first occurrence only
			}
			return nil
		}
	}
	s := e.Start
	at := func(y int, m time.Month, d int) time.Time {
		return time.Date(y, m, d, s.Hour(), s.Minute(), s.Second(), 0, s.Location())
	}
	var days []byDay
	if v := r["BYDAY"]; v != "" {
		var ok bool
		if days, ok = parseByDay(v); !ok {
			days = nil
		}
	}
	var monthDays []int
	for _, p := range strings.Split(r["BYMONTHDAY"], ",") {
		if v, err := strconv.Atoi(p); err == nil && v != 0 {
			monthDays = append(monthDays, v)
		}
	}
	var months []time.Month
	for _, p := range strings.Split(r["BYMONTH"], ",") {
		if v, err := strconv.Atoi(p); err == nil && v >= 1 && v <= 12 {
			months = append(months, time.Month(v))
		}
	}
	// candidates gives the starts of period i (in order).
	var candidates func(i int) []time.Time
	switch r["FREQ"] {
	case "DAILY":
		candidates = func(i int) []time.Time { return []time.Time{at(s.Year(), s.Month(), s.Day()+i*interval)} }
	case "WEEKLY":
		monday := s.Day() - (int(s.Weekday())+6)%7
		candidates = func(i int) []time.Time {
			base := monday + i*7*interval
			if len(days) == 0 {
				return []time.Time{at(s.Year(), s.Month(), s.Day()+i*7*interval)}
			}
			var out []time.Time
			for _, d := range days {
				out = append(out, at(s.Year(), s.Month(), base+(int(d.day)+6)%7))
			}
			sort.Slice(out, func(a, b int) bool { return out[a].Before(out[b]) })
			return out
		}
	case "MONTHLY":
		candidates = func(i int) []time.Time {
			first := time.Date(s.Year(), s.Month()+time.Month(i*interval), 1, 0, 0, 0, 0, s.Location())
			return monthDates(first, days, monthDays, s.Day(), at)
		}
	case "YEARLY":
		candidates = func(i int) []time.Time {
			y := s.Year() + i*interval
			ms := months
			if len(ms) == 0 {
				ms = []time.Month{s.Month()}
			}
			var out []time.Time
			for _, m := range ms {
				first := time.Date(y, m, 1, 0, 0, 0, 0, s.Location())
				out = append(out, monthDates(first, days, monthDays, s.Day(), at)...)
			}
			return out
		}
	default:
		if in(e.Start) {
			return []time.Time{e.Start}
		}
		return nil
	}
	var out []time.Time
	n := 0
	for i := 0; i < maxRepeats; i++ {
		for _, t := range candidates(i) {
			if t.Before(s) {
				continue
			}
			if !until.IsZero() && t.After(until) {
				return out
			}
			if count > 0 && n >= count {
				return out
			}
			if len(months) > 0 && r["FREQ"] != "YEARLY" && !slices.Contains(months, t.Month()) {
				continue
			}
			n++
			if !t.Before(to) {
				return out
			}
			if in(t) && !slices.ContainsFunc(e.ExDates, t.Equal) {
				out = append(out, t)
			}
		}
	}
	return out
}

// monthDates are a month's dates for BYDAY (nth or every weekday) or
// BYMONTHDAY (negative from the end), else the start's day (when the month
// has it).
func monthDates(first time.Time, days []byDay, monthDays []int, day int, at func(int, time.Month, int) time.Time) []time.Time {
	y, m := first.Year(), first.Month()
	last := time.Date(y, m+1, 0, 0, 0, 0, 0, first.Location()).Day()
	var ds []int
	switch {
	case len(monthDays) > 0:
		for _, d := range monthDays {
			if d < 0 {
				d = last + 1 + d
			}
			if d >= 1 && d <= last {
				ds = append(ds, d)
			}
		}
	case len(days) > 0:
		for _, bd := range days {
			var all []int
			for d := 1; d <= last; d++ {
				if time.Date(y, m, d, 0, 0, 0, 0, first.Location()).Weekday() == bd.day {
					all = append(all, d)
				}
			}
			switch {
			case bd.n == 0:
				ds = append(ds, all...)
			case bd.n > 0 && bd.n <= len(all):
				ds = append(ds, all[bd.n-1])
			case bd.n < 0 && -bd.n <= len(all):
				ds = append(ds, all[len(all)+bd.n])
			}
		}
	case day <= last:
		ds = []int{day}
	}
	sort.Ints(ds)
	ds = slices.Compact(ds)
	out := make([]time.Time, 0, len(ds))
	for _, d := range ds {
		out = append(out, at(y, m, d))
	}
	return out
}

// icalItems are a calendar's events in [from, to) as calendar items.
func icalItems(evs []icalEvent, from, to time.Time) []Item {
	moved := map[string][]time.Time{} // UID → original starts that moved
	for _, e := range evs {
		if !e.RecurrenceID.IsZero() {
			moved[e.UID] = append(moved[e.UID], e.RecurrenceID)
		}
	}
	var out []Item
	for _, e := range evs {
		if e.Status == "CANCELLED" || e.Summary == "" {
			continue
		}
		for _, t := range e.occurrences(from, to) {
			if e.RecurrenceID.IsZero() && slices.ContainsFunc(moved[e.UID], t.Equal) {
				continue // shown where it moved to
			}
			it := Item{Title: e.Summary, Sub: e.Location, Tone: "event", Link: safeLink(e.URL, nil)}
			if e.AllDay {
				it.Date = t.Format("2006-01-02")
			} else {
				it.Date = t.UTC().Format(time.RFC3339)
			}
			out = append(out, it)
		}
	}
	return out
}
