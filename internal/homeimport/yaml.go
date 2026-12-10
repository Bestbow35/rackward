package homeimport

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// varRef is a Homepage placeholder: {{HOMEPAGE_VAR_NAME}} or {{HOMEPAGE_FILE_NAME}}.
var varRef = regexp.MustCompile(`\{\{\s*(HOMEPAGE_(VAR|FILE)_[A-Za-z0-9_]+)\s*\}\}`)

// maxFile caps one pasted or uploaded file.
const maxFile = 1 << 20

// parse reads one file into its document's root node (nil for an empty file).
func parse(name, text string) (*yaml.Node, error) {
	if len(text) > maxFile {
		return nil, fmt.Errorf("%s is larger than 1 MiB", name)
	}
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, nil
	}
	return deref(doc.Content[0]), nil
}

// deref follows an alias (*name) to the node it names.
func deref(n *yaml.Node) *yaml.Node {
	for i := 0; n != nil && n.Kind == yaml.AliasNode && i < 8; i++ {
		n = n.Alias
	}
	return n
}

// substitute replaces placeholders inside every scalar of n with vals, and
// records each placeholder it meets in seen (name → file). Values go into
// scalars after parsing, so a value can't change the YAML's structure.
func substitute(n *yaml.Node, vals map[string]string, seen map[string]bool) {
	if n == nil {
		return
	}
	if n.Kind == yaml.ScalarNode {
		n.Value = varRef.ReplaceAllStringFunc(n.Value, func(m string) string {
			sub := varRef.FindStringSubmatch(m)
			seen[sub[1]] = sub[2] == "FILE"
			if v, ok := vals[sub[1]]; ok && v != "" {
				if sub[2] == "FILE" {
					v = strings.TrimRight(v, "\r\n") // a secrets file ends with a newline
				}
				return v
			}
			return m
		})
		return
	}
	for _, c := range n.Content {
		substitute(c, vals, seen)
	}
}

// unresolved: s still holds a placeholder (no value was given).
func unresolved(s string) bool { return varRef.MatchString(s) }

// kv is one key and value of a mapping, in the file's order.
type kv struct {
	k string
	v *yaml.Node
}

// pairs returns a mapping's entries in order (nil for anything else). A
// merge key (<<) is expanded.
func pairs(n *yaml.Node) []kv {
	n = deref(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	var out []kv
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], deref(n.Content[i+1])
		if k.Value == "<<" {
			out = append(out, pairs(v)...)
			continue
		}
		out = append(out, kv{k.Value, v})
	}
	return out
}

// items returns a sequence's items (nil for anything else).
func items(n *yaml.Node) []*yaml.Node {
	n = deref(n)
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	out := make([]*yaml.Node, 0, len(n.Content))
	for _, c := range n.Content {
		out = append(out, deref(c))
	}
	return out
}

// single reads a one-key mapping ({Name: value}), as Homepage's lists hold.
func single(n *yaml.Node) (string, *yaml.Node, bool) {
	p := pairs(n)
	if len(p) != 1 {
		return "", nil, false
	}
	return p[0].k, p[0].v, true
}

// text reads a scalar as text ("" for anything else).
func text(n *yaml.Node) string {
	n = deref(n)
	if n == nil || n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
		return ""
	}
	return strings.TrimSpace(n.Value)
}

// texts reads a scalar or a list of scalars (Homepage takes either for
// disks, providers and watch lists). A JSON-looking string list
// ('["a","b"]', as a Docker label holds) is read too.
func texts(n *yaml.Node) []string {
	n = deref(n)
	if n == nil {
		return nil
	}
	if n.Kind == yaml.SequenceNode {
		var out []string
		for _, c := range items(n) {
			if s := text(c); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return splitList(text(n))
}

// splitList reads "a, b" or '["a","b"]' as a list.
func splitList(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		s = strings.TrimSuffix(strings.TrimPrefix(s, "["), "]")
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.Trim(strings.TrimSpace(p), `"'`)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// boolOf reads a YAML boolean (or "true"/"false" text, as labels hold).
func boolOf(n *yaml.Node) (bool, bool) {
	b, err := strconv.ParseBool(strings.ToLower(text(n)))
	return b, err == nil
}

// intOf reads a number.
func intOf(n *yaml.Node) (int, bool) {
	f, err := strconv.ParseFloat(text(n), 64)
	return int(f), err == nil
}

// plain turns a node into plain Go values (for JSON: highlight rules, date formats).
func plain(n *yaml.Node) any {
	var v any
	if n == nil || n.Decode(&v) != nil {
		return nil
	}
	return v
}
