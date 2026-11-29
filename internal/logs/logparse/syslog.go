// Package logparse reads log lines: syslog framing (RFC 5424 / 3164) and
// what a line means (Classify). Pure functions only, so collectors can use
// them without depending on the store (decision 0021).
package logparse

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
)

// Message is one parsed syslog message.
type Message struct {
	TS       time.Time // zero = the message had none we understood
	Host     string
	App      string
	PID      string
	Facility int
	Severity model.Severity
	Text     string
}

// syslog severities 0–7 folded onto ours.
var sysSev = []model.Severity{model.SevCritical, model.SevCritical, model.SevCritical, model.SevError,
	model.SevWarning, model.SevNotice, model.SevInfo, model.SevDebug}

// ParseSyslog reads RFC 5424 and RFC 3164 (BSD) messages, and the usual
// variations: no PRI, an RFC 3339 timestamp in a BSD message (rsyslog),
// no hostname. now and loc date BSD timestamps, which have no year or zone.
func ParseSyslog(line string, now time.Time, loc *time.Location) Message {
	m := Message{Severity: model.SevInfo, Facility: 1}
	s := strings.TrimRight(line, "\r\n\x00")
	if strings.HasPrefix(s, "<") {
		if end := strings.IndexByte(s, '>'); end > 1 && end <= 4 {
			if pri, err := strconv.Atoi(s[1:end]); err == nil && pri >= 0 && pri <= 191 {
				m.Facility, m.Severity = pri/8, sysSev[pri%8]
				s = s[end+1:]
			}
		}
	}
	// RFC 5424: VERSION SP TIMESTAMP SP HOSTNAME SP APP-NAME SP PROCID SP MSGID SP SD [SP MSG]
	if strings.HasPrefix(s, "1 ") {
		f := strings.SplitN(s[2:], " ", 6)
		if len(f) == 6 {
			if t, err := time.Parse(time.RFC3339Nano, f[0]); err == nil {
				m.TS = t
			}
			m.Host, m.App, m.PID = nil5424(f[1]), nil5424(f[2]), nil5424(f[3])
			m.Text = strings.TrimPrefix(skipSD(f[5]), "\ufeff")
			return m
		}
	}
	// BSD: TIMESTAMP SP HOSTNAME SP TAG MSG
	if t, rest, ok := bsdTime(s, now, loc); ok {
		m.TS, s = t, rest
	} else if sp := strings.IndexByte(s, ' '); sp > 0 {
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999-0700"} {
			if t, err := time.Parse(layout, s[:sp]); err == nil {
				m.TS, s = t, s[sp+1:]
				break
			}
		}
	}
	s = strings.TrimLeft(s, " ")
	// A hostname is a first word that isn't itself the tag ("sshd[1]:" / "kernel:").
	if sp := strings.IndexByte(s, ' '); sp > 0 && !strings.HasSuffix(s[:sp], ":") && !strings.Contains(s[:sp], "[") {
		m.Host, s = strings.TrimRight(s[:sp], ","), s[sp+1:]
	}
	m.App, m.PID, m.Text = splitTag(s)
	return m
}

func nil5424(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

// skipSD drops RFC 5424 structured data ("-" or [id k="v"]...).
func skipSD(s string) string {
	if strings.HasPrefix(s, "- ") || s == "-" {
		return strings.TrimPrefix(strings.TrimPrefix(s, "-"), " ")
	}
	depth, esc := 0, false
	for i, r := range s {
		switch {
		case esc:
			esc = false
		case r == '\\':
			esc = true
		case r == '[':
			depth++
		case r == ']':
			depth--
			if depth == 0 && (i+1 >= len(s) || s[i+1] != '[') {
				return strings.TrimPrefix(s[i+1:], " ")
			}
		}
	}
	return s
}

func bsdTime(s string, now time.Time, loc *time.Location) (time.Time, string, bool) {
	if len(s) < 15 {
		return time.Time{}, s, false
	}
	t, err := time.ParseInLocation("Jan _2 15:04:05", s[:15], loc)
	if err != nil {
		return time.Time{}, s, false
	}
	rest := s[15:]
	// Some senders add fractions or a year: "Nov 22 10:00:00.123" / "Nov 22 2026 10:00:00" isn't handled.
	if strings.HasPrefix(rest, ".") {
		i := 1
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		rest = rest[i:]
	}
	now = now.In(loc)
	t = time.Date(now.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, loc)
	if t.After(now.Add(48 * time.Hour)) { // December's messages read in January
		t = t.AddDate(-1, 0, 0)
	}
	return t, rest, true
}

// splitTag splits "app[pid]: text" / "app: text"; without a tag, app is "".
func splitTag(s string) (app, pid, text string) {
	end := strings.IndexAny(s, " :[")
	if end <= 0 {
		return "", "", s
	}
	app = s[:end]
	rest := s[end:]
	if strings.HasPrefix(rest, "[") {
		close := strings.IndexByte(rest, ']')
		if close < 0 {
			return "", "", s
		}
		pid, rest = rest[1:close], rest[close+1:]
	}
	if !strings.HasPrefix(rest, ":") {
		return "", "", s
	}
	return app, pid, strings.TrimLeft(rest[1:], " ")
}

// Entry turns a received message into a log entry from sender.
func (m Message) Entry(sender string, received time.Time) model.LogEntry {
	text := CleanText(m.Text)
	e := model.LogEntry{TS: m.TS, ReceivedAt: received, Origin: model.OriginSyslog, Source: sender, Severity: m.Severity,
		Host: m.Host, HostIP: sender, App: m.App, Message: text}
	// Clocks on small devices are often unset: trust ours when theirs is far off.
	if e.TS.IsZero() || e.TS.Sub(received).Abs() > 7*24*time.Hour {
		e.TS = received
	}
	Classify(m.App, text).Apply(&e)
	if Unclassified(&e) {
		// Apps writing to stdout reach syslog at "info" whatever they meant:
		// the level they print in the line says more.
		if lvl := EmbeddedLevel(text); lvl != "" {
			e.Severity = lvl
		}
	}
	if e.Category == model.LogSystem && (m.Facility == 4 || m.Facility == 10) { // auth, authpriv
		e.Category = model.LogAccess
	}
	return e
}

// Unclassified: no rule knew the line (a plain system entry).
func Unclassified(e *model.LogEntry) bool {
	return e.Category == model.LogSystem && (e.Action == "" || e.Action == "kernel")
}

// ansi matches terminal colour codes, raw or as rsyslog escapes them (#033[34m).
var ansi = regexp.MustCompile(`(?:\x1b|#033)\[[0-9;]*[A-Za-z]`)

// CleanText drops colour codes and surrounding space.
func CleanText(s string) string { return strings.TrimSpace(ansi.ReplaceAllString(s, "")) }

// Levels an app prints: bracketed or key=value forms in any case; bare words
// only in capitals ("ERROR", zerolog's "WRN"), so "a tunnel error" isn't one.
var (
	lvlDebug = regexp.MustCompile(`(?i:\[(?:debug|trace|verbose)\]|\blevel=(?:debug|trace)\b|"level":"(?:debug|trace)")|(?:^|\s)(?:DEBUG|TRACE|DBG|TRC):?(?:\s|$)`)
	lvlError = regexp.MustCompile(`(?i:\[(?:error|err|fatal|crit|critical|panic)\]|\blevel=(?:error|err|fatal|crit|critical|panic)\b|"level":"(?:error|fatal|panic)")|(?:^|\s)(?:ERROR|FATAL|CRITICAL|PANIC|ERR|FTL):?(?:\s|$)`)
	lvlWarn  = regexp.MustCompile(`(?i:\[(?:warn|warning)\]|\blevel=(?:warn|warning)\b|"level":"warn(?:ing)?")|(?:^|\s)(?:WARN|WARNING|WRN):?(?:\s|$)`)
	lvlInfo  = regexp.MustCompile(`(?i:\[info\]|\blevel=info\b|"level":"info")|(?:^|\s)(?:INFO|INF):?(?:\s|$)`)
)

// EmbeddedLevel reads the level an app printed in its own line ("[debug]",
// "level=warn", "ERROR …", "[INFO]"), or "".
func EmbeddedLevel(s string) model.Severity {
	if len(s) > 200 {
		s = s[:200] // the level is near the start; don't scan a long payload
	}
	switch {
	case lvlError.MatchString(s):
		return model.SevError
	case lvlWarn.MatchString(s):
		return model.SevWarning
	case lvlDebug.MatchString(s):
		return model.SevDebug
	case lvlInfo.MatchString(s):
		return model.SevInfo
	}
	return ""
}
