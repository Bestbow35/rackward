package homeimport

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/store"
	"github.com/Bestbow35/rackward/internal/widgets"
)

// aliases maps a Homepage option to the widget input it fills, where the
// names differ (most are the same: the widgets were ported with Homepage's names).
var aliases = map[string]map[string]string{
	"*":                   {"apiKey": "key", "apikey": "key", "api_key": "key"},
	"proxmox":             {"username": "token_id", "password": "token_secret"},
	"proxmoxbackupserver": {"username": "token_id", "password": "token_secret"},
}

// leftOut are Homepage widgets Rackward doesn't have, and why.
var leftOut = map[string]string{
	"kubernetes": "needs cluster access, and Rackward has no Kubernetes source (Later, with k3s)",
	"longhorn":   "needs cluster access, and Rackward has no Kubernetes source (Later, with k3s)",
	"docker":     "Rackward reads Docker hosts as sources: the container's status shows on its card",
	"ping":       "Rackward checks every app it finds itself",
}

// optionValue is an option's value as a widget setting.
func optionValue(n *yaml.Node) string {
	if n != nil && n.Kind == yaml.SequenceNode {
		return strings.Join(texts(n), ",")
	}
	return text(n)
}

// newWidget starts a widget of Homepage type typ.
func newWidget(typ string, ex Existing) (Widget, *widgets.Def) {
	w := Widget{Type: typ, cfg: widgets.Config{Settings: map[string]string{}, Secrets: map[string]*string{},
		Fields: []widgets.FieldChoice{}, Custom: []widgets.Custom{}, Interval: widgets.DefaultInterval}}
	if why, ok := leftOut[typ]; ok {
		w.Problem = "not taken: " + why
		return w, nil
	}
	d, ok := widgets.Get(typ)
	if !ok {
		w.Problem = fmt.Sprintf("Rackward has no %q widget", typ)
		return w, nil
	}
	w.Slug, w.Name = d.Slug, d.Name
	w.cfg.Slug = d.Slug
	for _, in := range d.Inputs {
		if !in.Secret && in.Default != "" {
			w.cfg.Settings[in.Name] = in.Default
		}
	}
	w.cfg.Interval = max(widgets.DefaultInterval, d.MinInterval)
	_ = ex
	return w, d
}

// setInput fills one input from an option; false when the widget has no such input.
func (w *Widget) setInput(d *widgets.Def, name, value string) bool {
	if !d.HasInput(name) {
		return false
	}
	for _, in := range d.Inputs {
		if in.Name != name {
			continue
		}
		if in.Secret {
			if value != "" && !unresolved(value) {
				v := value
				w.cfg.Secrets[name] = &v
				w.Keys = append(w.Keys, name)
			}
			return true
		}
		if in.Type == "rows" {
			return false // set in the UI (PromQL rows, Home Assistant entities)
		}
		w.cfg.Settings[name] = value
		return true
	}
	return false
}

// chooseFields sets the fields to show, in order.
func (w *Widget) chooseFields(d *widgets.Def, keys []string, where string) {
	for _, k := range keys {
		if d.HasField(k) {
			if !slices.ContainsFunc(w.cfg.Fields, func(c widgets.FieldChoice) bool { return c.Key == k }) {
				w.cfg.Fields = append(w.cfg.Fields, widgets.FieldChoice{Key: k})
			}
			continue
		}
		w.Unknown = append(w.Unknown, fmt.Sprintf("%s: field %q", where, k))
	}
}

// highlight carries Homepage's highlight rules over to the fields they name.
func (w *Widget) highlight(d *widgets.Def, n *yaml.Node, where string) {
	for _, e := range pairs(n) {
		if !d.HasField(e.k) {
			w.Unknown = append(w.Unknown, fmt.Sprintf("%s: highlight for field %q", where, e.k))
			continue
		}
		b, err := json.Marshal(plain(e.v))
		var h widgets.Highlight
		if err != nil || json.Unmarshal(b, &h) != nil || h.Check() != nil {
			w.Unknown = append(w.Unknown, fmt.Sprintf("%s: highlight for field %q can't be read", where, e.k))
			continue
		}
		if len(w.cfg.Fields) == 0 { // Homepage's highlight applies to the fields shown: the defaults
			w.chooseFields(d, d.DefaultFields(), where)
		}
		i := slices.IndexFunc(w.cfg.Fields, func(c widgets.FieldChoice) bool { return c.Key == e.k })
		if i < 0 {
			continue // a field that isn't shown
		}
		w.cfg.Fields[i].Highlight = &h
	}
}

// finish checks what's still needed, and borrows a source or media app
// instead of a key where one matches.
func (w *Widget) finish(d *widgets.Def, ex Existing) {
	for _, in := range d.Inputs {
		if in.Secret && in.Required && w.cfg.Secrets[in.Name] == nil {
			w.Missing = append(w.Missing, in.Name)
		}
	}
	if len(w.Missing) > 0 || (!d.NoURL && w.cfg.URL == "") {
		if l := lenderFor(d, w.cfg.URL, ex.Lendables); l != nil {
			w.cfg.Borrow = &widgets.BorrowRef{From: l.From, Name: l.Name}
			w.Borrow, w.Missing, w.Keys = l.Name, nil, nil
			w.cfg.Secrets = map[string]*string{}
		}
	}
	if d.Internet && !ex.Internet && w.cfg.Borrow == nil {
		w.Problem = "it calls an internet service: turn on Settings → Home → Widgets that call internet services first"
	}
	if w.Problem == "" && !d.NoURL && !d.Local && w.cfg.URL == "" && w.cfg.Borrow == nil {
		w.Problem = "no url"
	}
	if w.Problem == "" && unresolved(w.cfg.URL) {
		w.Problem = "its url uses a placeholder: give its value"
	}
}

// lenderFor is the source or media app a widget can use instead of a key:
// one of a kind the widget can borrow, on the widget's host (or the only
// one of that kind).
func lenderFor(d *widgets.Def, u string, all []widgets.Lendable) *widgets.Lendable {
	var cands []widgets.Lendable
	for _, l := range all {
		for _, b := range d.Borrow {
			if b.From == l.From && b.Kind == l.Kind {
				cands = append(cands, l)
			}
		}
	}
	host := hostOf(u)
	for i := range cands {
		if host != "" && hostOf(cands[i].URL) == host {
			return &cands[i]
		}
	}
	if len(cands) == 1 && (host == "" || hostOf(cands[0].URL) == "") {
		return &cands[0]
	}
	return nil
}

func hostOf(s string) string {
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// serviceWidget reads a service's widget (Homepage's `widget:` block).
func (p *Plan) serviceWidget(where string, n *yaml.Node, ex Existing, providers map[string]string) Widget {
	typ := text(field(n, "type"))
	w, d := newWidget(typ, ex)
	where += " / " + typ
	if d == nil {
		return w
	}
	if d.InfoOnly {
		w.Problem = "it belongs in the info strip (widgets.yaml), not on a card"
		return w
	}
	for _, e := range pairs(n) {
		switch e.k {
		case "type":
		case "url":
			w.cfg.URL = strings.TrimRight(text(e.v), "/")
		case "fields":
			w.chooseFields(d, texts(e.v), where)
		case "highlight":
			w.highlight(d, e.v, where)
		case "refreshInterval":
			if ms, ok := intOf(e.v); ok {
				w.cfg.Interval = max(store.MinWidgetInterval, d.MinInterval, ms/1000)
			}
		default:
			name := e.k
			if a, ok := aliases[d.Slug][name]; ok {
				name = a
			} else if a, ok := aliases["*"][name]; ok {
				name = a
			}
			if !w.setInput(d, name, optionValue(e.v)) {
				w.Unknown = append(w.Unknown, where+": "+e.k)
			}
		}
	}
	if d.Slug == "stocks" && w.cfg.Secrets["key"] == nil {
		w.setInput(d, "key", providers["finnhub"])
	}
	w.finish(d, ex)
	p.Unknown = append(p.Unknown, w.Unknown...)
	return w
}

// textSizes are Homepage's text sizes for the greeting and the clock.
var textSizes = []string{"xs", "sm", "md", "xl", "2xl", "3xl", "4xl"}

// searchProviders are the search providers Home knows (search.tsx).
var searchProviders = []string{"google", "duckduckgo", "bing", "baidu", "brave", "kagi", "startpage", "searxng", "custom"}

// infoStrip reads widgets.yaml: a list of {type: options}.
func (p *Plan) infoStrip(n *yaml.Node, ex Existing, providers map[string]string) {
	for _, it := range items(n) {
		typ, opts, ok := single(it)
		if !ok {
			continue
		}
		p.Info = append(p.Info, p.info(typ, opts, ex, providers))
	}
	if len(p.Info) > store.MaxInfoItems {
		p.Problems = append(p.Problems, fmt.Sprintf("widgets.yaml: the info strip holds %d items at most: the rest are left out", store.MaxInfoItems))
		p.Info = p.Info[:store.MaxInfoItems]
	}
}

// info reads one info widget.
func (p *Plan) info(typ string, opts *yaml.Node, ex Existing, providers map[string]string) Info {
	where := "widgets.yaml: " + typ
	in := Info{Type: typ, Settings: map[string]string{}}
	size := func(v *yaml.Node) {
		if s := text(v); slices.Contains(textSizes, s) {
			in.Settings["size"] = s
		}
	}
	switch typ {
	case "greeting":
		in.Kind = "greeting"
		for _, e := range pairs(opts) {
			switch e.k {
			case "text":
				in.Settings["text"] = truncate(text(e.v), 120)
			case "text_size":
				size(e.v)
			default:
				p.unknown("%s: %s", where, e.k)
			}
		}
		return in
	case "datetime":
		in.Kind = "datetime"
		for _, e := range pairs(opts) {
			switch e.k {
			case "locale":
				in.Settings["locale"] = text(e.v)
			case "text_size":
				size(e.v)
			case "format":
				if b, err := json.Marshal(plain(e.v)); err == nil && len(b) < 1000 {
					in.Settings["format"] = string(b)
				}
			default:
				p.unknown("%s: %s", where, e.k)
			}
		}
		return in
	case "logo":
		in.Kind = "logo"
		for _, e := range pairs(opts) {
			if e.k == "icon" {
				if ic, ok := bundledIcon(text(e.v)); ok {
					in.Settings["icon"] = ic
				} else {
					p.unknown("%s: icon %q isn't a bundled icon (Rackward's logo is shown)", where, text(e.v))
				}
				continue
			}
			p.unknown("%s: %s", where, e.k)
		}
		return in
	case "search":
		in.Kind = "search"
		for _, e := range pairs(opts) {
			switch e.k {
			case "provider":
				var ps []string
				for _, pr := range texts(e.v) {
					if slices.Contains(searchProviders, pr) {
						ps = append(ps, pr)
					} else {
						p.unknown("%s: provider %q", where, pr)
					}
				}
				in.Settings["provider"] = strings.Join(ps, ",")
			case "url":
				in.Settings["url"] = text(e.v)
			case "target":
				in.Settings["target"] = text(e.v)
			case "focus":
				if b, _ := boolOf(e.v); b {
					in.Settings["focus"] = "true"
				}
			case "showSearchSuggestions", "suggestionUrl":
				p.unknown("%s: %s (suggestions would send what you type to the provider while you type)", where, e.k)
			default:
				p.unknown("%s: %s", where, e.k)
			}
		}
		return in
	}
	in.Kind = "widget"
	slug := map[string]string{"unifi_console": "unifi"}[typ]
	if slug == "" {
		slug = typ
	}
	w, d := newWidget(slug, ex)
	w.Type = typ
	in.Widget = &w
	if d == nil {
		in.Problem = w.Problem
		return in
	}
	if !d.Info {
		in.Problem = fmt.Sprintf("Rackward's %s widget sits on a card, not in the info strip", d.Name)
		w.Problem = in.Problem
		return in
	}
	w.cfg.Tile = store.InfoWidgetTile
	var fields []string
	flag := func(e kv, field ...string) {
		if b, ok := boolOf(e.v); ok && b {
			fields = append(fields, field...)
		}
	}
	for _, e := range pairs(opts) {
		switch {
		case e.k == "label":
			in.Settings["label"] = truncate(text(e.v), 60)
		case e.k == "url" && !d.NoURL:
			w.cfg.URL = strings.TrimRight(text(e.v), "/")
		case typ == "resources" && e.k == "cpu":
			flag(e, "cpu")
		case typ == "resources" && e.k == "memory":
			flag(e, "memory")
		case typ == "resources" && e.k == "cputemp":
			flag(e, "temp")
		case typ == "resources" && e.k == "uptime":
			flag(e, "uptime")
		case typ == "resources" && e.k == "disk":
			ds := texts(e.v)
			if len(ds) > 4 {
				p.unknown("%s: disk: only the first 4 are shown", where)
				ds = ds[:4]
			}
			w.setInput(d, "disk", strings.Join(ds, ","))
			for i := range ds {
				fields = append(fields, "disk"+strconv.Itoa(i+1))
			}
		case typ == "resources" && e.k == "network":
			if b, ok := boolOf(e.v); ok {
				if b {
					fields = append(fields, "net_rx", "net_tx")
				}
			} else if s := text(e.v); s != "" && s != "default" {
				w.setInput(d, "network", s)
				fields = append(fields, "net_rx", "net_tx")
			} else {
				fields = append(fields, "net_rx", "net_tx")
			}
		case typ == "glances" && slices.Contains([]string{"cpu", "mem", "cputemp", "uptime"}, e.k):
			key := map[string]string{"cpu": "cpu", "mem": "mem", "cputemp": "temp"}[e.k]
			if key == "" {
				p.unknown("%s: uptime (Rackward's Glances widget has no uptime)", where)
				continue
			}
			flag(e, key)
		case typ == "glances" && e.k == "disk":
			ds := texts(e.v)
			if len(ds) > 0 {
				w.setInput(d, "fs", ds[0])
				fields = append(fields, "fs_used")
			}
			if len(ds) > 1 {
				p.unknown("%s: disk: only the first is shown", where)
			}
		case typ == "glances" && e.k == "cpuSensorLabel":
			w.setInput(d, "sensor", text(e.v))
		case typ == "stocks" && e.k == "watchlist":
			w.setInput(d, "watchlist", strings.Join(texts(e.v), ","))
		case typ == "customapi" && e.k == "mappings":
			w.customMappings(e.v, where)
		case typ == "customapi" && e.k == "headers":
			hs := pairs(e.v)
			if len(hs) == 1 {
				w.setInput(d, "header", hs[0].k)
				w.setInput(d, "key", text(hs[0].v))
			} else if len(hs) > 1 {
				p.unknown("%s: headers (Rackward sends one key header)", where)
			}
		case typ == "customapi" && (e.k == "method" || e.k == "requestBody"):
			if e.k == "requestBody" || !strings.EqualFold(text(e.v), "GET") {
				w.Problem = "Rackward's Any JSON API widget only sends GET"
			}
		case e.k == "units" || e.k == "unit":
			w.setInput(d, "units", text(e.v))
		case e.k == "provider" || e.k == "expanded" || e.k == "cache" || e.k == "format" || e.k == "refresh" ||
			e.k == "diskUnits" || e.k == "tempmin" || e.k == "tempmax" || e.k == "color" || e.k == "lang" || e.k == "icon" ||
			e.k == "href" || e.k == "refreshInterval" || e.k == "version" && typ != "glances":
			if e.k != "provider" {
				p.unknown("%s: %s", where, e.k)
			}
		default:
			name := e.k
			if a, ok := aliases["*"][name]; ok {
				name = a
			}
			if !w.setInput(d, name, optionValue(e.v)) {
				p.unknown("%s: %s", where, e.k)
			}
		}
	}
	// Keys Homepage keeps in settings.yaml's providers.
	if w.cfg.Secrets["key"] == nil {
		prov := map[string]string{"stocks": "finnhub", "openweathermap": "openweathermap", "weatherapi": "weatherapi"}[typ]
		if v := providers[prov]; v != "" {
			w.setInput(d, "key", v)
		}
	}
	switch typ {
	case "glances":
		if !slices.Contains(fields, "cpu") && boolDefault(opts, "cpu") {
			fields = append([]string{"cpu"}, fields...)
		}
		if !slices.Contains(fields, "mem") && boolDefault(opts, "mem") {
			fields = append(fields, "mem")
		}
	case "openmeteo", "openweathermap", "weatherapi":
		fields = d.DefaultFields()
	}
	if len(fields) > 0 && typ != "customapi" {
		w.chooseFields(d, fields, where)
	}
	w.finish(d, ex)
	if w.Problem != "" {
		in.Problem = w.Problem
	}
	in.Widget = &w
	return in
}

// boolDefault: an option that is on unless set to false (Glances' cpu and mem).
func boolDefault(opts *yaml.Node, key string) bool {
	v := field(opts, key)
	if v == nil {
		return true
	}
	b, ok := boolOf(v)
	return !ok || b
}

// formats maps Homepage's customapi formats to Rackward's.
var formats = map[string]widgets.Format{"text": widgets.FText, "number": widgets.FNumber, "float": widgets.FNumber,
	"percent": widgets.FPercent, "bytes": widgets.FBytes, "bitrate": widgets.FBitRate, "date": widgets.FDate,
	"relativeDate": widgets.FDate, "duration": widgets.FDuration, "size": widgets.FNumber}

// customMappings turns customapi's mappings into custom fields.
func (w *Widget) customMappings(n *yaml.Node, where string) {
	for i, m := range items(n) {
		path := text(field(m, "field"))
		if path == "" {
			continue
		}
		f := widgets.FText
		if v, ok := formats[text(field(m, "format"))]; ok {
			f = v
		}
		label := defaultText(text(field(m, "label")), path)
		w.cfg.Custom = append(w.cfg.Custom, widgets.Custom{Key: "c" + strconv.Itoa(i+1), Endpoint: "answer", Path: path,
			Label: truncate(label, 40), Format: f})
		for _, e := range pairs(m) {
			if !slices.Contains([]string{"field", "label", "format"}, e.k) {
				w.Unknown = append(w.Unknown, fmt.Sprintf("%s: mappings: %s", where, e.k))
			}
		}
	}
}

func defaultText(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// conflicts lists every change that would replace a choice already made.
func (p *Plan) conflicts(ex Existing) {
	add := func(id, what, cur, next string) {
		p.Conflicts = append(p.Conflicts, Conflict{ID: id, What: what, Current: cur, New: next})
	}
	tiles := map[string]*Tile{}
	for i := range ex.Tiles {
		tiles[ex.Tiles[i].Key] = &ex.Tiles[i]
	}
	for _, g := range p.Groups {
		if g.Layout != nil {
			for _, s := range ex.Groups {
				if s.Name == g.Name && (s.Style != "" || s.Columns != 0 || s.Tab != "" || s.Icon != "" || s.Collapsed || s.HideHeader) &&
					(s.Style != g.Layout.Style || s.Columns != g.Layout.Columns || s.Tab != g.Layout.Tab ||
						s.Icon != g.Layout.Icon || s.Collapsed != g.Layout.Collapsed || s.HideHeader != g.Layout.HideHeader) {
					add("group:"+g.Name, "Layout of the group "+g.Name, describeGroup(s.Style, s.Columns, s.Tab),
						describeGroup(g.Layout.Style, g.Layout.Columns, g.Layout.Tab))
				}
			}
		}
		for _, c := range g.Cards {
			if c.Action != "update" {
				continue
			}
			t := tiles[c.Match]
			if t == nil {
				continue
			}
			st := t.Stored
			if t.Kind == "link" {
				st = &store.HomeTile{Name: t.Name, Category: t.Category, Description: ""}
				if t.Stored != nil {
					st.Description, st.Icon = t.Stored.Description, t.Stored.Icon
				}
			}
			if st != nil {
				if st.Name != "" && st.Name != c.Name {
					add("tile:"+c.Match+":name", "Name of "+t.Name, st.Name, c.Name)
				}
				if st.Category != "" && st.Category != g.Name {
					add("tile:"+c.Match+":category", "Group of "+t.Name, st.Category, g.Name)
				}
				if st.Description != "" && c.Description != "" && st.Description != c.Description {
					add("tile:"+c.Match+":description", "Description of "+t.Name, st.Description, c.Description)
				}
				if st.Icon != "" && c.Icon != "" && st.Icon != c.Icon {
					add("tile:"+c.Match+":icon", "Icon of "+t.Name, st.Icon, c.Icon)
				}
			}
			for _, w := range c.Widgets {
				if w.Problem != "" {
					continue
				}
				for _, cfg := range ex.Widgets {
					if cfg.Slug == w.Slug && (cfg.Tile == c.Match || slices.Contains(t.Members, cfg.Tile)) {
						add(widgetConflict(c.Match, w.Slug), "The "+w.Name+" widget on "+t.Name, "set up in Rackward",
							"the imported one")
						break
					}
				}
			}
		}
	}
	for _, g := range p.Bookmarks {
		for _, b := range g.Items {
			for _, s := range ex.Bookmarks {
				if s.Group == g.Name && s.Name == b.Name && (s.URL != b.URL || s.Abbr != b.Abbr || s.Icon != b.Icon ||
					s.Description != b.Description) {
					add("bookmark:"+g.Name+"/"+b.Name, "Bookmark "+g.Name+" / "+b.Name, s.URL, b.URL)
				}
			}
		}
	}
	if len(p.Info) > 0 && len(ex.Info) > 0 {
		add("info", "The info strip", fmt.Sprintf("%d items", len(ex.Info)), fmt.Sprintf("%d imported items", len(p.Info)))
	}
	if p.Look != nil && ex.LookSet {
		cur, _ := json.Marshal(ex.Look)
		next, _ := json.Marshal(p.look)
		if string(cur) != string(next) {
			add("look", "Home's layout and appearance", "set in Rackward", strings.Join(p.Changes, ", "))
		}
	}
	hasOrder := false
	for _, s := range ex.Groups {
		hasOrder = hasOrder || s.Position > 0
	}
	for _, t := range ex.Tiles {
		hasOrder = hasOrder || (t.Stored != nil && t.Stored.Position > 0)
	}
	if hasOrder && len(p.Groups) > 0 {
		add("order", "The order of groups and cards", "set in Rackward", "Homepage's order")
	}
}

func widgetConflict(tile, slug string) string { return "widget:" + tile + ":" + slug }

func describeGroup(style string, cols int, tab string) string {
	s := style
	if s == "" {
		s = "row"
	}
	if cols > 0 {
		s += fmt.Sprintf(", %d columns", cols)
	}
	if tab != "" {
		s += ", tab " + tab
	}
	return s
}
