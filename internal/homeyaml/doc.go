// Package homeyaml is Home as one YAML document (decision 0082): the page's
// settings, its groups with their sections, widths, cards (with their
// widgets) and bookmarks, and the info strip. Write turns what Home holds into
// the document; Read parses one back with the line of its first problem;
// Check plans the changes it asks for against what Home holds, with every
// problem it finds, and Apply carries the plan out. It is Home's own format, next to the Homepage import and
// export (internal/homeimport), and it reaches the store only through the
// Target the API passes, as the import does. No secret is ever written: a
// widget's keys are kept unless the document gives new ones.
package homeyaml

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/store"
)

// MaxSize is the largest document Read takes.
const MaxSize = 1 << 20

// Doc is the whole document. A section left out (nil) is left as it is.
type Doc struct {
	// Layout names the layout the document is for ("" = the main one,
	// decision 0109); Check refuses it for another.
	Layout string   `yaml:"layout,omitempty"`
	Page   *Page    `yaml:"page,omitempty"`
	Groups *[]Group `yaml:"groups,omitempty"`
	Info   *[]Info  `yaml:"info,omitempty"`
}

// Page is the page's settings (home.Look). A setting left out takes its
// default.
type Page struct {
	home.Look `yaml:",inline"`
}

// Group is a group on Home: its look, its cards and bookmarks, and the groups
// inside it (a section, one level deep).
type Group struct {
	Name string `yaml:"name"`
	// Width in its row: auto, 1/4, 1/3, 1/2, 2/3, 3/4 or full.
	Width string `yaml:"width,omitempty"`
	// Layout of its cards: row (side by side) or column (stacked).
	Layout     string     `yaml:"layout,omitempty"`
	Columns    int        `yaml:"columns,omitempty"`
	Icon       string     `yaml:"icon,omitempty"`
	Tab        string     `yaml:"tab,omitempty"`
	HideHeader bool       `yaml:"hide_header,omitempty"`
	Folded     bool       `yaml:"folded,omitempty"`
	Cards      []Card     `yaml:"cards,omitempty"`
	Bookmarks  []Bookmark `yaml:"bookmarks,omitempty"`
	Groups     []Group    `yaml:"groups,omitempty"`
	line       int
}

// Card is a card: one Rackward found (its key says which) or a link added by
// hand (key link:…, or none for a new one).
type Card struct {
	Key         string    `yaml:"key,omitempty"`
	Name        string    `yaml:"name"`
	URL         string    `yaml:"url,omitempty"`
	Description string    `yaml:"description,omitempty"`
	Icon        string    `yaml:"icon,omitempty"`
	Span        int       `yaml:"span,omitempty"`
	Color       string    `yaml:"color,omitempty"`
	ColorStyle  string    `yaml:"color_style,omitempty"`
	Show        *Show     `yaml:"show,omitempty"`
	Hidden      bool      `yaml:"hidden,omitempty"`
	Pinned      bool      `yaml:"pinned,omitempty"`
	Widgets     *[]Widget `yaml:"widgets,omitempty"`
	line        int
	note        string // written as a comment: what Rackward found
}

// Show is a card's own choice of the lines under its name (decision 0104):
// true shown, false hidden; a line left out follows the page's show_ setting.
type Show struct {
	Address     *bool `yaml:"address,omitempty"`
	Device      *bool `yaml:"device,omitempty"`
	Guest       *bool `yaml:"guest,omitempty"`
	Description *bool `yaml:"description,omitempty"`
}

func showOf(c store.CardShow) *Show {
	if c == (store.CardShow{}) {
		return nil
	}
	return &Show{Address: c.Address, Device: c.Device, Guest: c.Guest, Description: c.Description}
}

func (s *Show) store() store.CardShow {
	if s == nil {
		return store.CardShow{}
	}
	return store.CardShow{Address: s.Address, Device: s.Device, Guest: s.Guest, Description: s.Description}
}

// UnmarshalYAML reads a card's show: strictly (an unknown line is a problem).
func (s *Show) UnmarshalYAML(n *yaml.Node) error {
	type plain Show
	var v plain
	if _, err := strict(n, &v); err != nil {
		return err
	}
	*s = Show(v)
	return nil
}

// Widget is a widget on a card or in the info strip. Keys are never written;
// given, they replace the stored ones.
type Widget struct {
	ID       int64             `yaml:"id,omitempty"`
	Kind     string            `yaml:"kind"`
	URL      string            `yaml:"url,omitempty"`
	Insecure bool              `yaml:"insecure,omitempty"`
	Borrow   string            `yaml:"borrow,omitempty"`
	Settings map[string]string `yaml:"settings,omitempty"`
	Fields   []map[string]any  `yaml:"fields,omitempty"`
	Custom   []map[string]any  `yaml:"custom,omitempty"`
	Interval int               `yaml:"interval,omitempty"`
	ListLen  int               `yaml:"list_len,omitempty"`
	Keys     map[string]string `yaml:"keys,omitempty"`
	line     int
	note     string
}

// Bookmark is a bookmark in its group.
type Bookmark struct {
	ID          int64  `yaml:"id,omitempty"`
	Name        string `yaml:"name"`
	Abbr        string `yaml:"abbr,omitempty"`
	Icon        string `yaml:"icon,omitempty"`
	URL         string `yaml:"url"`
	Description string `yaml:"description,omitempty"`
	line        int
}

// Info is an item of the info strip: greeting, datetime, logo, search, or a
// widget.
type Info struct {
	ID       int64             `yaml:"id,omitempty"`
	Kind     string            `yaml:"kind"`
	Settings map[string]string `yaml:"settings,omitempty"`
	Widget   *Widget           `yaml:"widget,omitempty"`
	line     int
}

// Problem is something wrong with the document, at its line (0 = the whole
// document).
type Problem struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

func (p Problem) Error() string {
	if p.Line > 0 {
		return fmt.Sprintf("line %d: %s", p.Line, p.Text)
	}
	return p.Text
}

// Widths: a group's width as written, and in twelfths of its row (store.GroupWidths).
var widthNames = map[string]int{"": 0, "auto": 0, "1/4": 3, "1/3": 4, "1/2": 6, "2/3": 8, "3/4": 9, "full": 12}

func widthName(w int) string {
	for n, v := range widthNames {
		if v == w && n != "" && (w != 0 || n == "auto") {
			return n
		}
	}
	return ""
}

// keysOf lists a struct's YAML keys, inline ones included.
func keysOf(t reflect.Type) []string {
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("yaml")
		name, opts, _ := strings.Cut(tag, ",")
		switch {
		case strings.Contains(opts, "inline"):
			out = append(out, keysOf(f.Type)...)
		case name == "-" || !f.IsExported():
		case name != "":
			out = append(out, name)
		}
	}
	return out
}

// strict decodes a mapping into v (a pointer to a struct), refusing a key v
// doesn't have, and returns the mapping's line.
func strict(n *yaml.Node, v any) (int, error) {
	if n.Kind != yaml.MappingNode {
		return n.Line, Problem{n.Line, "expected name: value lines here"}
	}
	known := keysOf(reflect.TypeOf(v).Elem())
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		if !slices.Contains(known, k.Value) {
			return n.Line, Problem{k.Line, fmt.Sprintf("%q isn't a setting here (it takes %s)", k.Value, strings.Join(known, ", "))}
		}
	}
	if err := n.Decode(v); err != nil {
		var p Problem
		if errors.As(err, &p) {
			return n.Line, p // from an item inside, at its own line
		}
		return n.Line, Problem{cmp.Or(lineOf(err), n.Line), tidy(err)}
	}
	return n.Line, nil
}

// tidy is a YAML error without the package's wording or its first line
// number (the Problem carries it).
func tidy(err error) string {
	s := strings.TrimPrefix(err.Error(), "yaml: ")
	s = strings.TrimPrefix(s, "unmarshal errors:\n  ")
	if strings.HasPrefix(s, "line ") {
		if _, rest, ok := strings.Cut(s, ": "); ok {
			s = rest
		}
	}
	return strings.ReplaceAll(s, "\n  ", "; ")
}

// UnmarshalYAML reads the page's settings over the defaults.
func (p *Page) UnmarshalYAML(n *yaml.Node) error {
	type plain struct {
		home.Look `yaml:",inline"`
	}
	v := plain{home.DefaultLook()}
	if _, err := strict(n, &v); err != nil {
		return err
	}
	p.Look = v.Look
	return nil
}

// UnmarshalYAML reads a group and keeps its line.
func (g *Group) UnmarshalYAML(n *yaml.Node) error {
	type plain Group
	var v plain
	line, err := strict(n, &v)
	*g = Group(v)
	g.line = line
	return err
}

// UnmarshalYAML reads a card and keeps its line.
func (c *Card) UnmarshalYAML(n *yaml.Node) error {
	type plain Card
	var v plain
	line, err := strict(n, &v)
	*c = Card(v)
	c.line = line
	return err
}

// UnmarshalYAML reads a widget and keeps its line.
func (w *Widget) UnmarshalYAML(n *yaml.Node) error {
	type plain Widget
	var v plain
	line, err := strict(n, &v)
	*w = Widget(v)
	w.line = line
	return err
}

// UnmarshalYAML reads a bookmark and keeps its line.
func (b *Bookmark) UnmarshalYAML(n *yaml.Node) error {
	type plain Bookmark
	var v plain
	line, err := strict(n, &v)
	*b = Bookmark(v)
	b.line = line
	return err
}

// UnmarshalYAML reads an info item and keeps its line.
func (i *Info) UnmarshalYAML(n *yaml.Node) error {
	type plain Info
	var v plain
	line, err := strict(n, &v)
	*i = Info(v)
	i.line = line
	return err
}

// MarshalYAML writes a card with what Rackward found as a comment on its key.
func (c Card) MarshalYAML() (any, error) {
	type plain Card
	var n yaml.Node
	if err := n.Encode(plain(c)); err != nil {
		return nil, err
	}
	if c.note != "" && len(n.Content) >= 2 {
		n.Content[1].LineComment = c.note
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == "show" {
			n.Content[i+1].Style = yaml.FlowStyle // show: {address: false}
		}
	}
	// A comment a widget's own MarshalYAML sets is lost when the card is
	// encoded through a node, so the widgets' notes are set here.
	if c.Widgets != nil {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value != "widgets" {
				continue
			}
			for j, item := range n.Content[i+1].Content {
				if j < len(*c.Widgets) && (*c.Widgets)[j].note != "" {
					for k := 0; k+1 < len(item.Content); k += 2 {
						if item.Content[k].Value == "kind" {
							item.Content[k+1].LineComment = (*c.Widgets)[j].note
						}
					}
				}
			}
		}
	}
	return &n, nil
}

// MarshalYAML writes a widget with which keys it holds as a comment.
func (w Widget) MarshalYAML() (any, error) {
	type plain Widget
	var n yaml.Node
	if err := n.Encode(plain(w)); err != nil {
		return nil, err
	}
	if w.note != "" {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "kind" {
				n.Content[i+1].LineComment = w.note
			}
		}
	}
	return &n, nil
}

// Read parses a document. A problem stops it: the first one found, with its
// line.
func Read(data []byte) (*Doc, error) {
	if len(data) > MaxSize {
		return nil, Problem{0, "the document is larger than 1 MiB"}
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, Problem{lineOf(err), tidy(err)}
	}
	var d Doc
	if len(root.Content) == 0 {
		return &d, nil // empty: nothing changes
	}
	top := root.Content[0]
	if top.Kind != yaml.MappingNode {
		return nil, Problem{top.Line, "expected the sections page:, groups: and info:"}
	}
	for i := 0; i+1 < len(top.Content); i += 2 {
		if k := top.Content[i]; !slices.Contains([]string{"layout", "page", "groups", "info"}, k.Value) {
			return nil, Problem{k.Line, fmt.Sprintf("%q isn't a section (the sections are layout, page, groups and info)", k.Value)}
		}
	}
	if err := top.Decode(&d); err != nil {
		var p Problem
		if errors.As(err, &p) {
			return nil, p
		}
		return nil, Problem{lineOf(err), tidy(err)}
	}
	return &d, nil
}

// lineOf is the line a YAML error names (0 = none).
func lineOf(err error) int {
	var n int
	s := err.Error()
	if i := strings.Index(s, "line "); i >= 0 {
		_, _ = fmt.Sscanf(s[i:], "line %d", &n)
	}
	return n
}
