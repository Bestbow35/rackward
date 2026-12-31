package widgets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Bestbow35/rackward/internal/collector/httpx"
)

// ReadTimeout bounds one widget read (decision 0065: 10 s per read).
const ReadTimeout = 10 * time.Second

// maxMonthItems caps a month view's events (a calendar with a busy feed).
const maxMonthItems = 300

// Value is one field's value after a read.
type Value struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Format Format `json:"format"`
	// Value: float64, string, bool, []Item, or nil (no value).
	Value  any    `json:"value"`
	Error  string `json:"error,omitempty"`
	Custom bool   `json:"custom,omitempty"`
	// Absent: the field has nothing to show with these settings (a query row
	// that isn't set): the card leaves it out.
	Absent bool `json:"absent,omitempty"`
	// Dynamic: Label and Format come from the settings (a PromQL row's own
	// label), not the Def.
	Dynamic bool `json:"dynamic,omitempty"`
}

// errAbsent: a field function has nothing to show (Value.Absent).
var errAbsent = errors.New("not set")

// Labeled is a field function's value that brings its own label and format
// (a query row set in the UI).
type Labeled struct {
	Label  string
	Format Format
	Value  any
}

// DocsFunc answers docs without the network (the demo's built-in fake).
type DocsFunc func(ctx context.Context, d *Def, c *Conf, need []string) (Docs, error)

// Client reads one widget. It is kept between reads (its cookies and its
// session stay), and rebuilt when the widget's settings change.
type Client struct {
	Def  *Def
	Conf *Conf
	HC   *http.Client
	// Session is the adapter's state between reads (a session ID, a token).
	Session map[string]string
	// Fake, when set, answers every remote doc instead of the app.
	Fake DocsFunc
	base string // the widget's URL without a trailing slash
	sign func(*http.Request)
	log  *slog.Logger
	tr   Transport
}

// Transport, when set, replaces the network for every client (tests, the
// demo). It still sits under httpx's read-only guard.
type Transport func(o httpx.Options) (*http.Client, error)

// NewClient builds a widget's client: httpx (timeout, TLS verify unless
// Insecure or with a source's remembered certificate, the Def's allow-lists) and the Def's sign-in.
func NewClient(d *Def, c *Conf, log *slog.Logger, tr Transport) (*Client, error) {
	if log == nil {
		log = slog.Default()
	}
	base := strings.TrimRight(strings.TrimSpace(c.URL), "/")
	if !d.NoURL {
		// customapi with devices alone: every address sits in a Devices
		// row, so the widget itself may have no base to check.
		if base == "" && len(Rows(c.In("sources"))) > 0 {
			// nothing to check
		} else if err := d.CheckURL(base); err != nil {
			return nil, fmt.Errorf("%w, got %q", err, c.URL)
		}
	}
	o := httpx.Options{Collector: "widget " + d.Slug, Insecure: c.Insecure, CertSHA256: c.CertSHA256, Timeout: ReadTimeout, Log: log,
		AllowWrite: d.AllowWrite, AllowRPC: d.AllowRPC, AllowBody: d.AllowBody, AllowForm: d.AllowForm, Cookies: true}
	newHC := httpx.New
	if tr != nil {
		newHC = tr
	}
	hc, err := newHC(o)
	if err != nil {
		return nil, err
	}
	return &Client{Def: d, Conf: c, HC: hc, Session: map[string]string{}, base: base, sign: d.decorate(c), log: log, tr: tr},
		nil
}

// CheckURL says whether an address suits the Def: http(s)://host[:port][/path],
// or the Def's own scheme.
func (d *Def) CheckURL(s string) error {
	u, err := url.Parse(strings.TrimSpace(s))
	if d.Scheme != "" {
		schemes := strings.Split(d.Scheme, "|")
		if err != nil || !slices.Contains(schemes, u.Scheme) || u.Host == "" {
			return fmt.Errorf("the address must be %s://host[:port]", strings.Join(schemes, " or "))
		}
		return nil
	}
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("the address must be http(s)://host[:port][/path]")
	}
	return nil
}

// Close drops the client's idle connections.
func (c *Client) Close() { c.HC.CloseIdleConnections() }

// errDoc stands in for a device's answer when the device didn't answer:
// a field reading it shows the failure instead of a stale value.
type errDoc string

// URL makes an endpoint path absolute: {name} becomes that input's value.
func (c *Client) URL(path string) string {
	path = c.fill(path, url.PathEscape)
	if strings.HasPrefix(path, "https://") || strings.HasPrefix(path, "http://") {
		return path
	}
	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return c.base + path
}

func (c *Client) fill(s string, esc func(string) string) string {
	if !strings.Contains(s, "{") {
		return s
	}
	for k, v := range c.Conf.Inputs {
		s = strings.ReplaceAll(s, "{"+k+"}", esc(v))
	}
	return s
}

// Do sends a request (signed like the Def says unless raw) and returns the
// body of a 2xx answer.
func (c *Client) Do(ctx context.Context, method, path string, body []byte, hdr map[string]string, raw bool) ([]byte, http.Header, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.URL(path), rd)
	if err != nil {
		return nil, nil, err
	}
	if !raw && c.sign != nil {
		c.sign(req)
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", defaultStr(c.Def.Accept, "application/json"))
	}
	return httpx.Do(c.HC, req)
}

// GetJSON fetches path with GET and decodes the answer.
func (c *Client) GetJSON(ctx context.Context, path string, hdr map[string]string) (any, error) {
	b, _, err := c.Do(ctx, http.MethodGet, path, nil, hdr, false)
	if err != nil {
		return nil, err
	}
	return decode(b, path)
}

// PostJSON posts a JSON body (a login or an allow-listed RPC read) and decodes the answer.
func (c *Client) PostJSON(ctx context.Context, path string, body any, hdr map[string]string) (any, http.Header, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, nil, err
	}
	out, h, err := c.Do(ctx, http.MethodPost, path, b, hdr, true)
	if err != nil {
		return nil, h, err
	}
	v, err := decode(out, path)
	return v, h, err
}

func decode(b []byte, path string) (any, error) {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		if i := strings.IndexByte(path, '?'); i >= 0 {
			path = path[:i]
		}
		return nil, fmt.Errorf("%s: not a JSON answer (is this the right address and app?)", path)
	}
	return v, nil
}

// endpoint reads one declarative endpoint.
func (c *Client) endpoint(ctx context.Context, e *Endpoint) (any, error) {
	m := defaultStr(e.Method, http.MethodGet)
	var body []byte
	if e.Body != "" {
		body = []byte(c.fill(e.Body, jsonEsc))
	}
	b, _, err := c.Do(ctx, m, e.Path, body, e.Header, false)
	if err != nil {
		return nil, err
	}
	if e.Text {
		return strings.TrimSpace(string(b)), nil
	}
	return decode(b, e.Path)
}

func jsonEsc(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

// Need lists the docs the given fields (nil = all) and custom fields read under c.
func (d *Def) Need(c *Conf, keys []string, custom []Custom) []string {
	set := map[string]bool{}
	for i := range d.Fields {
		f := &d.Fields[i]
		if keys != nil && !slices.Contains(keys, f.Key) {
			continue
		}
		if f.StoreOnly && (c == nil || !c.UseStore) {
			continue
		}
		for _, n := range f.from(c) {
			set[n] = true
		}
	}
	for _, cf := range custom {
		set[cf.Endpoint] = true
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Read reads the given fields (nil = every field the Def knows) and the
// custom ones. An error means nothing could be read; a field that couldn't be
// worked out carries its own error.
func (c *Client) Read(ctx context.Context, keys []string, custom []Custom) ([]Value, error) {
	d := c.Def
	need := d.Need(c.Conf, keys, custom)
	var remote, local []string
	for _, n := range need {
		if strings.HasPrefix(n, "store.") {
			local = append(local, n)
		} else {
			remote = append(remote, n)
		}
	}
	docs := Docs{}
	if len(local) > 0 {
		if c.Conf.Store == nil {
			return nil, errors.New("these fields come from what Rackward holds: use a source")
		}
		got, err := storeDocs(ctx, c.Conf, local)
		if err != nil {
			return nil, err
		}
		for k, v := range got {
			docs[k] = v
		}
	}
	if len(remote) > 0 {
		got, err := c.fetch(ctx, remote)
		if err != nil {
			return nil, err
		}
		for k, v := range got {
			docs[k] = v
		}
	}
	return evaluate(d, c.Conf, docs, keys, custom), nil
}

func (c *Client) fetch(ctx context.Context, need []string) (Docs, error) {
	if c.Fake != nil {
		return c.Fake(ctx, c.Def, c.Conf, need)
	}
	if c.Def.Adapter != nil {
		return c.Def.Adapter.Fetch(ctx, c, c.Conf, need)
	}
	docs := Docs{}
	for _, n := range need {
		e := c.Def.endpoint(n)
		if e == nil {
			return nil, fmt.Errorf("widget %s: no endpoint %q", c.Def.Slug, n)
		}
		if e.Needs != "" && c.Conf.In(e.Needs) == "" {
			continue
		}
		v, err := c.endpoint(ctx, e)
		if err != nil {
			return nil, err
		}
		docs[n] = v
	}
	return docs, nil
}

// refusal is the permission missing for one of these docs ("" = none).
func refusal(docs Docs, names []string) string {
	for _, n := range names {
		if r, ok := docs[n].(refused); ok {
			return r.needs
		}
	}
	return ""
}

// evaluate works out every asked field from the docs.
func evaluate(d *Def, c *Conf, docs Docs, keys []string, custom []Custom) []Value {
	var out []Value
	for i := range d.Fields {
		f := &d.Fields[i]
		if keys != nil && !slices.Contains(keys, f.Key) {
			continue
		}
		v := Value{Key: f.Key, Label: f.Label, Format: f.Format}
		var val any
		var err error
		fn := f.value(c)
		switch {
		case f.StoreOnly && !c.UseStore:
			err = errors.New("comes from what Rackward holds: borrow the source")
		case refusal(docs, f.from(c)) != "":
			err = errors.New("the key needs the permission " + refusal(docs, f.from(c)))
		case fn != nil:
			val, err = fn(docs, c)
		case f.Path != "" && len(f.From) > 0:
			x, ok := Lookup(docs[f.From[0]], f.Path)
			if !ok {
				err = fmt.Errorf("no %q in the answer", f.Path)
			}
			val = x
		default:
			err = errors.New("nothing to read")
		}
		if lv, ok := val.(Labeled); ok && err == nil {
			v.Dynamic = true
			v.Label, v.Format = defaultStr(lv.Label, f.Label), Format(defaultStr(string(lv.Format), string(f.Format)))
			val = lv.Value
		}
		switch {
		case errors.Is(err, errAbsent):
			v.Absent = true
		case err != nil:
			v.Error = err.Error()
		default:
			v.Value = normalise(val, v.Format, c, d)
		}
		out = append(out, v)
	}
	for _, cf := range custom {
		// Devices: when the widget also read named sources (answer@name),
		// a field reads them all. A list field merges them into one table
		// whose rows carry their device's chip; anything else gets one
		// value per device. The widget's own answer joins them only when
		// it has one.
		var srcs []string
		for k := range docs {
			if dev, ok := strings.CutPrefix(k, cf.Endpoint+"@"); ok {
				srcs = append(srcs, dev)
			}
		}
		sort.Strings(srcs)
		if ord, ok := docs["@devices"].([]string); ok {
			// The adapter kept the order set under Devices: columns and
			// rows follow it, not the alphabet.
			rank := func(s string) int {
				if i := slices.Index(ord, s); i >= 0 {
					return i
				}
				return len(ord)
			}
			sort.SliceStable(srcs, func(i, j int) bool { return rank(srcs[i]) < rank(srcs[j]) })
		}
		if _, have := docs[cf.Endpoint]; have {
			srcs = append([]string{""}, srcs...)
		} else if len(srcs) == 0 {
			srcs = []string{""} // nothing answered: one value carries the failure
		}
		n := c.ListLen
		if n <= 0 {
			n = d.DefaultListLen()
		}
		var rows []Item // the merged table of a list field, when devices answer it
		if cf.Format == FTable {
			// A table answers every device in its own column, one row per
			// title; a device that misses one shows "–", one that doesn't
			// answer shows "–" everywhere but keeps its column.
			if err := CheckCustomPath(cf.Path); err != nil {
				out = append(out, Value{Key: cf.Key, Label: cf.Label, Format: FTable, Custom: true, Error: err.Error()})
				continue
			}
			cols := make([]string, 0, len(srcs))
			cells := map[string]map[string]string{}
			var order []string
			for _, dev := range srcs {
				name := dev
				if name == "" {
					name = "this" // the widget's own answer
				}
				cols = append(cols, name)
				doc := docs[cf.Endpoint]
				if dev != "" {
					doc = docs[cf.Endpoint+"@"+dev]
				}
				if _, failed := doc.(errDoc); failed {
					continue // the device keeps its column, filled with "–"
				}
				x, ok := Lookup(doc, cf.Path)
				if !ok {
					continue
				}
				for _, it := range items(x) {
					if cells[it.Title] == nil {
						order = append(order, it.Title)
						cells[it.Title] = map[string]string{}
					}
					cells[it.Title][name] = it.Sub
				}
			}
			if n > 0 && len(order) > n {
				order = order[:n]
			}
			tb := Table{Cols: cols}
			for _, title := range order {
				r := TableRow{Title: title, Cells: make([]string, len(cols))}
				for i, col := range cols {
					if s, has := cells[title][col]; has && s != "" {
						r.Cells[i] = s
					} else {
						r.Cells[i] = "–"
					}
				}
				tb.Rows = append(tb.Rows, r)
			}
			v := Value{Key: cf.Key, Label: cf.Label, Format: FTable, Custom: true, Value: tb}
			if len(tb.Rows) == 0 {
				v.Value = nil
				why, allDead := "", true
				for _, dev := range srcs {
					doc := docs[cf.Endpoint]
					if dev != "" {
						doc = docs[cf.Endpoint+"@"+dev]
					}
					if e, bad := doc.(errDoc); bad {
						who := dev
						if who == "" {
							who = "this"
						}
						why += who + ": " + string(e) + "; "
					} else {
						allDead = false
					}
				}
				if allDead && why != "" {
					v.Error = strings.TrimSuffix(why, "; ")
				} else {
					v.Error = fmt.Sprintf("no %q in any answer", cf.Path)
				}
			}
			out = append(out, v)
			continue
		}
		for _, dev := range srcs {
			v := Value{Key: cf.Key, Label: cf.Label, Format: cf.Format, Custom: true}
			doc := docs[cf.Endpoint]
			if dev != "" {
				v.Key, v.Label = cf.Key+"@"+dev, cf.Label+" · "+dev
				doc = docs[cf.Endpoint+"@"+dev]
			}
			if e, bad := doc.(errDoc); bad {
				v.Error = string(e)
				out = append(out, v)
				continue
			}
			x, ok := Lookup(doc, cf.Path)
			switch {
			case CheckCustomPath(cf.Path) != nil:
				v.Error = CheckCustomPath(cf.Path).Error()
			case !ok:
				if dev == "" {
					v.Error = fmt.Sprintf("no %q in the answer", cf.Path)
				} else {
					v.Error = fmt.Sprintf("no %q in %s's answer", cf.Path, dev)
				}
			case cf.Format == FList && len(srcs) > 1:
				if _, list := x.([]any); !list {
					v.Error = notAList(dev, cf.Path)
					out = append(out, v)
					continue
				}
				its := items(x)
				if len(its) > n {
					its = its[:n] // the cap keeps its meaning: rows per device
				}
				for i := range its {
					its[i].Label = dev
				}
				rows = append(rows, its...)
				continue
			case cf.Format == FList:
				if _, list := x.([]any); !list {
					v.Error = notAList(dev, cf.Path)
					break
				}
				v.Value = normalise(items(x), FList, c, d)
			default:
				s, err := scalar(x)
				if err != nil {
					v.Error = err.Error()
				} else {
					v.Value = normalise(s, cf.Format, c, d)
				}
			}
			out = append(out, v)
		}
		if rows != nil {
			out = append(out, Value{Key: cf.Key, Label: cf.Label, Format: FList, Custom: true, Value: rows})
		}
	}
	return out
}

// notAList words the complaint about a list field whose path leads to
// something else: showing "none" would hide the mistake.
func notAList(dev, path string) string {
	if dev == "" {
		return fmt.Sprintf("%q is not a list in the answer", path)
	}
	return fmt.Sprintf("%q is not a list in %s's answer", path, dev)
}

// items turns a JSON array into list rows for a list-shaped custom field:
// each element's "title" and "sub" become the row's label and value.
func items(x any) []Item {
	xs, ok := x.([]any)
	if !ok {
		return nil
	}
	out := make([]Item, 0, len(xs))
	for _, e := range xs {
		m, ok := e.(map[string]any)
		if !ok {
			continue
		}
		it := Item{}
		it.Title = subText(m["title"])
		it.Sub = subText(m["sub"])
		if it.Title == "" {
			continue
		}
		out = append(out, it)
	}
	return out
}

// subText reads one of an item's texts: text stays as it is, a number
// becomes its shortest written form (a JSON answer answers 44, not "44"),
// so a value written as a number is no longer dropped.
func subText(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(s)
	}
	return ""
}

// normalise makes a value what its format expects: numbers as float64,
// lists capped.
func normalise(v any, f Format, c *Conf, d *Def) any {
	switch f {
	case FMonth:
		items, ok := v.([]Item)
		if !ok {
			return []Item{}
		}
		if len(items) > maxMonthItems {
			items = items[:maxMonthItems]
		}
		return items
	case FFrame:
		if fr, ok := v.(Frame); ok {
			return fr
		}
		return nil
	case FAttention:
		if a, ok := v.(Attention); ok {
			return a
		}
		return nil
	case FClock:
		if cl, ok := v.(Clock); ok {
			return cl
		}
		return nil
	case FWeather:
		if w, ok := v.(Weather); ok {
			return w
		}
		return nil
	case FList, FAgenda:
		items, ok := v.([]Item)
		if !ok {
			return []Item{}
		}
		n := c.ListLen
		if n <= 0 {
			n = d.DefaultListLen()
		}
		if len(items) > n {
			items = items[:n]
		}
		return items
	case FText:
		switch x := v.(type) {
		case string:
			if len(x) > maxText {
				return x[:maxText]
			}
			return x
		case nil:
			return nil
		case float64, bool:
			return fmt.Sprint(x)
		}
		return nil
	case FDate:
		if s, ok := v.(string); ok {
			return s
		}
	}
	switch x := v.(type) {
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case float64, string, bool, nil:
		return x
	}
	return nil
}

// basicHeader is the Authorization header for the widget's username and password.
func (c *Client) basicHeader(conf *Conf) string {
	r, _ := http.NewRequest(http.MethodGet, "/", nil) //nolint:noctx // never sent: only builds the header
	r.SetBasicAuth(conf.In("username"), conf.In("password"))
	return r.Header.Get("Authorization")
}
