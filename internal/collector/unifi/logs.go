package unifi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/model"
)

// Logs (decision 0021): the Network application's system log
// (POST v2/api/site/<site>/system-log/all — a query; a View Only account can
// read it): admin sign-ins with their address, settings changed, clients
// joining, leaving and roaming, VPN sessions, firewall blocks, port and
// device trouble, internet outages.

// SystemLogFile is the raw file for one page of the system log.
func SystemLogFile(page int) string { return fmt.Sprintf("logs/system-log-%d.json", page) }

const (
	sysLogPageSize = 1000
	sysLogMaxPages = 5
)

// SystemLog is one page of system-log/all.
type SystemLog struct {
	Data       []wireSysLog `json:"data"`
	PageNumber int          `json:"page_number"`
	TotalPages int          `json:"total_page_count"`
}

type wireSysLog struct {
	ID          string                     `json:"id"`
	Timestamp   int64                      `json:"timestamp"` // ms
	Category    string                     `json:"category,omitempty"`
	Subcategory string                     `json:"subcategory,omitempty"`
	Event       string                     `json:"event,omitempty"`
	Key         string                     `json:"key,omitempty"`
	Severity    string                     `json:"severity,omitempty"`
	Title       string                     `json:"title_raw,omitempty"`
	MessageRaw  string                     `json:"message_raw,omitempty"`
	Message     string                     `json:"message,omitempty"` // admin-activity entries
	Parameters  map[string]json.RawMessage `json:"parameters,omitempty"`
	// Admin activity entries carry these at the top level instead.
	Admin    *wireParam `json:"admin,omitempty"`
	IP       string     `json:"ip,omitempty"`
	Platform string     `json:"platform,omitempty"`
}

type wireParam struct {
	ID       string `json:"id,omitempty" scrub:"label"`
	Name     string `json:"name,omitempty" scrub:"name"`
	Hostname string `json:"hostname,omitempty" scrub:"host"`
	IP       string `json:"ip,omitempty"`
}

func (c *Collector) systemLogPath() string {
	return c.prefix + "/v2/api/site/" + url.PathEscape(c.cfg.Site) + "/system-log/all"
}

// FetchLogs implements collector.LogReader.
func (c *Collector) FetchLogs(ctx context.Context, since time.Time) (raw collector.Raw, err error) {
	csrf := ""
	if c.cfg.APIKey == "" {
		if csrf, err = c.loginWith(ctx, c.logHC); err != nil {
			return nil, err
		}
		defer func() {
			lctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = c.logoutWith(lctx, c.logHC, csrf)
		}()
	}
	raw = collector.Raw{}
	to := time.Now().Add(time.Minute).UnixMilli()
	for page := range sysLogMaxPages {
		body, err := json.Marshal(map[string]any{"timestampFrom": since.UnixMilli(), "timestampTo": to,
			"pageSize": sysLogPageSize, "pageNumber": page})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+c.systemLogPath(), bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if csrf != "" {
			req.Header.Set("X-Csrf-Token", csrf)
		}
		b, _, err := httpx.Do(c.logHC, req)
		if err != nil {
			return nil, fmt.Errorf("system log: %w", err)
		}
		raw[SystemLogFile(page)] = b
		var p SystemLog
		if json.Unmarshal(b, &p) != nil || page+1 >= p.TotalPages {
			break
		}
	}
	return raw, nil
}

// ParseLogs implements collector.LogReader.
func (c *Collector) ParseLogs(raw collector.Raw) ([]model.LogEntry, error) {
	es, err := ParseLogs(raw)
	if err != nil {
		return nil, err
	}
	out := es[:0]
	for _, e := range es {
		if e.Category == model.LogLogin && strings.EqualFold(e.Actor, c.cfg.Username) && c.cfg.Username != "" {
			continue // Rackward's own sign-ins
		}
		out = append(out, e)
	}
	return out, nil
}

var sevs = map[string]model.Severity{
	"LOW": model.SevInfo, "MEDIUM": model.SevNotice, "HIGH": model.SevWarning, "VERY_HIGH": model.SevError, "CRITICAL": model.SevCritical,
}

var cats = map[string]model.LogCategory{
	"CLIENT_DEVICES": model.LogClient, "SECURITY": model.LogSecurity, "VPN": model.LogAccess,
	"UNIFI_ETHERNET_PORTS": model.LogPort, "INTERNET_AND_WAN": model.LogNetwork, "UNIFI_DEVICES": model.LogDevice,
	"POWER": model.LogDevice, "UPDATES": model.LogSystem, "SYSTEM": model.LogSystem,
}

// ParseLogs turns system-log pages into entries.
func ParseLogs(raw collector.Raw) ([]model.LogEntry, error) {
	var out []model.LogEntry
	seen := map[string]bool{}
	for page := 0; ; page++ {
		b, ok := raw[SystemLogFile(page)]
		if !ok {
			break
		}
		var p SystemLog
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("unifi %s: %w", SystemLogFile(page), err)
		}
		for _, x := range p.Data {
			if x.ID == "" || x.Timestamp == 0 || seen[x.ID] {
				continue
			}
			seen[x.ID] = true
			out = append(out, sysLogEntry(x))
		}
	}
	return out, nil
}

var placeholder = regexp.MustCompile(`\{([A-Z0-9_]+)\}`)

func param(x wireSysLog, k string) wireParam {
	if k == "ADMIN" && x.Admin != nil {
		return *x.Admin
	}
	if k == "IP" && x.IP != "" && x.Parameters["IP"] == nil {
		return wireParam{Name: x.IP}
	}
	if k == "PLATFORM" && x.Platform != "" && x.Parameters["PLATFORM"] == nil {
		return wireParam{Name: x.Platform}
	}
	v, ok := x.Parameters[k]
	if !ok {
		return wireParam{}
	}
	var p wireParam
	if json.Unmarshal(v, &p) == nil {
		return p
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return wireParam{Name: s}
	}
	var n float64
	if json.Unmarshal(v, &n) == nil {
		return wireParam{Name: strconv.FormatFloat(n, 'f', -1, 64)}
	}
	return wireParam{}
}

func (p wireParam) text() string { return first(p.Name, p.Hostname, p.IP, p.ID) }

func sysLogEntry(x wireSysLog) model.LogEntry {
	e := model.LogEntry{TS: time.UnixMilli(x.Timestamp).UTC(), Category: model.LogSystem, Severity: model.SevInfo,
		App: "unifi", Key: x.ID, Action: strings.ToLower(first(x.Event, x.Key)), Attrs: map[string]any{}}
	if c, ok := cats[x.Category]; ok {
		e.Category = c
	}
	if s, ok := sevs[x.Severity]; ok {
		e.Severity = s
	}
	tmpl := first(x.MessageRaw, x.Message, x.Title)
	e.Message = placeholder.ReplaceAllStringFunc(tmpl, func(m string) string {
		if t := param(x, m[1:len(m)-1]).text(); t != "" {
			return t
		}
		return m
	})
	if x.Title != "" {
		e.Attrs["title"] = placeholder.ReplaceAllStringFunc(x.Title, func(m string) string {
			return first(param(x, m[1:len(m)-1]).text(), m)
		})
	}
	admin := param(x, "ADMIN")
	ip := param(x, "IP").text()
	dev := param(x, "DEVICE")
	client := param(x, "CLIENT")
	console := param(x, "CONSOLE_NAME").text()
	e.Host, e.HostIP = first(dev.Name, console), dev.IP
	switch {
	case x.Category == "AUDIT" || x.Admin != nil:
		e.Actor, e.Remote, e.Host, e.HostIP = admin.text(), ip, console, ""
		if p := param(x, "PLATFORM").text(); p != "" {
			e.Attrs["platform"] = p
		}
		if first(x.Event, x.Key) == "ADMIN_ACCESS" {
			e.Category, e.Action, e.Outcome = model.LogLogin, "login", model.OutcomeSuccess
		} else {
			e.Category, e.Action = model.LogConfig, "config_changed"
			e.Subject = strings.TrimSpace(param(x, "OBJECT").text() + " " + param(x, "SECTION").text())
		}
		if e.Severity == model.SevNotice {
			e.Severity = model.SevInfo
		}
	case e.Category == model.LogClient:
		// On the client's own page; the access point / switch stays in the text.
		e.Host, e.HostIP = first(client.Hostname, client.Name), client.IP
		e.Subject = first(param(x, "WLAN").text(), param(x, "NETWORK").text())
		if p := param(x, "DEVICE_WITH_PORT").text(); p != "" {
			e.Attrs["switch_port"] = p
		}
	case e.Category == model.LogAccess: // VPN
		e.Actor, e.Remote = client.text(), ip
		e.Action = strings.ToLower(x.Event)
	case e.Category == model.LogSecurity:
		src := param(x, "SRC_CLIENT")
		e.Remote, e.Subject = first(src.IP, src.text()), param(x, "DST_IP").text()
	case e.Category == model.LogPort:
		e.Subject = first(param(x, "DEVICE_WITH_PORT").text(), param(x, "PORT").text())
	case e.Category == model.LogNetwork:
		e.Subject = first(param(x, "WAN_ID").text(), param(x, "PORT").text())
	}
	if len(e.Attrs) == 0 {
		e.Attrs = nil
	}
	return e
}

func first(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
