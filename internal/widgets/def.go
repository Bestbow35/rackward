// Package widgets is the home page's app widgets (M32, decision 0065): the
// numbers an app shows on its card, read with read-only credentials. It is not
// a collector: it never writes inventory, and its values live in memory.
//
// Every widget is a Def. One engine (engine.go) reads every declarative Def:
// endpoints fetched over collector/httpx, fields picked by a JSON path or a
// small function. Widgets with their own sign-in or protocol implement
// Adapter. The knowledge in each Def (which endpoints, which fields mean what)
// is ported from gethomepage/homepage at HOMEPAGE_REF (docs/dependencies.md);
// each ported file names the Homepage file it comes from.
package widgets

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// Format says how a field's value is shown.
type Format string

// Formats.
const (
	FNumber   Format = "number"      // a count or a plain number
	FPercent  Format = "percent"     // 0–100
	FBytes    Format = "bytes"       // a size in bytes
	FBitRate  Format = "bitrate"     // bits per second
	FByteRate Format = "byterate"    // bytes per second (disk and WAN rates, M34)
	FTemp     Format = "temperature" // degrees Celsius (M34)
	FDuration Format = "duration"    // seconds
	FDate     Format = "date"        // RFC 3339 text or Unix seconds
	FText     Format = "text"        // short text
	FList     Format = "list"        // []Item
	FTable    Format = "table"       // Table: one row per title, one column per source
	// M35: a calendar's month grid and its agenda ([]Item with Date, never
	// capped by the list length / capped), an embedded page (Frame) and a
	// camera streamed through Rackward (the fit, "contain" or "cover").
	FMonth  Format = "month"
	FAgenda Format = "agenda"
	FFrame  Format = "frame"
	FStream Format = "stream"
	// Decision 0101: a clock (Clock), a note's text, what needs attention
	// (Attention: Home's answer carries the list) and the weather (Weather).
	FClock     Format = "clock"
	FNote      Format = "note"
	FAttention Format = "attention"
	FWeather   Format = "weather"
)

// Formats lists every format, in the order the UI offers them.
var Formats = []Format{FNumber, FPercent, FBytes, FBitRate, FByteRate, FTemp, FDuration, FDate, FText, FList, FTable}

// AuthKind is how a widget signs in.
type AuthKind string

// Auth kinds.
const (
	AuthNone    AuthKind = "none"
	AuthQuery   AuthKind = "query"   // the key in a query parameter (Auth.Name)
	AuthHeader  AuthKind = "header"  // the key in a header (Auth.Name)
	AuthBearer  AuthKind = "bearer"  // Authorization: Bearer <key>
	AuthBasic   AuthKind = "basic"   // username + password
	AuthSession AuthKind = "session" // a login that returns a session or token (an Adapter)
)

// Auth is how the engine signs a declarative widget's requests in.
type Auth struct {
	Kind AuthKind
	// Name is the query parameter or header that carries the key.
	Name string
	// Prefix goes before the key in the header ("PVEAPIToken="), Suffix after it.
	Prefix string
	Suffix string
	// Key names the input holding the key (default "key"). Join lists inputs
	// joined into it instead ("token_id", "=", "token_secret" for Proxmox).
	Key  string
	Join []string
	// Optional: no key set = no auth (an app that can run without one).
	Optional bool
}

// Input is one setting the widget's form asks for.
type Input struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // text | textarea | password | select | bool | number | rows | zone | place
	Secret   bool     `json:"secret,omitempty"`
	Required bool     `json:"required,omitempty"`
	Options  []string `json:"options,omitempty"`
	Default  string   `json:"default,omitempty"`
	Help     string   `json:"help,omitempty"`
	// Columns: a "rows" input is a small table set in the UI (PromQL queries,
	// Home Assistant entities, M34), kept as a JSON list of objects.
	Columns []Column `json:"columns,omitempty"`
	MaxRows int      `json:"max_rows,omitempty"`
}

// Column is one column of a "rows" input.
type Column struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Options []string `json:"options,omitempty"`
	Help    string   `json:"help,omitempty"`
}

// Rows reads a "rows" input's value: one map per row (nil when unset or not
// a list of objects).
func Rows(s string) []map[string]string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var raw []map[string]any
	if json.Unmarshal([]byte(s), &raw) != nil {
		return nil
	}
	out := make([]map[string]string, 0, len(raw))
	for _, r := range raw {
		m := map[string]string{}
		for k, v := range r {
			if t, ok := v.(string); ok {
				m[k] = strings.TrimSpace(t)
			}
		}
		out = append(out, m)
	}
	return out
}

// Endpoint is one read.
type Endpoint struct {
	Name string
	// Path is appended to the widget's URL; {name} is replaced by that input's
	// value (path-escaped). A full URL (https://…) is used as it is (an
	// internet widget's fixed service).
	Path string
	// Method is GET unless set. Anything else must be in the Def's AllowWrite
	// or AllowRPC, or httpx refuses it before it leaves the process.
	Method string
	Body   string // a JSON-RPC body; {name} is replaced (JSON-escaped)
	Header map[string]string
	// Text: the answer is plain text, kept as a string.
	Text bool
	// Needs names an optional input this read can't do without: it is skipped
	// while that is empty, and its fields say what to set.
	Needs string
}

// Docs are an app's decoded answers by endpoint name (or an adapter's own
// names). Values are what encoding/json decodes into an any.
type Docs map[string]any

// Item is one entry of a list field (a queue, now playing, a feed, a
// calendar's events).
type Item struct {
	Title    string   `json:"title"`
	Sub      string   `json:"sub,omitempty"`
	Progress *float64 `json:"progress,omitempty"` // 0–100
	// Date: when (RFC 3339; a day without a time is "2006-01-02").
	Date string `json:"date,omitempty"`
	// Link: an http(s) address the row opens (checked by safeLink).
	Link string `json:"link,omitempty"`
	// Tone: a calendar event's kind (tv, movie, music, book, event), for its colour.
	Tone string `json:"tone,omitempty"`
	// Done: a calendar event that has happened (the *arr app has the file).
	Done bool `json:"done,omitempty"`
	// Label: the device a row came from, set when a widget reads the same
	// answer from several devices (customapi's sources); shown as a chip.
	Label string `json:"label,omitempty"`
}

// Table is the value of a table field: one row per title, one column per
// source (customapi's devices). A source that misses a title shows "–".
type Table struct {
	Cols []string   `json:"cols"`
	Rows []TableRow `json:"rows"`
}

type TableRow struct {
	Title string   `json:"title"`
	Cells []string `json:"cells"`
}

// Frame is an iframe widget's value: the page and how it's shown.
type Frame struct {
	Src    string `json:"src"`
	Height int    `json:"height"` // CSS pixels
	Scroll bool   `json:"scroll"`
}

// Field is one value a widget can show.
type Field struct {
	Key    string
	Label  string
	Format Format
	// Default: shown when the user hasn't chosen fields (Homepage's defaults).
	Default bool
	// From names the endpoints (or adapter docs, or "store.*" docs) it needs.
	From []string
	// Path picks it from the first of From with a JSON path (path.go).
	Path string
	// Value computes it from the docs instead (sums, filters, ratios).
	Value func(d Docs, c *Conf) (any, error)
	// StoreFrom / StoreValue: how it's read from what Rackward holds when the
	// widget borrows a source that allows it (Conf.UseStore): no call.
	StoreFrom  []string
	StoreValue func(d Docs, c *Conf) (any, error)
	// StoreOnly: there is no call for it; it needs a borrowed source.
	StoreOnly bool
	// Optional: shown only once a read gives it a value (a query row that may
	// not be set: no empty block while loading).
	Optional bool
}

// from is what the field reads under c.
func (f *Field) from(c *Conf) []string {
	if c != nil && c.UseStore && f.StoreValue != nil {
		return f.StoreFrom
	}
	return f.From
}

// value is how the field is worked out under c.
func (f *Field) value(c *Conf) func(Docs, *Conf) (any, error) {
	if c != nil && c.UseStore && f.StoreValue != nil {
		return f.StoreValue
	}
	return f.Value
}

// Guide is what the setup form says (decision 0065, TestEveryWidgetHasAGuide).
type Guide struct {
	Needs    string   // what you need
	Steps    []string // where to make a read-only key
	ReadOnly string   // how to tell it's read-only
	Failures []string // common failures
}

// Borrow says how a source's or media app's settings fill this widget's inputs.
type Borrow struct {
	From string // "source" | "media"
	Kind string // the source or media app kind
	// Inputs maps a widget input to the source field it comes from.
	Inputs map[string]string
	// Store: with this source, the "store.*" docs come from what Rackward
	// already holds (no call for them).
	Store bool
}

// Adapter reads a widget with its own sign-in or protocol: it fetches the
// docs the fields need (need lists their names) through c.
type Adapter interface {
	Fetch(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error)
}

// AdapterFunc is a function as an Adapter.
type AdapterFunc func(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error)

// Fetch implements Adapter.
func (f AdapterFunc) Fetch(ctx context.Context, c *Client, conf *Conf, need []string) (Docs, error) {
	return f(ctx, c, conf, need)
}

// Def is one widget.
type Def struct {
	Slug     string   // Homepage's widget type
	Name     string   // shown in the UI
	Apps     []string // home app slugs (internal/home/apps.go) it belongs to
	Upstream string   // the Homepage file it is ported from
	Auth     Auth
	Inputs   []Input
	// URLHelp overrides the address field's hint.
	URLHelp string
	// NoURL: the widget has no address of its own (an internet service with a
	// fixed endpoint: every Endpoint.Path is a full URL).
	NoURL     bool
	Endpoints []Endpoint
	Fields    []Field
	// Lists: the default length of list fields (0 = 5).
	ListLen int
	// AllowWrite: "METHOD /path" pairs besides GET (a login; "*" matches
	// within a path segment). AllowRPC: "METHOD /path name" JSON-RPC, GraphQL
	// ("query") or command reads (httpx.Options.AllowRPC). AllowBody:
	// "METHOD /path body", a fixed read request on a path that also writes.
	AllowWrite []string
	AllowRPC   []string
	AllowBody  []string
	// AllowForm: "METHOD /path?query field…", a read named in the query that
	// takes a form of only those fields (httpx.Options.AllowForm; UrBackup).
	AllowForm []string
	Adapter   Adapter
	// Internet: the endpoint is a fixed public service (decision 0065).
	// Calls names the hosts it calls (Settings → Home lists them, M34).
	Internet bool
	Calls    []string
	// Scheme: the address is scheme://host:port instead of http(s) (apcups:
	// "tcp", apcupsd's own protocol, M34). "tcp|udp": either (the first is
	// the usual one; game servers, M35).
	Scheme string
	// Local: the widget makes no request (iframe: the browser loads the page;
	// resources: Rackward's own host).
	Local bool
	// Info: the widget can sit in Home's info strip (M36), as well as on a card.
	Info bool
	// Own: it is Rackward's own, not one of Homepage's (decision 0101).
	Own bool
	// MinInterval: read no more often than this, in seconds (a feed, M35).
	MinInterval int
	Borrow      []Borrow
	// CustomFields: the user may add fields (customapi: all of them).
	Custom bool
	Guide  Guide
	// Version reads which version the app runs, for one that says it only after
	// a login (decision 0147): a GET with the widget's own sign-in.
	Version func(ctx context.Context, c *Client, conf *Conf) (string, error)
	// Accept sets the Accept header of every request (default application/json).
	Accept string
}

// Conf is one widget's settings with its secrets opened, for one read.
type Conf struct {
	URL        string
	Insecure   bool
	CertSHA256 string            // a borrowed source's remembered certificate (decision 0204)
	Inputs     map[string]string // settings and opened secrets
	// Source / Media: the borrowed source or media app's name ("" = none).
	Source string
	Media  string
	// Store answers "store.*" docs (nil = no store reads). UseStore: the
	// borrowed source is one whose values Rackward holds (Borrow.Store).
	Store    StoreView
	UseStore bool
	// ListLen caps list fields (0 = the Def's default).
	ListLen int
	// Custom fields to read as well.
	Custom []Custom
	// Arrs lists the Sonarr, Radarr, Lidarr and Readarr apps Rackward can
	// read (media apps and those apps' Home widgets), keys opened, for one
	// read (the calendar, M35). Nil = none.
	Arrs func(ctx context.Context) ([]Lent, error)
}

// In returns an input's value.
func (c *Conf) In(name string) string {
	if c == nil {
		return ""
	}
	return c.Inputs[name]
}

// Custom is a field the user added: a JSON path into an endpoint the Def
// already reads.
type Custom struct {
	Key      string `json:"key"`
	Endpoint string `json:"endpoint"`
	Path     string `json:"path"`
	Label    string `json:"label"`
	Format   Format `json:"format"`
}

// decorate is how a declarative Def signs requests in (nil = none).
func (d *Def) decorate(c *Conf) func(*http.Request) {
	a := d.Auth
	key := c.In(defaultStr(a.Key, "key"))
	if len(a.Join) > 0 {
		key = ""
		for _, part := range a.Join {
			if v, ok := c.Inputs[part]; ok {
				key += v
			} else {
				key += part
			}
		}
	}
	accept := defaultStr(d.Accept, "application/json")
	switch a.Kind {
	case AuthHeader:
		if key == "" {
			break
		}
		return func(r *http.Request) { r.Header.Set("Accept", accept); r.Header.Set(a.Name, a.Prefix+key+a.Suffix) }
	case AuthBearer:
		if key == "" {
			break
		}
		return func(r *http.Request) { r.Header.Set("Accept", accept); r.Header.Set("Authorization", "Bearer "+key) }
	case AuthBasic:
		u, p := c.In("username"), c.In("password")
		if u == "" && p == "" {
			break
		}
		return func(r *http.Request) { r.Header.Set("Accept", accept); r.SetBasicAuth(u, p) }
	case AuthQuery:
		if key == "" {
			break
		}
		return func(r *http.Request) {
			r.Header.Set("Accept", accept)
			q := r.URL.Query()
			q.Set(a.Name, key)
			r.URL.RawQuery = q.Encode()
		}
	}
	return func(r *http.Request) { r.Header.Set("Accept", accept) }
}

func defaultStr(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// field finds a field by key.
func (d *Def) field(key string) *Field {
	for i := range d.Fields {
		if d.Fields[i].Key == key {
			return &d.Fields[i]
		}
	}
	return nil
}

// endpoint finds an endpoint by name.
func (d *Def) endpoint(name string) *Endpoint {
	for i := range d.Endpoints {
		if d.Endpoints[i].Name == name {
			return &d.Endpoints[i]
		}
	}
	return nil
}

// DefaultFields are the fields shown when the user hasn't chosen any.
func (d *Def) DefaultFields() []string {
	var out []string
	for _, f := range d.Fields {
		if f.Default {
			out = append(out, f.Key)
		}
	}
	return out
}

// DefaultListLen is how many rows a list field shows unless the widget's
// settings say (the UI sets it, up to MaxListLen).
func (d *Def) DefaultListLen() int {
	if d.ListLen > 0 {
		return d.ListLen
	}
	return 5
}

// MaxListLen caps a widget's list length setting.
const MaxListLen = 50

// Secrets lists the inputs that are secrets.
func (d *Def) Secrets() []string {
	var out []string
	for _, in := range d.Inputs {
		if in.Secret {
			out = append(out, in.Name)
		}
	}
	return out
}

// firstScheme is the usual scheme of a Def that takes a non-HTTP address.
func (d *Def) firstScheme() string {
	s, _, _ := strings.Cut(d.Scheme, "|")
	return s
}

// Credential needs, as Def.Credentials says them.
const (
	CredsRequired = "required" // a key, token or password, always
	CredsOptional = "optional" // only when the app's own login is on
	CredsNone     = "none"
)

// Credentials says whether the widget needs a key, token or password to read
// its app, and what: the secret inputs' labels, a username first when it asks
// for one. Shown when an app is recognised (decision 0078).
func (d *Def) Credentials() (string, []string) {
	var what []string
	required, secret := false, false
	for _, in := range d.Inputs {
		if in.Name == "username" && (d.Auth.Kind == AuthBasic || d.Auth.Kind == AuthSession) {
			what = append([]string{in.Label}, what...)
		}
		if in.Secret {
			secret = true
			what = append(what, in.Label)
			required = required || in.Required
		}
	}
	if d.Auth.Kind != "" && d.Auth.Kind != AuthNone && !d.Auth.Optional {
		required = true
	}
	switch {
	case required && len(what) > 0:
		return CredsRequired, what
	case secret || (d.Auth.Kind != "" && d.Auth.Kind != AuthNone):
		return CredsOptional, what
	}
	return CredsNone, nil
}
