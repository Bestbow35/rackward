package homeimport

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/Bestbow35/rackward/internal/widgets"
)

// Suggestion is what a container's homepage.* labels say about its card (M36):
// shown in edit mode, applied only when the user asks. The docker collector
// keeps no label that carries a credential, so a widget's key is asked for.
type Suggestion struct {
	Name        string            `json:"name,omitempty"`
	Group       string            `json:"group,omitempty"`
	Icon        string            `json:"icon,omitempty"` // a bundled icon
	Description string            `json:"description,omitempty"`
	Href        string            `json:"href,omitempty"`
	Widgets     []SuggestedWidget `json:"widgets"`
}

// SuggestedWidget is a widget the labels name, as the widget editor starts it.
type SuggestedWidget struct {
	Type     string                `json:"type"`
	Slug     string                `json:"slug,omitempty"`
	Name     string                `json:"name,omitempty"`
	URL      string                `json:"url,omitempty"`
	Settings map[string]string     `json:"settings"`
	Fields   []widgets.FieldChoice `json:"fields"`
	Missing  []string              `json:"missing,omitempty"` // keys to type in
	Problem  string                `json:"problem,omitempty"`
}

var labelIndex = regexp.MustCompile(`^([A-Za-z0-9_]+)\[(\d+)\]$`)

// Suggest reads a container's homepage.* labels; nil when they say nothing.
// Labels for another Homepage instance (homepage.instance.<name>.…) are left out.
func Suggest(labels map[string]string, ex Existing) *Suggestion {
	root := &yaml.Node{Kind: yaml.MappingNode}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		path, ok := strings.CutPrefix(k, "homepage.")
		if !ok || strings.HasPrefix(path, "instance.") {
			continue
		}
		setPath(root, strings.Split(path, "."), labels[k])
	}
	s := &Suggestion{Widgets: []SuggestedWidget{}}
	p := &Plan{}
	var wnodes []*yaml.Node
	for _, e := range pairs(root) {
		switch e.k {
		case "name":
			s.Name = truncate(text(e.v), 80)
		case "group":
			s.Group = truncate(text(e.v), 40)
		case "description":
			s.Description = truncate(text(e.v), 200)
		case "href":
			if webURL(text(e.v)) {
				s.Href = text(e.v)
			}
		case "icon":
			s.Icon, _ = bundledIcon(text(e.v))
		case "widget":
			wnodes = append(wnodes, e.v)
		case "widgets":
			wnodes = append(wnodes, items(e.v)...)
		}
	}
	for _, wn := range wnodes {
		w := p.serviceWidget("labels", wn, ex, nil)
		sw := SuggestedWidget{Type: w.Type, Slug: w.Slug, Name: w.Name, URL: w.cfg.URL, Settings: w.cfg.Settings,
			Fields: w.cfg.Fields, Missing: w.Missing, Problem: w.Problem}
		if sw.Problem == "no url" {
			sw.Problem = ""
		}
		if sw.Settings == nil {
			sw.Settings = map[string]string{}
		}
		s.Widgets = append(s.Widgets, sw)
	}
	if s.Name == "" && s.Group == "" && s.Icon == "" && s.Description == "" && s.Href == "" && len(s.Widgets) == 0 {
		return nil
	}
	return s
}

// setPath sets a dotted label path (widgets[0].type) in a YAML tree, the way
// Homepage's shvl.set does.
func setPath(n *yaml.Node, parts []string, value string) {
	if len(parts) == 0 || len(parts) > 8 {
		return
	}
	key, idx := parts[0], -1
	if m := labelIndex.FindStringSubmatch(key); m != nil {
		key = m[1]
		idx, _ = strconv.Atoi(m[2])
		if idx > 16 {
			return
		}
	}
	child := field(n, key)
	if child == nil {
		kind := yaml.MappingNode
		if idx >= 0 {
			kind = yaml.SequenceNode
		} else if len(parts) == 1 {
			kind = yaml.ScalarNode
		}
		child = &yaml.Node{Kind: kind}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, child)
	}
	if idx >= 0 {
		if child.Kind != yaml.SequenceNode {
			return
		}
		for len(child.Content) <= idx {
			child.Content = append(child.Content, &yaml.Node{Kind: yaml.MappingNode})
		}
		child = child.Content[idx]
		if len(parts) == 1 {
			child.Kind, child.Value = yaml.ScalarNode, value
			return
		}
		setPath(child, parts[1:], value)
		return
	}
	if len(parts) == 1 {
		child.Kind, child.Value, child.Content = yaml.ScalarNode, value, nil
		return
	}
	if child.Kind != yaml.MappingNode {
		return
	}
	setPath(child, parts[1:], value)
}
