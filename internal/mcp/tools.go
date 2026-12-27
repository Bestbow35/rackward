package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// F is one field of an answer; O is an answer with its fields in order (names
// before IDs). Empty values (nil, "", empty lists and objects) are left out.
type F struct {
	K string
	V any
}

// O is an ordered JSON object.
type O []F

// MarshalJSON writes the fields in order, skipping empty ones.
func (o O) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	n := 0
	for _, f := range o {
		if empty(f.V) {
			continue
		}
		v, err := json.Marshal(f.V)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.K, err)
		}
		if n > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(f.K)
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
		n++
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func empty(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case string:
		return x == ""
	case O:
		return len(x) == 0
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Map:
		return rv.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

// param is one argument a tool takes.
type param struct {
	Name     string
	Type     string // string | integer | boolean
	About    string
	Required bool
	Enum     []string
}

// tool is one MCP tool. run only reads, through r.
type tool struct {
	Name   string
	Title  string
	About  string
	Params []param
	run    func(ctx context.Context, r Reader, a args) (O, error)
}

var tools []*tool // in the order tools/list gives them (tool_*.go adds them in init)

func toolByName(name string) *tool {
	for _, t := range tools {
		if t.Name == name {
			return t
		}
	}
	return nil
}

func (t *tool) describe() map[string]any {
	props := map[string]any{}
	var req []string
	for _, p := range t.Params {
		s := map[string]any{"type": p.Type, "description": p.About}
		if p.Type == "integer" && p.Name == "limit" {
			s["minimum"], s["maximum"] = 1, maxLimit
		}
		if len(p.Enum) > 0 {
			s["enum"] = p.Enum
		}
		props[p.Name] = s
		if p.Required {
			req = append(req, p.Name)
		}
	}
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(req) > 0 {
		schema["required"] = req
	}
	return map[string]any{
		"name": t.Name, "title": t.Title, "description": t.About, "inputSchema": schema,
		"annotations": map[string]any{"title": t.Title, "readOnlyHint": true, "destructiveHint": false,
			"idempotentHint": true, "openWorldHint": false},
	}
}

// argError is a problem with what the client asked: the tool's answer says so.
type argError struct{ msg string }

func (e argError) Error() string { return e.msg }

func badArg(format string, a ...any) error { return argError{fmt.Sprintf(format, a...)} }

// args are a call's checked arguments.
type args map[string]any

func newArgs(t *tool, in map[string]any) (args, error) {
	out := args{}
	for k, v := range in {
		var p *param
		for i := range t.Params {
			if t.Params[i].Name == k {
				p = &t.Params[i]
			}
		}
		if p == nil {
			var names []string
			for _, q := range t.Params {
				names = append(names, q.Name)
			}
			return nil, badArg("%s takes no argument %q (it takes: %s)", t.Name, k, strings.Join(names, ", "))
		}
		switch p.Type {
		case "string":
			s, ok := v.(string)
			if !ok {
				return nil, badArg("%s must be a string", k)
			}
			s = strings.TrimSpace(s)
			if len(p.Enum) > 0 && s != "" && !slices.Contains(p.Enum, s) {
				return nil, badArg("%s must be one of %s", k, strings.Join(p.Enum, ", "))
			}
			if len(s) > 512 {
				return nil, badArg("%s is too long", k)
			}
			out[k] = s
		case "integer":
			f, ok := v.(float64)
			if !ok || f != float64(int(f)) {
				return nil, badArg("%s must be a whole number", k)
			}
			out[k] = int(f)
		case "boolean":
			b, ok := v.(bool)
			if !ok {
				return nil, badArg("%s must be true or false", k)
			}
			out[k] = b
		}
	}
	for _, p := range t.Params {
		if p.Required && out.str(p.Name) == "" {
			return nil, badArg("%s needs %s: %s", t.Name, p.Name, p.About)
		}
	}
	return out, nil
}

func (a args) str(k string) string {
	s, _ := a[k].(string)
	return s
}

func (a args) boolean(k string, def bool) bool {
	if b, ok := a[k].(bool); ok {
		return b
	}
	return def
}

// Paging: list answers hold at most limit items (default 20, at most 100)
// and say where to go on.
const (
	defLimit = 20
	maxLimit = 100
)

var pageParams = []param{
	{Name: "limit", Type: "integer", About: "How many items at most (default 20, at most 100)."},
	{Name: "cursor", Type: "string", About: "next_cursor from the previous answer, for the next page."},
}

// page cuts items to the requested page and returns the fields that describe it.
func page[T any](a args, items []T) ([]T, []F, error) {
	limit := defLimit
	if n, ok := a["limit"].(int); ok {
		if n < 1 || n > maxLimit {
			return nil, nil, badArg("limit must be 1–%d", maxLimit)
		}
		limit = n
	}
	start := 0
	if c := a.str("cursor"); c != "" {
		n, err := strconv.Atoi(c)
		if err != nil || n < 0 || n > len(items) {
			return nil, nil, badArg("cursor %q isn't one this server gave", c)
		}
		start = n
	}
	end := min(start+limit, len(items))
	fields := []F{{"total", len(items)}}
	if end < len(items) {
		fields = append(fields, F{"next_cursor", strconv.Itoa(end)})
	}
	return items[start:end], fields, nil
}

// getJSON reads a route into v.
func getJSON(ctx context.Context, r Reader, path string, v any) error {
	b, err := r.Get(ctx, path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	return nil
}

func q(path string, kv ...string) string {
	v := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			v.Set(kv[i], kv[i+1])
		}
	}
	if len(v) == 0 {
		return path
	}
	return path + "?" + v.Encode()
}

// --- devices: the list, and finding one by what people call it ---

type listDevice struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Reported  string   `json:"reported_name"`
	Kind      string   `json:"kind"`
	Hostname  string   `json:"hostname"`
	Vendor    string   `json:"vendor"`
	Model     string   `json:"model"`
	ModelName string   `json:"model_name"`
	Serial    string   `json:"serial"`
	MgmtIP    string   `json:"mgmt_ip"`
	MACs      []string `json:"macs"`
	GuestKind string   `json:"guest_kind"`
	ParentID  string   `json:"parent_id"`
	Status    string   `json:"status"`
	Present   bool     `json:"present"`
	Usage     *usage   `json:"usage"`
}

func (d listDevice) model() string {
	if d.ModelName != "" {
		return d.ModelName
	}
	return strings.TrimSpace(d.Vendor + " " + d.Model)
}

func (d listDevice) kind() string {
	if d.GuestKind != "" {
		return d.Kind + " (" + d.GuestKind + ")"
	}
	return d.Kind
}

func (d listDevice) status() string {
	if !d.Present {
		return "gone"
	}
	return d.Status
}

func devices(ctx context.Context, r Reader, query string) ([]listDevice, error) {
	var out struct {
		Devices []listDevice `json:"devices"`
	}
	err := getJSON(ctx, r, q("/api/devices", "q", query), &out)
	return out.Devices, err
}

func names(list []listDevice) map[string]string {
	m := make(map[string]string, len(list))
	for _, d := range list {
		m[d.ID] = d.Name
	}
	return m
}

// normMAC lowercases a MAC and writes it with colons; "" if it isn't one.
func normMAC(s string) string {
	h := strings.NewReplacer(":", "", "-", "", ".", "").Replace(strings.ToLower(strings.TrimSpace(s)))
	if len(h) != 12 {
		return ""
	}
	for _, c := range h {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return ""
		}
	}
	return h[0:2] + ":" + h[2:4] + ":" + h[4:6] + ":" + h[6:8] + ":" + h[8:10] + ":" + h[10:12]
}

// resolveDevice finds the one device someone means: its ID, name, hostname,
// management address or a MAC, else the only device whose name contains it.
func resolveDevice(ctx context.Context, r Reader, ref string) (listDevice, error) {
	list, err := devices(ctx, r, "")
	if err != nil {
		return listDevice{}, err
	}
	low, mac := strings.ToLower(ref), normMAC(ref)
	var exact, part []listDevice
	for _, d := range list {
		switch {
		case d.ID == ref || strings.EqualFold(d.Name, ref) || (d.Reported != "" && strings.EqualFold(d.Reported, ref)) || strings.EqualFold(d.Hostname, ref) || (d.MgmtIP != "" && d.MgmtIP == ref):
			exact = append(exact, d)
		case mac != "" && slices.ContainsFunc(d.MACs, func(m string) bool { return normMAC(m) == mac }):
			exact = append(exact, d)
		case strings.Contains(strings.ToLower(d.Name), low):
			part = append(part, d)
		}
	}
	if len(exact) == 1 {
		return exact[0], nil
	}
	if len(exact) == 0 && len(part) == 1 {
		return part[0], nil
	}
	cands := exact
	if len(cands) == 0 {
		cands = part
	}
	if len(cands) == 0 {
		return listDevice{}, badArg("no device is called %q: use search to find its name", ref)
	}
	var ns []string
	for _, d := range cands {
		ns = append(ns, d.Name)
	}
	sort.Strings(ns)
	if len(ns) > 15 {
		ns = append(ns[:15], fmt.Sprintf("… %d more", len(cands)-15))
	}
	return listDevice{}, badArg("%q matches %d devices: %s. Name one", ref, len(cands), strings.Join(ns, ", "))
}

// --- services ---

type service struct {
	ID         int64  `json:"id"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Name       string `json:"name"`
	Check      struct {
		Kind       string  `json:"kind"`
		Target     string  `json:"target"`
		Status     string  `json:"status"`
		Fails      int     `json:"fails"`
		Since      *string `json:"since"`
		LastTS     *string `json:"last_ts"`
		LastDetail string  `json:"last_detail"`
	} `json:"check"`
	Uptime map[string]*float64 `json:"uptime"`
}

func (v service) label() string {
	if v.DeviceName != "" {
		return v.DeviceName + " · " + v.Name
	}
	return v.Name
}

func services(ctx context.Context, r Reader) ([]service, bool, error) {
	var out struct {
		Services  []service `json:"services"`
		ChecksOff bool      `json:"checks_off"`
	}
	err := getJSON(ctx, r, "/api/services", &out)
	return out.Services, out.ChecksOff, err
}

// resolveService finds a service by its number, "device · name", or a name
// only one service has.
func resolveService(ctx context.Context, r Reader, ref string) (service, error) {
	list, _, err := services(ctx, r)
	if err != nil {
		return service{}, err
	}
	low := strings.ToLower(ref)
	var hits []service
	for _, v := range list {
		if strconv.FormatInt(v.ID, 10) == ref || strings.EqualFold(v.label(), ref) {
			return v, nil
		}
		if strings.Contains(strings.ToLower(v.label()), low) || strings.Contains(strings.ToLower(v.Check.Target), low) {
			hits = append(hits, v)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return service{}, badArg("no service matches %q: use search", ref)
	}
	var ns []string
	for _, v := range hits[:min(len(hits), 15)] {
		ns = append(ns, v.label())
	}
	return service{}, badArg("%q matches %d services: %s. Name one", ref, len(hits), strings.Join(ns, "; "))
}

func pct(p *float64) any {
	if p == nil {
		return nil
	}
	return strconv.FormatFloat(*p, 'f', 1, 64) + " %"
}
