package truenas

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/collector/httpx"
	"github.com/Bestbow35/rackward/internal/model"
)

// Logs (decision 0021): TrueNAS's audit trail (audit.query, readable by a
// Read-only Administrator): sign-ins to the web UI and API (failed ones too),
// sign-outs, sudo, and settings changed through the middleware; plus SMB
// sign-ins. Rackward's own logins (the API key's user) are left out.

// Raw log files.
const (
	FileAuditMiddleware = "logs/audit-middleware.json"
	FileAuditSudo       = "logs/audit-sudo.json"
	FileAuditSMB        = "logs/audit-smb.json"
)

// AuditEntries is audit.query's result.
type AuditEntries []wireAudit

type wireAudit struct {
	AuditID   string         `json:"audit_id"`
	Timestamp int64          `json:"message_timestamp"`
	Address   string         `json:"address,omitempty"`
	Username  string         `json:"username,omitempty" scrub:"name"`
	Service   string         `json:"service"`
	Event     string         `json:"event"`
	EventData map[string]any `json:"event_data,omitempty"`
	Success   *bool          `json:"success,omitempty"`
}

const auditLimit = 1000

var auditFields = []string{"audit_id", "message_timestamp", "address", "username", "service", "event", "event_data", "success"}

// FetchLogs implements collector.LogReader.
func (c *Collector) FetchLogs(ctx context.Context, since time.Time) (collector.Raw, error) {
	raw := collector.Raw{}
	ver := c.apiVersion(ctx, raw)
	tlsCfg, err := httpx.TLSConfig(c.opts)
	if err != nil {
		return nil, err
	}
	ws := *c.base
	ws.Scheme = map[string]string{"https": "wss", "http": "ws"}[c.base.Scheme]
	ws.Path = "/api/" + ver
	conn, err := dial(ctx, ws.String(), tlsCfg)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	ok, err := conn.Call(ctx, "auth.login_with_api_key", c.key)
	if err != nil {
		return nil, fmt.Errorf("login: %w", err)
	}
	if string(ok) != "true" {
		return nil, fmt.Errorf("login: API key refused (check it, and that its user is enabled)")
	}
	self := ""
	if b, err := conn.Call(ctx, "auth.me"); err == nil {
		var me struct {
			Name string `json:"pw_name"`
		}
		if json.Unmarshal(b, &me) == nil {
			self = me.Name
		}
	}
	filters := [][]any{{"message_timestamp", ">=", since.Unix()}}
	if self != "" {
		filters = append(filters, []any{"username", "!=", self})
	}
	opts := map[string]any{"limit": auditLimit, "order_by": []string{"message_timestamp"}, "select": auditFields}
	// One audit database per request (TrueNAS 25.10 refuses more).
	var missing []string
	for _, q := range []struct {
		file, service string
		extra         []any
	}{
		{FileAuditMiddleware, "MIDDLEWARE", nil},
		{FileAuditSudo, "SUDO", nil},
		{FileAuditSMB, "SMB", []any{"event", "=", "AUTHENTICATION"}}, // file access is far too chatty
	} {
		f := filters[:len(filters):len(filters)]
		if q.extra != nil {
			f = append(f, q.extra)
		}
		b, err := conn.Call(ctx, "audit.query", map[string]any{"services": []string{q.service},
			"query-filters": f, "query-options": opts})
		if err != nil {
			if ctx.Err() != nil || q.service == "MIDDLEWARE" {
				return nil, fmt.Errorf("audit.query %s: %w", q.service, err)
			}
			missing = append(missing, q.service+" audit: "+err.Error())
			continue
		}
		raw[q.file] = b
	}
	if len(missing) > 0 {
		raw["_missing.txt"] = []byte(strings.Join(missing, "\n") + "\n")
	}
	return raw, nil
}

// ParseLogs implements collector.LogReader.
func (c *Collector) ParseLogs(raw collector.Raw) ([]model.LogEntry, error) {
	es, err := ParseLogs(raw)
	for i := range es {
		es[i].HostIP = c.base.Hostname()
	}
	return es, err
}

// noisyMethods are audited calls that aren't changes anyone looks for.
var noisyMethods = map[string]bool{
	"auth.generate_token": true, "auth.login": true, "auth.login_ex": true, "auth.logout": true,
	"auth.login_with_api_key": true, "auth.login_with_token": true, "auth.set_attribute": true,
}

// ParseLogs turns audit records into entries.
func ParseLogs(raw collector.Raw) ([]model.LogEntry, error) {
	var out []model.LogEntry
	for _, f := range []string{FileAuditMiddleware, FileAuditSudo, FileAuditSMB} {
		b, ok := raw[f]
		if !ok {
			continue
		}
		var as AuditEntries
		if err := json.Unmarshal(b, &as); err != nil {
			return nil, fmt.Errorf("truenas %s: %w", f, err)
		}
		for _, a := range as {
			if e, ok := auditEntry(a); ok {
				out = append(out, e)
			}
		}
	}
	return out, nil
}

func str(m map[string]any, path ...string) string {
	var v any = m
	for _, p := range path {
		mm, ok := v.(map[string]any)
		if !ok {
			return ""
		}
		v = mm[p]
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return fmt.Sprint(x)
	}
	return ""
}

var credNames = map[string]string{
	"API_KEY": "an API key", "LOGIN_PASSWORD": "a password", "LOGIN_TWOFACTOR": "a password and 2FA code",
	"TOKEN": "a session token", "LOGIN_ONETIME_PASSWORD": "a one-time password", "UNIX_SOCKET": "the local socket",
}

func auditEntry(a wireAudit) (model.LogEntry, bool) {
	if a.AuditID == "" || a.Timestamp == 0 {
		return model.LogEntry{}, false
	}
	ok := a.Success == nil || *a.Success
	e := model.LogEntry{TS: time.Unix(a.Timestamp, 0).UTC(), Severity: model.SevInfo, Actor: a.Username, Remote: a.Address,
		App: strings.ToLower(a.Service), Key: a.AuditID, Attrs: map[string]any{"event": a.Event}}
	if ok {
		e.Outcome = model.OutcomeSuccess
	} else {
		e.Outcome, e.Severity = model.OutcomeFailure, model.SevWarning
	}
	d := a.EventData
	switch {
	case a.Service == "SUDO":
		e.Category, e.Action, e.Severity = model.LogAccess, "sudo", model.SevNotice
		verdict := "accept"
		if strings.EqualFold(a.Event, "REJECT") || !ok {
			verdict, e.Action, e.Severity, e.Outcome = "reject", "sudo_failed", model.SevWarning, model.OutcomeFailure
		}
		cmd := str(d, "sudo", verdict, "command")
		if args := str(d, "sudo", verdict, "command_args"); args != "" {
			cmd = args
		}
		e.Subject = cmd
		if u := str(d, "sudo", verdict, "submituser"); u != "" {
			e.Actor = u
		}
		if verdict == "accept" {
			e.Message = "Ran with sudo: " + first(cmd, "a command")
		} else {
			e.Message = "sudo refused: " + first(cmd, "a command")
		}
	case a.Event == "AUTHENTICATION":
		e.Category, e.Action = model.LogLogin, "login"
		cred := str(d, "credentials", "credentials")
		how := first(credNames[cred], strings.ToLower(strings.ReplaceAll(cred, "_", " ")))
		key := str(d, "credentials", "credentials_data", "api_key", "name")
		where := "TrueNAS"
		if a.Service == "SMB" {
			where = "SMB shares"
		}
		if ok {
			e.Message = "Signed in to " + where
			if how != "" {
				e.Message += " with " + how
			}
			if key != "" {
				e.Message += " (" + key + ")"
			}
		} else {
			e.Action = "login_failed"
			e.Message = "Sign-in to " + where + " failed"
			if err := str(d, "error"); err != "" {
				e.Message += ": " + err
			}
		}
		if cred != "" {
			e.Attrs["method"] = cred
		}
	case a.Event == "LOGOUT":
		e.Category, e.Action, e.Message = model.LogLogin, "logout", "Signed out of TrueNAS"
	case a.Event == "METHOD_CALL":
		method := str(d, "method")
		if noisyMethods[method] {
			return model.LogEntry{}, false
		}
		e.Category, e.Action, e.Subject = model.LogConfig, "config_changed", method
		desc := first(str(d, "description"), method)
		if ok {
			e.Message = desc
		} else {
			e.Message = desc + " — refused"
			e.Category = model.LogSecurity
		}
		e.Attrs["method"] = method
	default:
		e.Category, e.Action = model.LogSystem, strings.ToLower(a.Event)
		e.Message = first(str(d, "description"), a.Service+" "+strings.ToLower(a.Event))
	}
	return e, true
}

func first(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
