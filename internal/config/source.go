package config

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// OneCollector builds a config holding a single collector entry of kind,
// from fields typed into the UI (decision 0015). Values are used as given:
// no ${ENV} expansion (a UI value must not be able to pull another secret
// out of the environment). Defaults are applied and the entry is validated
// with the same rules as config.yaml; problems name the field only.
func OneCollector(kind string, fields map[string]any) (*Config, []FieldProblem, []FieldProblem, error) {
	doc := map[string]any{"collectors": map[string]any{kind: []any{fields}}}
	b, err := yaml.Marshal(doc)
	if err != nil {
		return nil, nil, nil, err
	}
	var c Config
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, nil, nil, fmt.Errorf("unknown or mistyped field: %w", err)
	}
	c.applyDefaults()
	v := &validator{}
	c.validateCollectors(v)
	prefix := fmt.Sprintf("collectors.%s[0]", kind)
	conv := func(in []string) []FieldProblem {
		var out []FieldProblem
		for _, p := range in {
			path, msg, _ := strings.Cut(p, ": ")
			field := strings.TrimPrefix(strings.TrimPrefix(path, prefix), ".")
			out = append(out, FieldProblem{Field: field, Message: msg})
		}
		return out
	}
	return &c, conv(v.problems), conv(v.warnings), nil
}
