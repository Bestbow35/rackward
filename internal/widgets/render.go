package widgets

import (
	"strings"
	"time"
)

// Block is one value on a card, as the page draws it: the label under the
// value, coloured by its rules.
type Block struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Format    Format `json:"format"`
	Value     any    `json:"value"`
	Level     string `json:"level,omitempty"` // good | warn | danger
	ValueOnly bool   `json:"value_only,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Rendered is a widget as a card shows it: values only, never its settings.
type Rendered struct {
	ID      int64      `json:"id"`
	Tile    string     `json:"tile"`
	Slug    string     `json:"slug"`
	Name    string     `json:"name"`
	Blocks  []Block    `json:"blocks"`
	Stale   bool       `json:"stale"`
	Error   string     `json:"error,omitempty"`
	At      *time.Time `json:"at,omitempty"`
	Loading bool       `json:"loading,omitempty"` // not read yet
}

// Render builds a widget's blocks from its settings and last read.
func Render(c Config, e *Entry) Rendered {
	r := Rendered{ID: c.ID, Tile: c.Tile, Slug: c.Slug, Name: c.Slug, Blocks: []Block{}}
	d, ok := Get(c.Slug)
	if ok {
		r.Name = d.Name
	}
	if e == nil || (e.At.IsZero() && e.Error == "") {
		r.Loading = true
	}
	if e != nil {
		r.Stale, r.Error = e.Stale, e.Error
		if !e.At.IsZero() {
			at := e.At
			r.At = &at
		}
	}
	vals := map[string]Value{}
	if e != nil {
		for _, v := range e.Values {
			vals[v.Key] = v
		}
	}
	choices := c.Fields
	if len(choices) == 0 && ok {
		for _, k := range d.DefaultFields() {
			choices = append(choices, FieldChoice{Key: k})
		}
		for _, cf := range c.Custom {
			choices = append(choices, FieldChoice{Key: cf.Key})
		}
	}
	for _, ch := range choices {
		b := Block{Key: ch.Key}
		if ok {
			if f := d.field(ch.Key); f != nil {
				b.Label, b.Format = f.Label, f.Format
			}
		}
		for _, cf := range c.Custom {
			if cf.Key == ch.Key {
				b.Label, b.Format = cf.Label, cf.Format
			}
		}
		if b.Format == "" {
			continue // a field the Def no longer has
		}
		if _, have := vals[ch.Key]; !have && ok && d.field(ch.Key) != nil && d.field(ch.Key).Optional {
			continue
		}
		if _, have := vals[ch.Key]; !have && !r.Loading && isCustomKey(c.Custom, ch.Key) && (e == nil || (e.Error == "" && !e.At.IsZero())) {
			continue // a read that answered the field without it (a device-only widget)
		}
		if ch.Label != "" {
			b.Label = ch.Label
		}
		if v, have := vals[ch.Key]; have {
			if v.Absent {
				continue // nothing set for it (a query row left empty)
			}
			b.Value, b.Error = v.Value, v.Error
			if v.Dynamic {
				b.Label, b.Format = v.Label, v.Format
				if ch.Label != "" {
					b.Label = ch.Label
				}
			}
		}
		if ch.HideZero && !r.Loading && b.Error == "" && isZero(b.Value) {
			continue
		}
		if ch.Highlight != nil && b.Error == "" {
			b.Level, b.ValueOnly = ch.Highlight.Level(b.Value), ch.Highlight.ValueOnly
		}
		r.Blocks = append(r.Blocks, b)
	}
	// Devices: a widget with named devices answers the same custom field
	// once per device (key@name); those blocks follow their field, in the
	// order evaluate produced them.
	if e != nil {
		for _, v := range e.Values {
			i := strings.Index(v.Key, "@")
			if i <= 0 || v.Absent {
				continue
			}
			if !isCustomKey(c.Custom, v.Key[:i]) {
				continue
			}
			r.Blocks = append(r.Blocks, Block{Key: v.Key, Label: v.Label, Format: v.Format, Value: v.Value, Error: v.Error})
		}
	}
	return r
}

// isCustomKey: the key is one of the fields the user added (not a Def field).
func isCustomKey(custom []Custom, key string) bool {
	for _, cf := range custom {
		if cf.Key == key {
			return true
		}
	}
	return false
}

// isZero: 0, empty text, nothing, or an empty list (decision 0065: "hide
// when zero").
func isZero(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case float64:
		return x == 0
	case string:
		s := strings.TrimSpace(x)
		return s == "" || s == "0"
	case []Item:
		return len(x) == 0
	case bool:
		return !x
	}
	return false
}
