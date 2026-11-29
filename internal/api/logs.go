package api

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// Logs (decision 0021, logs.go): GET /api/logs (paged, filtered),
// /api/logs/summary (counts + timeline), /api/logs/export (CSV / JSON),
// /api/logs/setup (syslog listener + sources that read logs), /api/logs/{id}.

// LogData is the store's log reads.
type LogData interface {
	Logs(ctx context.Context, q store.LogQuery) ([]model.LogEntry, error)
	LogEntry(ctx context.Context, id int64) (model.LogEntry, error)
	LogSummary(ctx context.Context, q store.LogQuery, bucket time.Duration) (*store.LogSummary, error)
	LogSenders(ctx context.Context, since time.Time) ([]store.LogSender, error)
}

// LogSetup describes how logs reach Rackward, for the "send logs here" panel.
type LogSetup struct {
	Syslog struct {
		On     bool     `json:"on"`
		Listen string   `json:"listen"` // host:port
		Port   int      `json:"port"`
		Allow  []string `json:"allow"`
		Rate   int      `json:"rate"`
		Error  string   `json:"error,omitempty"` // the listener couldn't open
	} `json:"syslog"`
	Sources []LogSourceInfo `json:"sources"`
	// Retention and cap, for the page's footer.
	RetentionDays int `json:"retention_days"`
	MaxEntries    int `json:"max_entries"`
}

// LogSourceInfo is one source and whether its own log is read.
type LogSourceInfo struct {
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Reads    bool      `json:"reads"`              // the kind can read its log
	LastRead time.Time `json:"last_read,omitzero"` // newest entry read
	Problem  string    `json:"problem,omitempty"`  // why it can't (or can only partly)
}

// LogEntryDTO is an entry with its device's name.
type LogEntryDTO struct {
	model.LogEntry
	DeviceName string `json:"device_name,omitempty"`
}

func logDTOs(es []model.LogEntry, name func(string) string) []LogEntryDTO {
	out := make([]LogEntryDTO, 0, len(es))
	for _, e := range es {
		d := LogEntryDTO{LogEntry: e}
		if e.DeviceID != "" && name != nil {
			d.DeviceName = name(e.DeviceID)
		}
		out = append(out, d)
	}
	return out
}

// deviceNames maps device IDs to display names from the stored state.
func (s *server) deviceNames(ctx context.Context) func(string) string {
	if s.data == nil {
		return nil
	}
	st, err := s.data.LoadState(ctx)
	if err != nil {
		return nil
	}
	m := map[string]string{}
	for i := range st.Devices {
		m[st.Devices[i].ID] = displayName(&st.Devices[i])
	}
	return func(id string) string { return m[id] }
}

var logRanges = map[string]time.Duration{"15m": 15 * time.Minute, "1h": time.Hour, "6h": 6 * time.Hour,
	"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour, "90d": 90 * 24 * time.Hour}

func parseTime(s string) (time.Time, error) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return time.UnixMilli(n).UTC(), nil
	}
	return time.Parse(time.RFC3339Nano, s)
}

// logQuery reads the filters shared by the list, summary and export.
func logQuery(r *http.Request, now time.Time) (store.LogQuery, error) {
	v := r.URL.Query()
	q := store.LogQuery{
		Categories: splitList(v.Get("category")), Origins: splitList(v.Get("origin")),
		DeviceID: v.Get("device"), Source: v.Get("source"), Actor: v.Get("actor"), Remote: v.Get("remote"),
		Host: v.Get("host"), Outcome: v.Get("outcome"), Text: strings.TrimSpace(v.Get("q")),
	}
	for _, c := range q.Categories {
		if !slices.Contains(model.LogCategories, model.LogCategory(c)) {
			return q, fmt.Errorf("unknown category %q", c)
		}
	}
	if q.Outcome != "" && q.Outcome != model.OutcomeSuccess && q.Outcome != model.OutcomeFailure {
		return q, errors.New("outcome must be success or failure")
	}
	if sev := v.Get("severity"); sev != "" {
		if !slices.Contains(model.Severities, model.Severity(sev)) {
			return q, fmt.Errorf("unknown severity %q", sev)
		}
		q.MinSeverity = model.Severity(sev).Rank()
	}
	if rg := v.Get("range"); rg != "" {
		d, ok := logRanges[rg]
		if !ok {
			return q, fmt.Errorf("range must be one of 15m, 1h, 6h, 24h, 7d, 30d, 90d")
		}
		q.From, q.To = now.Add(-d), now
	}
	for name, dst := range map[string]*time.Time{"from": &q.From, "to": &q.To} {
		if s := v.Get(name); s != "" {
			t, err := parseTime(s)
			if err != nil {
				return q, fmt.Errorf("%s must be RFC 3339 or Unix milliseconds", name)
			}
			*dst = t
		}
	}
	if !q.From.IsZero() && !q.To.IsZero() && !q.From.Before(q.To) {
		return q, errors.New("from must be before to")
	}
	if len(q.Text) > 200 {
		return q, errors.New("search is limited to 200 characters")
	}
	return q, nil
}

// Cursors are "<unix ms>.<id>": the last entry of a page.
func cursor(e model.LogEntry) string { return fmt.Sprintf("%d.%d", e.TS.UnixMilli(), e.ID) }

func parseCursor(s string) (*store.LogCursor, error) {
	ms, id, ok := strings.Cut(s, ".")
	t, err1 := strconv.ParseInt(ms, 10, 64)
	n, err2 := strconv.ParseInt(id, 10, 64)
	if !ok || err1 != nil || err2 != nil {
		return nil, errors.New("before must be a cursor from a previous page")
	}
	return &store.LogCursor{TS: time.UnixMilli(t).UTC(), ID: n}, nil
}

func (s *server) logsReady(w http.ResponseWriter) bool {
	if s.logs == nil {
		writeError(w, http.StatusServiceUnavailable, "logs are not available")
		return false
	}
	return true
}

func (s *server) logList(w http.ResponseWriter, r *http.Request) {
	if !s.logsReady(w) {
		return
	}
	q, err := logQuery(r, time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	q.Limit = 200
	v := r.URL.Query()
	if l := v.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 1000 {
			writeError(w, http.StatusBadRequest, "limit must be 1–1000")
			return
		}
		q.Limit = n
	}
	if b := v.Get("before"); b != "" {
		if q.Before, err = parseCursor(b); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if a := v.Get("after_id"); a != "" {
		if q.AfterID, err = strconv.ParseInt(a, 10, 64); err != nil || q.AfterID < 0 {
			writeError(w, http.StatusBadRequest, "after_id must be an entry id")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	es, err := s.logs.Logs(ctx, q)
	if err != nil {
		s.log.Error("api: logs", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read logs")
		return
	}
	out := map[string]any{"entries": logDTOs(es, s.deviceNames(ctx))}
	if n := len(es); n > 0 && n == q.Limit {
		out["next"] = cursor(es[n-1])
	}
	writeJSON(w, http.StatusOK, out)
}

// bucketFor picks a timeline bar width that gives at most ~120 bars.
func bucketFor(span time.Duration) time.Duration {
	for _, b := range []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute,
		30 * time.Minute, time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour} {
		if span/b <= 120 {
			return b
		}
	}
	return 24 * time.Hour
}

func (s *server) logSummary(w http.ResponseWriter, r *http.Request) {
	if !s.logsReady(w) {
		return
	}
	now := time.Now().UTC()
	q, err := logQuery(r, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if q.From.IsZero() {
		q.From = now.Add(-24 * time.Hour)
	}
	if q.To.IsZero() {
		q.To = now
	}
	b := bucketFor(q.To.Sub(q.From))
	q.From = q.From.Truncate(b) // whole bars
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	sum, err := s.logs.LogSummary(ctx, q, b)
	if err != nil {
		s.log.Error("api: log summary", "err", err)
		writeError(w, http.StatusInternalServerError, "could not count logs")
		return
	}
	type recurring struct {
		store.Recurring
		DeviceNames []string `json:"device_names"`
	}
	names := s.deviceNames(ctx)
	rec := make([]recurring, 0, len(sum.Recurring))
	for _, r := range sum.Recurring {
		x := recurring{Recurring: r, DeviceNames: []string{}}
		for _, id := range r.DeviceIDs {
			if names == nil {
				break
			}
			if n := names(id); n != "" {
				x.DeviceNames = append(x.DeviceNames, n)
			}
		}
		rec = append(rec, x)
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": sum, "recurring": rec, "from": q.From, "to": q.To,
		"categories": model.LogCategories, "severities": model.Severities})
}

func (s *server) logByID(w http.ResponseWriter, r *http.Request) {
	if !s.logsReady(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "id must be an entry id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	e, err := s.logs.LogEntry(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such entry")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the entry")
		return
	}
	writeJSON(w, http.StatusOK, logDTOs([]model.LogEntry{e}, s.deviceNames(ctx))[0])
}

const maxExport = 50000

// csvSafe stops a spreadsheet from running a cell as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (s *server) logExport(w http.ResponseWriter, r *http.Request) {
	if !s.logsReady(w) {
		return
	}
	q, err := logQuery(r, time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "json" {
		writeError(w, http.StatusBadRequest, "format must be csv or json")
		return
	}
	q.Limit = maxExport
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	es, err := s.logs.Logs(ctx, q)
	if err != nil {
		s.log.Error("api: log export", "err", err)
		writeError(w, http.StatusInternalServerError, "could not read logs")
		return
	}
	rows := logDTOs(es, s.deviceNames(ctx))
	name := "rackward-logs-" + time.Now().UTC().Format("20060102-1504") + "." + format
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if len(es) == maxExport {
		w.Header().Set("X-Rackward-Truncated", strconv.Itoa(maxExport))
	}
	if format == "json" {
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rows)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"time", "severity", "category", "action", "outcome", "device", "host", "host_ip", "app",
		"actor", "remote", "subject", "message", "origin", "source"})
	for _, e := range rows {
		_ = cw.Write([]string{e.TS.UTC().Format(time.RFC3339), string(e.Severity), string(e.Category), e.Action, e.Outcome,
			csvSafe(e.DeviceName), csvSafe(e.Host), e.HostIP, csvSafe(e.App), csvSafe(e.Actor), csvSafe(e.Remote),
			csvSafe(e.Subject), csvSafe(e.Message), e.Origin, csvSafe(e.Source)})
	}
	cw.Flush()
}

func (s *server) logSetupInfo(w http.ResponseWriter, r *http.Request) {
	if !s.logsReady(w) {
		return
	}
	var info LogSetup
	if s.logSetup != nil {
		info = s.logSetup(r.Context())
	}
	if info.Syslog.Allow == nil {
		info.Syslog.Allow = []string{}
	}
	if info.Sources == nil {
		info.Sources = []LogSourceInfo{}
	}
	ctx, cancel := context.WithTimeout(r.Context(), dbTimeout)
	defer cancel()
	senders, err := s.logs.LogSenders(ctx, time.Now().Add(-7*24*time.Hour))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read syslog senders")
		return
	}
	names := s.deviceNames(ctx)
	type sender struct {
		store.LogSender
		DeviceName string `json:"device_name,omitempty"`
	}
	out := make([]sender, 0, len(senders))
	for _, x := range senders {
		d := sender{LogSender: x}
		if names != nil && x.DeviceID != "" {
			d.DeviceName = names(x.DeviceID)
		}
		out = append(out, d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"setup": info, "senders": out})
}
