// Widget "calendar", ported from gethomepage/homepage v2.9.1 (HOMEPAGE_REF):
// src/widgets/calendar/widget.js, proxy.js, component.jsx, monthly.jsx, agenda.jsx and integrations/*.jsx.
// Homepage is licensed under the GNU GPL v3.0; this is a changed version: rewritten in Go for Rackward's
// server-side engine. The *arr apps come from Rackward's media apps and Home widgets (no key typed
// again), iCal addresses are sealed like keys, and the month and agenda views are two fields.

package widgets

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// calendarICals is how many iCal addresses a calendar takes.
const calendarICals = 3

// arrCalendar is how each *arr app's calendar is read and shown.
var arrCalendar = map[string]struct {
	path  string
	items func(ev map[string]any, base string) []Item
}{
	"sonarr": {"/api/v3/calendar?includeSeries=true&includeEpisodeFile=false&includeEpisodeImages=false",
		func(ev map[string]any, base string) []Item {
			d := Docs{"e": ev}
			title := toString(get(d, "e", "series.title"))
			if get(d, "e", "series.title") == nil {
				title = str(ev, "title")
			}
			se, _ := num(ev["seasonNumber"])
			ep, _ := num(ev["episodeNumber"])
			it := Item{Title: title, Sub: fmt.Sprintf("S%d E%d", int(se), int(ep)), Tone: "tv", Done: ev["hasFile"] == true,
				Date: str(ev, "airDateUtc")}
			if slug, _ := get(d, "e", "series.titleSlug").(string); slug != "" {
				it.Link = safeLink(base+"/series/"+url.PathEscape(slug), nil)
			}
			return []Item{it}
		}},
	"radarr": {"/api/v3/calendar", func(ev map[string]any, base string) []Item {
		var out []Item
		link := ""
		if slug := str(ev, "titleSlug"); slug != "" {
			link = safeLink(base+"/movie/"+url.PathEscape(slug), nil)
		}
		for _, k := range []struct{ key, what string }{{"inCinemas", "In cinemas"}, {"physicalRelease", "Physical release"},
			{"digitalRelease", "Digital release"}} {
			if d := str(ev, k.key); d != "" {
				out = append(out, Item{Title: str(ev, "title"), Sub: k.what, Tone: "movie", Done: ev["hasFile"] == true, Date: d, Link: link})
			}
		}
		return out
	}},
	"lidarr": {"/api/v1/calendar?includeArtist=true", func(ev map[string]any, _ string) []Item {
		artist := toString(get(Docs{"e": ev}, "e", "artist.artistName"))
		return []Item{{Title: strings.TrimSpace(artist + " - " + str(ev, "title")), Tone: "music", Date: str(ev, "releaseDate"),
			Done: truthy(get(Docs{"e": ev}, "e", "statistics.trackFileCount"))}}
	}},
	"readarr": {"/api/v1/calendar?includeAuthor=true", func(ev map[string]any, _ string) []Item {
		d := Docs{"e": ev}
		author, _ := get(d, "e", "author.authorName").(string)
		if author == "" {
			author = strings.TrimSpace(strings.Replace(str(ev, "authorTitle"), str(ev, "title"), "", 1))
		}
		title := author + " - " + str(ev, "title")
		if s := str(ev, "seriesTitle"); s != "" {
			title += " (" + s + ")"
		}
		return []Item{{Title: title, Tone: "book", Date: str(ev, "releaseDate"), Done: ev["grabbed"] == true}}
	}},
}

// calendarSpan is what a read covers: the month on show and the agenda's
// days (previous_days back, 45 ahead).
func calendarSpan(conf *Conf) (time.Time, time.Time) {
	now := nowFunc()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	from := monthStart(0)
	if a := today.AddDate(0, 0, -daysBack(conf)); a.Before(from) {
		from = a
	}
	to := monthStart(1)
	if b := today.AddDate(0, 0, 45); b.After(to) {
		to = b
	}
	return from, to
}

func init() {
	adapter := AdapterFunc(func(ctx context.Context, c *Client, conf *Conf, _ []string) (Docs, error) {
		from, to := calendarSpan(conf)
		var items []Item
		var failed []string
		sources := 0
		want := map[string]bool{}
		for _, n := range strings.Split(conf.In("apps"), ",") {
			if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
				want[n] = true
			}
		}
		if conf.Arrs != nil {
			arrs, err := conf.Arrs(ctx)
			if err != nil && len(arrs) == 0 {
				failed = append(failed, err.Error())
			}
			for _, a := range arrs {
				cal, ok := arrCalendar[a.Kind]
				if !ok || (len(want) > 0 && !want[strings.ToLower(a.Name)]) {
					continue
				}
				sources++
				got, err := readArrCalendar(ctx, c, a, cal.path, from, to)
				if err != nil {
					failed = append(failed, a.Name+": "+err.Error())
					continue
				}
				base := strings.TrimRight(a.URL, "/")
				for _, ev := range got {
					items = append(items, cal.items(ev, base)...)
				}
			}
		}
		for i := 1; i <= calendarICals; i++ {
			u := strings.TrimSpace(conf.In(fmt.Sprintf("ical%d", i)))
			if u == "" {
				continue
			}
			sources++
			got, err := readICal(ctx, c, u, from, to)
			if err != nil {
				failed = append(failed, fmt.Sprintf("iCal %d: %v", i, redact(err, u)))
				continue
			}
			items = append(items, got...)
		}
		if sources == 0 {
			if len(failed) > 0 {
				return nil, errorText(strings.Join(failed, "; "))
			}
			return nil, errorText("no calendars: add Sonarr, Radarr, Lidarr or Readarr (Media page or a Home widget), or an iCal address")
		}
		if len(failed) == sources {
			return nil, errorText(strings.Join(failed, "; "))
		}
		sort.SliceStable(items, func(i, j int) bool { return eventTime(items[i]).Before(eventTime(items[j])) })
		return Docs{"events": items, "failed": failed}, nil
	})
	events := func(d Docs) []Item {
		it, _ := d["events"].([]Item)
		return it
	}
	register(&Def{
		Slug: "calendar", Name: "Calendar", Upstream: up("calendar", "widget.js, proxy.js, component.jsx, monthly.jsx, agenda.jsx, integrations/*.jsx"),
		NoURL:       true,
		MinInterval: 300,
		ListLen:     10,
		Inputs: []Input{
			{Name: "apps", Label: "*arr apps", Type: "text",
				Help: "Names to show, comma-separated (as on the Media page or the widget's card). Empty: every Sonarr, Radarr, Lidarr and Readarr Rackward reads."},
			{Name: "ical1", Label: "iCal address", Type: "password", Secret: true, Help: "Optional: a calendar's iCal (.ics) address. Kept sealed, as private addresses carry a key."},
			{Name: "ical2", Label: "iCal address 2", Type: "password", Secret: true},
			{Name: "ical3", Label: "iCal address 3", Type: "password", Secret: true},
			{Name: "previous_days", Label: "Agenda: days back", Type: "number", Default: "0"},
		},
		Adapter: adapter,
		Fields: []Field{
			{Key: "month", Label: "Month", Format: FMonth, Default: true, From: []string{"events"}, Value: func(d Docs, _ *Conf) (any, error) {
				return events(d), nil
			}},
			{Key: "agenda", Label: "Agenda", Format: FAgenda, From: []string{"events"}, Value: func(d Docs, c *Conf) (any, error) {
				now := nowFunc()
				from, _ := calendarSpan(c)
				if a := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()); a.After(from) {
					from = a.AddDate(0, 0, -daysBack(c))
				}
				out := []Item{}
				for _, it := range events(d) {
					if !eventTime(it).Before(from) {
						out = append(out, it)
					}
				}
				return out, nil
			}},
			{Key: "failed", Label: "Not read", Format: FText, Optional: true, From: []string{"events"}, Value: func(d Docs, _ *Conf) (any, error) {
				f, _ := d["failed"].([]string)
				if len(f) == 0 {
					return nil, errAbsent
				}
				return strings.Join(f, "; "), nil
			}},
		},
		Guide: Guide{
			Needs: "Sonarr, Radarr, Lidarr or Readarr that Rackward already reads (on the Media page, or as a widget on Home), and/or iCal addresses.",
			Steps: []string{"Nothing to type for the *arr apps: the calendar uses every one Rackward reads, with the key it already holds. List names to show only some.",
				"For other calendars paste their iCal address (Google: Settings → the calendar → Secret address in iCal format; Nextcloud: the calendar's … → Copy subscription link).",
				"Pick Month or Agenda (or both) as the fields to show."},
			ReadOnly: "Rackward sends only GET requests: each *arr app's /calendar, and one GET per iCal address.",
			Failures: []string{"No calendars: add an *arr app on the Media page or an iCal address.",
				"Not read: one source failed (wrong key, address gone); the others still show.",
				"Repeating events with rules Rackward doesn't read (BYSETPOS, BYWEEKNO) show their first date only."},
		},
	})
}

// readArrCalendar reads one *arr app's calendar between from and to.
func readArrCalendar(ctx context.Context, c *Client, a Lent, path string, from, to time.Time) ([]map[string]any, error) {
	sub, err := NewClient(&Def{Slug: "calendar", Name: "Calendar"}, &Conf{URL: a.URL, Insecure: a.Insecure, CertSHA256: a.CertSHA256, Inputs: map[string]string{}},
		c.log, c.tr)
	if err != nil {
		return nil, err
	}
	defer sub.Close()
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	q := url.Values{"start": {from.UTC().Format(time.RFC3339)}, "end": {to.UTC().Format(time.RFC3339)}}
	v, err := sub.GetJSON(ctx, path+sep+q.Encode(), map[string]string{"X-Api-Key": a.Fields["api_key"]})
	if err != nil {
		return nil, err
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, errorText("not a calendar")
	}
	return objs(arr), nil
}

// readICal reads one iCal address (webcal:// is read over https).
func readICal(ctx context.Context, c *Client, u string, from, to time.Time) ([]Item, error) {
	if rest, ok := strings.CutPrefix(u, "webcal://"); ok {
		u = "https://" + rest
	}
	sub, err := NewClient(&Def{Slug: "calendar", Name: "Calendar", Accept: "text/calendar, */*;q=0.5"},
		&Conf{URL: u, Inputs: map[string]string{}}, c.log, c.tr)
	if err != nil {
		return nil, err
	}
	defer sub.Close()
	b, _, err := sub.Do(ctx, "GET", "", nil, nil, false)
	if err != nil {
		return nil, err
	}
	evs, err := parseICal(string(b), nowFunc().Location())
	if err != nil {
		return nil, err
	}
	return icalItems(evs, from, to), nil
}

// daysBack is the agenda's days before today (0–31; empty = 0).
func daysBack(c *Conf) int {
	n, _ := strconv.Atoi(strings.TrimSpace(c.In("previous_days")))
	return min(max(n, 0), 31)
}

// eventTime is when an item happens (a day's start for an all-day one).
func eventTime(it Item) time.Time {
	if t, err := time.Parse(time.RFC3339, it.Date); err == nil {
		return t
	}
	if t, err := time.ParseInLocation("2006-01-02", it.Date, nowFunc().Location()); err == nil {
		return t
	}
	return time.Time{}
}
