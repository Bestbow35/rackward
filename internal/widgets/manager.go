package widgets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/secret"
	"github.com/Bestbow35/rackward/internal/store"
)

// Store is what the manager needs from the database.
type Store interface {
	HomeWidgets(ctx context.Context) ([]store.HomeWidget, error)
	HomeWidget(ctx context.Context, id int64) (store.HomeWidget, error)
	AddHomeWidget(ctx context.Context, w store.HomeWidget, seal func(int64, map[string]string) (map[string]string, error)) (int64, error)
	UpdateHomeWidget(ctx context.Context, w store.HomeWidget) error
	DeleteHomeWidget(ctx context.Context, id int64) error
	MoveHomeWidget(ctx context.Context, id int64, pos int) error
}

// Lent is a source's or media app's address and settings, secrets opened,
// for one read. Never stored by the widget (decision 0065: no copy).
type Lent struct {
	Name       string // the source's, media app's or widget's name (M35: the calendar names them)
	Kind       string
	URL        string
	Insecure   bool
	CertSHA256 string // the only certificate accepted (decision 0204); "" = as Insecure says
	Fields     map[string]string
}

// Lender lends a source's (from = "source") or media app's ("media")
// settings by name.
type Lender interface {
	Lend(ctx context.Context, from, name string) (Lent, error)
}

// Lendable is one source or media app a widget could borrow.
type Lendable struct {
	From string `json:"from"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	URL  string `json:"url,omitempty"`
}

// FieldChoice is one chosen field and its own settings (owner, 2026-12-08).
type FieldChoice struct {
	Key       string     `json:"key"`
	Label     string     `json:"label,omitempty"`
	Highlight *Highlight `json:"highlight,omitempty"`
	HideZero  bool       `json:"hide_zero,omitempty"`
}

// BorrowRef names what a widget borrows.
type BorrowRef struct {
	From string `json:"from"` // source | media
	Name string `json:"name"`
}

// Config is a widget as the UI sees and sends it: never a secret's value.
type Config struct {
	ID       int64             `json:"id"`
	Tile     string            `json:"tile"`
	Slug     string            `json:"slug"`
	URL      string            `json:"url"`
	Insecure bool              `json:"insecure"`
	Settings map[string]string `json:"settings"`
	// SecretsSet says which secrets have a value (out). Secrets (in): nil
	// value = keep the stored one, "" = clear it, anything else = replace it.
	SecretsSet  map[string]bool    `json:"secrets_set,omitempty"`
	Secrets     map[string]*string `json:"secrets,omitempty"`
	SecretError string             `json:"secret_error,omitempty"`
	Fields      []FieldChoice      `json:"fields"`
	Custom      []Custom           `json:"custom"`
	Interval    int                `json:"interval"`
	ListLen     int                `json:"list_len"`
	Borrow      *BorrowRef         `json:"borrow,omitempty"`
	Position    int                `json:"position"`
}

// Errors for the API.
var (
	ErrNoBox     = errors.New("no secret key: widgets with a key can't be stored")
	ErrUnknown   = errors.New("unknown widget")
	ErrInternet  = errors.New("this widget calls an internet service, and widgets that call internet services are off (Settings → Home)")
	ErrNotLender = errors.New("no sources to borrow from")
)

// ErrInvalid lists what's wrong with a widget's settings.
type ErrInvalid struct{ Problems []string }

func (e *ErrInvalid) Error() string { return strings.Join(e.Problems, "; ") }

// DefaultInterval is how often a widget is read (decision 0065).
const DefaultInterval = 60

// Manager stores, checks and reads widgets.
type Manager struct {
	Store  Store
	Box    *secret.Box
	Lender Lender
	State  StoreView
	Log    *slog.Logger
	// Transport replaces the network (tests); Fake answers every remote doc
	// (the demo: no network at all).
	Transport Transport
	Fake      DocsFunc
	// TransportFor, when set, gives each widget kind its own network (the
	// demo answers each kind in process).
	TransportFor func(slug string) Transport
	// Internet: *Settings → Home → Widgets that call internet services* (M34);
	// nil = off. While it's off, an internet widget can't be added or read
	// unless it borrows a source that already calls that service.
	Internet func(ctx context.Context) bool
	// Changed: a widget was added, edited or removed (the loop reads it now).
	Changed func()
	// Lendables lists what could be borrowed (the calendar reads every *arr
	// media app, M35); nil = only the widgets' own.
	Lendables func(ctx context.Context) ([]Lendable, error)

	mu      sync.Mutex
	clients map[int64]cachedClient
	frames  *[]string // iframe origins (FrameOrigins), nil = not worked out yet
	streams int       // camera streams open (Stream)
}

type cachedClient struct {
	fp string
	c  *Client
}

func (m *Manager) log() *slog.Logger {
	if m.Log == nil {
		return slog.Default()
	}
	return m.Log
}

func sealCtx(id int64, input string) string {
	return "widget:" + strconv.FormatInt(id, 10) + ":" + input
}

// List returns every widget's settings (no secret values).
func (m *Manager) List(ctx context.Context) ([]Config, error) {
	ws, err := m.Store.HomeWidgets(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Config, 0, len(ws))
	for _, w := range ws {
		out = append(out, m.shown(w))
	}
	return out, nil
}

// config turns a stored widget into what the UI sees.
func (m *Manager) config(w store.HomeWidget) Config {
	c := Config{ID: w.ID, Tile: w.TileKey, Slug: w.Slug, URL: w.URL, Insecure: w.Insecure, Settings: w.Settings,
		SecretsSet: map[string]bool{}, Interval: w.Interval, ListLen: w.ListLen, Position: w.Position}
	if c.Settings == nil {
		c.Settings = map[string]string{}
	}
	_ = json.Unmarshal(w.Fields, &c.Fields)
	_ = json.Unmarshal(w.Custom, &c.Custom)
	if c.Fields == nil {
		c.Fields = []FieldChoice{}
	}
	if c.Custom == nil {
		c.Custom = []Custom{}
	}
	if w.BorrowKind != "" {
		c.Borrow = &BorrowRef{From: w.BorrowKind, Name: w.BorrowName}
	}
	for k, sealed := range w.Secrets {
		c.SecretsSet[k] = sealed != ""
		if sealed != "" && c.SecretError == "" {
			if m.Box == nil {
				c.SecretError = ErrNoBox.Error()
			} else if _, err := m.Box.Open(sealed, sealCtx(w.ID, k)); err != nil {
				c.SecretError = "a stored secret can't be read (the secret key changed?): enter it again"
			}
		}
	}
	return c
}

// Config returns one widget's settings.
func (m *Manager) Config(ctx context.Context, id int64) (Config, error) {
	w, err := m.Store.HomeWidget(ctx, id)
	if err != nil {
		return Config{}, err
	}
	return m.shown(w), nil
}

// shown is a widget's settings for outside this package: an address stored
// with a password in it (before decision 0131) doesn't show it.
func (m *Manager) shown(w store.HomeWidget) Config {
	c := m.config(w)
	c.URL = config.HideLogin(c.URL)
	return c
}

// check validates a widget's settings against its Def; plain are the secrets
// it would have. It also fills defaults.
func (m *Manager) check(ctx context.Context, c *Config, plain map[string]string) (*Def, error) {
	d, ok := Get(c.Slug)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknown, c.Slug)
	}
	var probs []string
	if c.Interval == 0 {
		c.Interval = DefaultInterval
	}
	c.Interval = max(c.Interval, d.MinInterval) // a feed is read every 10 minutes at most (M35)
	if c.Interval < store.MinWidgetInterval {
		probs = append(probs, fmt.Sprintf("read every %d seconds at least", store.MinWidgetInterval))
	}
	if c.ListLen < 0 || c.ListLen > MaxListLen {
		probs = append(probs, "lists hold 1 to 50 entries")
	}
	if c.Settings == nil {
		c.Settings = map[string]string{}
	}
	var lent *Lent
	if c.Borrow != nil {
		if m.Lender == nil {
			return nil, ErrNotLender
		}
		l, err := m.Lender.Lend(ctx, c.Borrow.From, c.Borrow.Name)
		if err != nil {
			probs = append(probs, fmt.Sprintf("%s %q: %v", c.Borrow.From, c.Borrow.Name, err))
		} else if d.borrow(c.Borrow.From, l.Kind) == nil {
			probs = append(probs, fmt.Sprintf("%s can't use a %s %s", d.Name, l.Kind, c.Borrow.From))
		} else {
			lent = &l
		}
	} else if d.Internet && !m.internetOn(ctx) {
		return nil, ErrInternet
	}
	if c.Borrow != nil && d.Internet && c.Borrow.From != "source" {
		return nil, ErrInternet
	}
	// Inputs: known names only; required ones set (or borrowed).
	secretSet := map[string]bool{}
	for _, s := range d.Secrets() {
		secretSet[s] = true
	}
	for k, v := range c.Settings {
		in := d.input(k)
		switch {
		case in == nil:
			probs = append(probs, "unknown setting "+k)
		case in.Secret:
			probs = append(probs, k+" is a secret: send it in secrets")
		case in.Type == "rows":
			probs = append(probs, checkRows(in, v)...)
		case in.Type == "textarea" && len(v) > maxNote:
			probs = append(probs, fmt.Sprintf("%s: at most %d characters", in.Label, maxNote))
		case len(v) > 500 && in.Type != "textarea":
			probs = append(probs, k+" is too long")
		case in.Type == "select" && v != "" && !slices.Contains(in.Options, v):
			probs = append(probs, fmt.Sprintf("%s: one of %s", in.Label, strings.Join(in.Options, ", ")))
		}
	}
	for k := range plain {
		if !secretSet[k] {
			probs = append(probs, "unknown secret "+k)
		}
	}
	var b *Borrow
	if lent != nil {
		b = d.borrow(c.Borrow.From, lent.Kind)
	}
	for _, in := range d.Inputs {
		if !in.Required {
			continue
		}
		if b != nil && b.Inputs[in.Name] != "" {
			continue
		}
		have := c.Settings[in.Name] != "" || in.Default != ""
		if in.Secret {
			have = plain[in.Name] != ""
		}
		if !have {
			probs = append(probs, in.Label+" is required")
		}
	}
	if lent == nil && !d.NoURL {
		// customapi with devices alone is sound: every address sits in a
		// Devices row then, and the widget's own address can stay empty.
		if c.URL == "" && len(Rows(c.Settings["sources"])) > 0 {
			// nothing to check
		} else if err := d.CheckURL(c.URL); err != nil {
			probs = append(probs, err.Error())
		} else if config.HasLogin(c.URL) {
			probs = append(probs, "leave the username and password out of the address: they'd be stored unencrypted")
		}
	}
	if lent != nil || d.NoURL {
		c.URL = ""
	}
	// Devices: every row is an address the widget will send its secrets to,
	// so it gets the same checks as the widget's own address; names tell the
	// answers apart and must stay unique.
	if in := d.input("sources"); in != nil && in.Type == "rows" {
		names := map[string]bool{}
		for _, row := range Rows(c.Settings["sources"]) {
			nm, u := row["name"], row["url"]
			if nm == "" && u == "" {
				continue
			}
			if nm == "" {
				probs = append(probs, "a device needs a name")
			} else if names[nm] {
				probs = append(probs, "device "+nm+" twice")
			}
			names[nm] = true
			if u == "" {
				probs = append(probs, "device "+nm+" needs an address")
				continue
			}
			if config.HasLogin(u) {
				probs = append(probs, "device "+nm+": leave the username and password out of the address: they'd be stored unencrypted")
				continue
			}
			if err := d.CheckURL(u); err != nil {
				probs = append(probs, "device "+nm+": "+err.Error())
			}
		}
	}
	// Fields: known keys, each once; their own settings sound.
	customKeys := map[string]bool{}
	reads := d.docNames()
	for i := range c.Custom {
		cf := &c.Custom[i]
		cf.Label = strings.TrimSpace(cf.Label)
		if cf.Key == "" {
			cf.Key = "custom" + strconv.Itoa(i+1)
		}
		switch {
		case customKeys[cf.Key] || d.field(cf.Key) != nil:
			probs = append(probs, "field "+cf.Key+" twice")
		case !strings.HasPrefix(cf.Key, "custom"):
			probs = append(probs, "a custom field's key starts with custom")
		case cf.Label == "" || utf8.RuneCountInString(cf.Label) > 40:
			probs = append(probs, "a custom field needs a label of 1 to 40 characters")
		case !slices.Contains(Formats, cf.Format):
			probs = append(probs, fmt.Sprintf("custom field %q: pick a format (number, percent, bytes, bit rate, duration, date, text, list or table)", cf.Label))
		case !slices.Contains(reads, cf.Endpoint):
			probs = append(probs, fmt.Sprintf("custom field %q: %s doesn't read %q", cf.Label, d.Name, cf.Endpoint))
		default:
			if err := CheckCustomPath(cf.Path); err != nil {
				probs = append(probs, fmt.Sprintf("custom field %q: %v", cf.Label, err))
			}
		}
		customKeys[cf.Key] = true
	}
	if len(c.Custom) > 12 {
		probs = append(probs, "at most 12 custom fields")
	}
	if d.Custom && len(c.Custom) == 0 {
		probs = append(probs, "add at least one field of your own")
	}
	seen := map[string]bool{}
	for i := range c.Fields {
		f := &c.Fields[i]
		f.Label = strings.TrimSpace(f.Label)
		switch {
		case seen[f.Key]:
			probs = append(probs, "field "+f.Key+" twice")
		case d.field(f.Key) == nil && !customKeys[f.Key]:
			probs = append(probs, "unknown field "+f.Key)
		case utf8.RuneCountInString(f.Label) > 40:
			probs = append(probs, "a label is 40 characters at most")
		}
		if err := f.Highlight.Check(); err != nil {
			probs = append(probs, f.Key+": "+err.Error())
		}
		seen[f.Key] = true
	}
	if len(probs) > 0 {
		return d, &ErrInvalid{Problems: probs}
	}
	return d, nil
}

func (m *Manager) transport(d *Def) Transport {
	if m.TransportFor != nil {
		return m.TransportFor(d.Slug)
	}
	return m.Transport
}

// maxRowsLen caps a "rows" setting (its JSON).
const maxRowsLen = 8000

// checkRows checks a "rows" setting: a JSON list of objects, the input's
// columns only, each text short, a select column one of its options.
func checkRows(in *Input, v string) []string {
	if v == "" {
		return nil
	}
	if len(v) > maxRowsLen {
		return []string{in.Label + " is too long"}
	}
	var raw []map[string]any
	if err := json.Unmarshal([]byte(v), &raw); err != nil {
		return []string{in.Label + ": not a list of rows"}
	}
	max := in.MaxRows
	if max == 0 {
		max = 8
	}
	var probs []string
	if len(raw) > max {
		probs = append(probs, fmt.Sprintf("%s: at most %d rows", in.Label, max))
	}
	for i, r := range raw {
		for k, x := range r {
			var col *Column
			for j := range in.Columns {
				if in.Columns[j].Name == k {
					col = &in.Columns[j]
				}
			}
			t, isText := x.(string)
			switch {
			case col == nil:
				probs = append(probs, fmt.Sprintf("%s row %d: unknown column %q", in.Label, i+1, k))
			case !isText:
				probs = append(probs, fmt.Sprintf("%s row %d: %s is text", in.Label, i+1, col.Label))
			case len(t) > 1000:
				probs = append(probs, fmt.Sprintf("%s row %d: %s is too long", in.Label, i+1, col.Label))
			case len(col.Options) > 0 && t != "" && !slices.Contains(col.Options, t):
				probs = append(probs, fmt.Sprintf("%s row %d: %s is one of %s", in.Label, i+1, col.Label,
					strings.Join(col.Options, ", ")))
			}
		}
	}
	return probs
}

// HasInput says whether the Def takes a setting of that name.
func (d *Def) HasInput(name string) bool { return d.input(name) != nil }

// HasField reports whether the widget has a field with this key.
func (d *Def) HasField(key string) bool { return d.field(key) != nil }

func (d *Def) input(name string) *Input {
	for i := range d.Inputs {
		if d.Inputs[i].Name == name {
			return &d.Inputs[i]
		}
	}
	return nil
}

// docNames lists the docs a Def reads (what custom fields may point into).
func (d *Def) docNames() []string {
	var out []string
	for _, e := range d.Endpoints {
		out = append(out, e.Name)
	}
	for _, f := range d.Fields {
		for _, n := range f.From {
			if !slices.Contains(out, n) && !strings.HasPrefix(n, "store.") {
				out = append(out, n)
			}
		}
	}
	if d.Custom && !slices.Contains(out, "answer") {
		out = append(out, "answer")
	}
	return out
}

// DocNames lists the answers custom fields can point into.
func (d *Def) DocNames() []string { return d.docNames() }

// SecretsAgain says whether changed settings reach another server than the
// stored ones do, and which stored secrets then have to be entered again (by
// their labels): none is sent to an address it wasn't given for (decision
// 0131). A borrowed source or media app brings its own.
func SecretsAgain(cur, next Config) (moved bool, again []string) {
	d, ok := Get(next.Slug)
	if !ok || d.NoURL {
		return false, nil
	}
	if next.Borrow != nil {
		return cur.Borrow == nil || *cur.Borrow != *next.Borrow, nil
	}
	if cur.Borrow == nil && config.SameServer(cur.URL, next.URL) && devicesStay(cur.Settings["sources"], next.Settings["sources"]) {
		return false, nil
	}
	for _, in := range d.Inputs {
		if v, given := next.Secrets[in.Name]; cur.SecretsSet[in.Name] && (!given || v == nil) {
			again = append(again, in.Label)
		}
	}
	return true, again
}

// devicesStay says whether every device in the new settings answers at an
// address the old settings already had: a new or moved device must not get
// the stored key for free either (decision 0131 covers the Devices rows too).
// Dropping a device stays fine: its address just stops being read.
func devicesStay(cur, next string) bool {
	had := []string{}
	for _, row := range Rows(cur) {
		if u := strings.TrimSpace(row["url"]); u != "" {
			had = append(had, u)
		}
	}
	for _, row := range Rows(next) {
		u := strings.TrimSpace(row["url"])
		if u == "" {
			continue
		}
		known := false
		for _, h := range had {
			if config.SameServer(h, u) {
				known = true
				break
			}
		}
		if !known {
			return false
		}
	}
	return true
}

// newSecrets is plainSecrets for changed settings of a stored widget (cur;
// nil = a new one).
func (m *Manager) newSecrets(cur *store.HomeWidget, c Config) (map[string]string, error) {
	if cur == nil {
		return m.plainSecrets(nil, c.Secrets)
	}
	moved, again := SecretsAgain(m.config(*cur), c)
	if !moved {
		return m.plainSecrets(cur, c.Secrets)
	}
	if len(again) > 0 {
		var probs []string
		for _, label := range again {
			probs = append(probs, label+": enter it again: the address changed, and a stored secret isn't sent to another one")
		}
		return nil, &ErrInvalid{Problems: probs}
	}
	bare := *cur
	bare.Secrets = nil
	return m.plainSecrets(&bare, c.Secrets)
}

// plainSecrets merges a change into the stored secrets (opened).
func (m *Manager) plainSecrets(w *store.HomeWidget, in map[string]*string) (map[string]string, error) {
	out := map[string]string{}
	if w != nil {
		for k, sealed := range w.Secrets {
			if sealed == "" {
				continue
			}
			if in != nil {
				if v, ok := in[k]; ok && v != nil {
					continue // replaced below
				}
			}
			if m.Box == nil {
				return nil, ErrNoBox
			}
			plain, err := m.Box.Open(sealed, sealCtx(w.ID, k))
			if err != nil {
				return nil, fmt.Errorf("a stored secret can't be read (the secret key changed?): enter %s again", k)
			}
			out[k] = plain
		}
	}
	for k, v := range in {
		if v == nil {
			continue
		}
		if *v == "" {
			delete(out, k)
		} else {
			out[k] = *v
		}
	}
	return out, nil
}

func (m *Manager) seal(id int64, plain map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range plain {
		if v == "" {
			continue
		}
		if m.Box == nil {
			return nil, ErrNoBox
		}
		s, err := m.Box.Seal(v, sealCtx(id, k))
		if err != nil {
			return nil, err
		}
		out[k] = s
	}
	return out, nil
}

func toStore(c Config) store.HomeWidget {
	fields, _ := json.Marshal(c.Fields)
	custom, _ := json.Marshal(c.Custom)
	w := store.HomeWidget{ID: c.ID, TileKey: c.Tile, Slug: c.Slug, URL: strings.TrimSpace(c.URL), Insecure: c.Insecure,
		Settings: c.Settings, Fields: fields, Custom: custom, Interval: c.Interval, ListLen: c.ListLen}
	if c.Borrow != nil {
		w.BorrowKind, w.BorrowName = c.Borrow.From, c.Borrow.Name
	}
	return w
}

// Add stores a new widget and returns its ID.
func (m *Manager) Add(ctx context.Context, c Config) (int64, error) {
	plain, err := m.plainSecrets(nil, c.Secrets)
	if err != nil {
		return 0, err
	}
	if len(plain) > 0 && m.Box == nil {
		return 0, ErrNoBox
	}
	if _, err := m.check(ctx, &c, plain); err != nil {
		return 0, err
	}
	w := toStore(c)
	w.Secrets = plain
	id, err := m.Store.AddHomeWidget(ctx, w, m.seal)
	if err != nil {
		return 0, err
	}
	m.changed()
	return id, nil
}

// Check says whether Add (id 0) or Update would take these settings; nothing is
// saved. The YAML document asks before it changes anything (issue 53).
func (m *Manager) Check(ctx context.Context, id int64, c Config) error {
	var cur *store.HomeWidget
	if id > 0 {
		w, err := m.Store.HomeWidget(ctx, id)
		if err != nil {
			return err
		}
		cur = &w
	}
	plain, err := m.newSecrets(cur, c)
	if err != nil {
		return err
	}
	if len(plain) > 0 && m.Box == nil {
		return ErrNoBox
	}
	_, err = m.check(ctx, &c, plain)
	return err
}

// Update replaces a widget's settings; its card stays.
func (m *Manager) Update(ctx context.Context, id int64, c Config) error {
	cur, err := m.Store.HomeWidget(ctx, id)
	if err != nil {
		return err
	}
	plain, err := m.newSecrets(&cur, c)
	if err != nil {
		return err
	}
	c.ID, c.Tile = id, cur.TileKey
	if _, err := m.check(ctx, &c, plain); err != nil {
		return err
	}
	w := toStore(c)
	if w.Secrets, err = m.seal(id, plain); err != nil {
		return err
	}
	if err := m.Store.UpdateHomeWidget(ctx, w); err != nil {
		return err
	}
	m.drop(id)
	m.changed()
	return nil
}

// Remove deletes a widget.
func (m *Manager) Remove(ctx context.Context, id int64) error {
	if err := m.Store.DeleteHomeWidget(ctx, id); err != nil {
		return err
	}
	m.drop(id)
	m.changed()
	return nil
}

// Move puts a widget at a position on its card.
func (m *Manager) Move(ctx context.Context, id int64, pos int) error {
	if err := m.Store.MoveHomeWidget(ctx, id, pos); err != nil {
		return err
	}
	m.changed()
	return nil
}

func (m *Manager) changed() {
	m.mu.Lock()
	m.frames = nil
	m.mu.Unlock()
	if m.Changed != nil {
		m.Changed()
	}
}

// Reset forgets every widget's client: Home was put back as a saved version
// (decision 0105), and a widget may hold other settings under the same ID.
func (m *Manager) Reset() {
	m.mu.Lock()
	for id, cc := range m.clients {
		cc.c.Close()
		delete(m.clients, id)
	}
	m.mu.Unlock()
	m.changed()
}

func (m *Manager) drop(id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if cc, ok := m.clients[id]; ok {
		cc.c.Close()
		delete(m.clients, id)
	}
}

// conf builds a read's Conf: stored settings, opened secrets, the borrowed
// source's address and inputs.
func (m *Manager) conf(ctx context.Context, d *Def, c Config, plain map[string]string) (*Conf, error) {
	conf := &Conf{URL: c.URL, Insecure: c.Insecure, Inputs: map[string]string{}, Store: m.State, ListLen: c.ListLen,
		Custom: c.Custom, Arrs: m.arrs}
	for _, in := range d.Inputs {
		if in.Default != "" {
			conf.Inputs[in.Name] = in.Default
		}
	}
	for k, v := range c.Settings {
		if v != "" {
			conf.Inputs[k] = v
		}
	}
	for k, v := range plain {
		conf.Inputs[k] = v
	}
	if c.Borrow != nil {
		if m.Lender == nil {
			return nil, ErrNotLender
		}
		l, err := m.Lender.Lend(ctx, c.Borrow.From, c.Borrow.Name)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", c.Borrow.From, c.Borrow.Name, err)
		}
		b := d.borrow(c.Borrow.From, l.Kind)
		if b == nil {
			return nil, fmt.Errorf("%s can't use a %s %s", d.Name, l.Kind, c.Borrow.From)
		}
		conf.URL, conf.Insecure, conf.CertSHA256 = l.URL, l.Insecure, l.CertSHA256
		for in, from := range b.Inputs {
			if v := l.Fields[from]; v != "" {
				conf.Inputs[in] = v
			}
		}
		if c.Borrow.From == "source" {
			conf.Source = c.Borrow.Name
			conf.UseStore = b.Store && m.State != nil
		} else {
			conf.Media = c.Borrow.Name
		}
	}
	return conf, nil
}

func fingerprint(conf *Conf) string {
	b, _ := json.Marshal(struct {
		URL        string
		Insecure   bool
		CertSHA256 string
		Inputs     map[string]string
		Store      bool
	}{conf.URL, conf.Insecure, conf.CertSHA256, conf.Inputs, conf.UseStore})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// client returns the kept client of a widget, rebuilt when its settings change.
func (m *Manager) client(id int64, d *Def, conf *Conf) (*Client, error) {
	fp := fingerprint(conf)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clients == nil {
		m.clients = map[int64]cachedClient{}
	}
	if cc, ok := m.clients[id]; ok && cc.fp == fp {
		cc.c.Conf = conf // same settings: keep the session
		return cc.c, nil
	}
	if cc, ok := m.clients[id]; ok {
		cc.c.Close()
	}
	c, err := NewClient(d, conf, m.log(), m.transport(d))
	if err != nil {
		return nil, err
	}
	c.Fake = m.Fake
	m.clients[id] = cachedClient{fp: fp, c: c}
	return c, nil
}

// internetOn says whether widgets that call internet services are allowed.
func (m *Manager) internetOn(ctx context.Context) bool { return m.Internet != nil && m.Internet(ctx) }

// Read reads a stored widget's chosen fields (the loop). An internet widget
// isn't read while the switch is off, unless it borrows a source (decision
// 0065: with the switch off, no widget request leaves the LAN).
func (m *Manager) Read(ctx context.Context, w store.HomeWidget) ([]Value, error) {
	c := m.config(w)
	d, ok := Get(c.Slug)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknown, c.Slug)
	}
	if d.Internet && (c.Borrow == nil || c.Borrow.From != "source") && !m.internetOn(ctx) {
		return nil, ErrInternet
	}
	plain, err := m.plainSecrets(&w, nil)
	if err != nil {
		return nil, err
	}
	conf, err := m.conf(ctx, d, c, plain)
	if err != nil {
		return nil, err
	}
	cl, err := m.client(w.ID, d, conf)
	if err != nil {
		return nil, err
	}
	keys, custom := chosen(d, c)
	return cl.Read(ctx, keys, custom)
}

// chosen is the built-in fields to read and the custom ones.
func chosen(d *Def, c Config) ([]string, []Custom) {
	if len(c.Fields) == 0 {
		return d.DefaultFields(), c.Custom
	}
	var keys []string
	var custom []Custom
	for _, f := range c.Fields {
		if d.field(f.Key) != nil {
			keys = append(keys, f.Key)
			continue
		}
		for _, cf := range c.Custom {
			if cf.Key == f.Key {
				custom = append(custom, cf)
			}
		}
	}
	if keys == nil {
		keys = []string{}
	}
	return keys, custom
}

// TestResult is one read with the given settings: every field the Def knows,
// and the custom ones, each with its value (decision 0065: *Test*).
type TestResult struct {
	OK       bool     `json:"ok"`
	Error    string   `json:"error,omitempty"`
	Problems []string `json:"problems,omitempty"`
	Values   []Value  `json:"values,omitempty"`
	Defaults []string `json:"defaults,omitempty"`
}

// Test reads once with the given settings (stored secrets of widget id fill
// the blanks; id 0 = a new widget). Nothing is stored.
func (m *Manager) Test(ctx context.Context, id int64, c Config) TestResult {
	var cur *store.HomeWidget
	if id > 0 {
		w, err := m.Store.HomeWidget(ctx, id)
		if err != nil {
			return TestResult{Error: err.Error()}
		}
		cur = &w
		c.ID = id
	}
	plain, err := m.newSecrets(cur, c)
	if bad := new(ErrInvalid); errors.As(err, &bad) {
		return TestResult{Problems: bad.Problems, Error: "fix the settings first"}
	}
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	if c.Tile == "" {
		c.Tile = "test"
	}
	d, err := m.check(ctx, &c, plain)
	var inv *ErrInvalid
	if errors.As(err, &inv) {
		return TestResult{Problems: inv.Problems, Error: "fix the settings first"}
	}
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	conf, err := m.conf(ctx, d, c, plain)
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	cl, err := NewClient(d, conf, m.log(), m.transport(d))
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	cl.Fake = m.Fake
	defer cl.Close()
	rctx, cancel := context.WithTimeout(ctx, ReadTimeout)
	defer cancel()
	vals, err := cl.Read(rctx, nil, c.Custom)
	if err != nil {
		return TestResult{Error: err.Error(), Defaults: d.DefaultFields()}
	}
	return TestResult{OK: true, Values: vals, Defaults: d.DefaultFields()}
}
