package mikrotik

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/logs/logparse"
	"github.com/Bestbow35/rackward/internal/model"
)

// Logs (decision 0021): RouterOS keeps its log in memory (/rest/log, readable
// by the "read" group): logins by SSH / Winbox / web / API and failed ones,
// interface link changes, config changed by whom. The clock is read too:
// log times are local and often carry no date. Synthetic fixtures only —
// the lab's switch runs SwitchOS (decision 0007).

// Raw log files.
const (
	FileLog   = "logs/log.json"
	FileClock = "logs/clock.json"
)

// LogLines is /rest/log.
type LogLines []struct {
	ID      string `json:".id"`
	Time    string `json:"time"`
	Topics  string `json:"topics"`
	Message string `json:"message" scrub:"label"`
}

// Clock is /rest/system/clock.
type Clock struct {
	Date      string `json:"date"` // "2026-11-22" (7.10+) or "nov/22/2026"
	Time      string `json:"time"`
	GMTOffset string `json:"gmt-offset,omitempty"` // "+01:00"
}

// FetchLogs implements collector.LogReader. RouterOS can't filter its log by
// time over REST; the whole buffer (1000 lines by default) is read and
// entries already stored are skipped by their key.
func (c *Collector) FetchLogs(ctx context.Context, _ time.Time) (collector.Raw, error) {
	raw := collector.Raw{}
	for _, f := range []struct{ file, path string }{{FileClock, "system/clock"}, {FileLog, "log"}} {
		b, err := httpx.Get(ctx, c.hc, c.base+"/rest/"+f.path)
		if err != nil {
			return nil, err
		}
		raw[f.file] = b
	}
	return raw, nil
}

// ParseLogs implements collector.LogReader.
func (c *Collector) ParseLogs(raw collector.Raw) ([]model.LogEntry, error) {
	es, err := ParseLogs(raw)
	for i := range es {
		es[i].HostIP = c.host
	}
	return es, err
}

var months = map[string]time.Month{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8,
	"sep": 9, "oct": 10, "nov": 11, "dec": 12}

// deviceNow is the device's clock as a time in its own zone.
func deviceNow(c Clock) (time.Time, *time.Location, bool) {
	loc := time.UTC
	if off := c.GMTOffset; len(off) == 6 {
		h, _ := strconv.Atoi(off[1:3])
		m, _ := strconv.Atoi(off[4:6])
		secs := h*3600 + m*60
		if off[0] == '-' {
			secs = -secs
		}
		loc = time.FixedZone(off, secs)
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", c.Date+" "+c.Time, loc); err == nil {
		return t, loc, true
	}
	p := strings.Split(c.Date, "/")
	if len(p) == 3 {
		mon, ok := months[strings.ToLower(p[0])]
		d, _ := strconv.Atoi(p[1])
		y, _ := strconv.Atoi(p[2])
		hms, err := time.Parse("15:04:05", c.Time)
		if ok && err == nil {
			return time.Date(y, mon, d, hms.Hour(), hms.Minute(), hms.Second(), 0, loc), loc, true
		}
	}
	return time.Time{}, loc, false
}

// lineTime reads "15:04:05" (today), "jan/02 15:04:05" (this year) or
// "2006-01-02 15:04:05" against the device's clock.
func lineTime(s string, now time.Time, loc *time.Location) (time.Time, bool) {
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, loc); err == nil {
		return t, true
	}
	day, clock, hasDay := strings.Cut(s, " ")
	if !hasDay {
		clock, day = s, ""
	}
	hms, err := time.Parse("15:04:05", clock)
	if err != nil {
		return time.Time{}, false
	}
	y, mon, d := now.Date()
	if day != "" {
		md := strings.Split(day, "/")
		m, ok := months[strings.ToLower(md[0])]
		if len(md) != 2 || !ok {
			return time.Time{}, false
		}
		mon = m
		d, _ = strconv.Atoi(md[1])
	}
	t := time.Date(y, mon, d, hms.Hour(), hms.Minute(), hms.Second(), 0, loc)
	if t.After(now.Add(time.Hour)) { // last year's (or yesterday's, for a bare time)
		if day == "" {
			t = t.AddDate(0, 0, -1)
		} else {
			t = t.AddDate(-1, 0, 0)
		}
	}
	return t, true
}

func topicSeverity(topics []string) model.Severity {
	for _, t := range topics {
		switch t {
		case "critical":
			return model.SevCritical
		case "error":
			return model.SevError
		case "warning":
			return model.SevWarning
		case "debug":
			return model.SevDebug
		}
	}
	return model.SevInfo
}

// ParseLogs turns the log buffer into entries.
func ParseLogs(raw collector.Raw) ([]model.LogEntry, error) {
	var clock Clock
	if err := json.Unmarshal(raw[FileClock], &clock); err != nil {
		return nil, fmt.Errorf("mikrotik %s: %w", FileClock, err)
	}
	now, loc, ok := deviceNow(clock)
	if !ok {
		return nil, fmt.Errorf("mikrotik %s: clock %q %q not understood", FileClock, clock.Date, clock.Time)
	}
	var lines LogLines
	if err := json.Unmarshal(raw[FileLog], &lines); err != nil {
		return nil, fmt.Errorf("mikrotik %s: %w", FileLog, err)
	}
	var out []model.LogEntry
	for _, l := range lines {
		t, ok := lineTime(l.Time, now, loc)
		if !ok || l.Message == "" {
			continue
		}
		topics := strings.Split(l.Topics, ",")
		e := model.LogEntry{TS: t.UTC(), Severity: topicSeverity(topics), App: "routeros", Message: l.Message,
			Attrs: map[string]any{"topics": l.Topics}}
		logparse.Classify("", l.Message).Apply(&e)
		if e.Category == model.LogSystem {
			for _, tp := range topics {
				switch tp {
				case "account":
					e.Category = model.LogLogin
				case "interface":
					e.Category = model.LogPort
				case "dhcp", "wireless", "caps", "ospf", "bgp", "route":
					e.Category = model.LogNetwork
				case "firewall":
					e.Category = model.LogSecurity
				}
			}
		}
		if e.Severity == model.SevDebug {
			continue
		}
		e.Key = strconv.FormatInt(t.Unix(), 36) + ":" + hash(l.Topics+"|"+l.Message)
		out = append(out, e)
	}
	return out, nil
}

func hash(s string) string {
	var h uint64 = 14695981039346656037 // FNV-1a
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return strconv.FormatUint(h, 36)
}
