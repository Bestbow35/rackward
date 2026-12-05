package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// EnvPrefix is the prefix for env-var overrides, e.g. RACKWARD_SERVER_LISTEN.
const EnvPrefix = "RACKWARD_"

// Result is a loaded config plus non-fatal warnings to log at startup.
type Result struct {
	Config   *Config
	Warnings []string
}

// Load reads and validates the config file at path using the process environment.
func Load(path string) (*Result, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- path is an operator-supplied flag
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return Parse(data, os.LookupEnv)
}

// Parse is Load without file I/O; lookup supplies environment variables.
func Parse(data []byte, lookup func(string) (string, bool)) (*Result, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	missing := map[string]bool{}
	expandNode(&root, lookup, missing)

	cfg := &Config{}
	if len(root.Content) > 0 { // empty file = all defaults
		expanded, err := yaml.Marshal(&root)
		if err != nil {
			return nil, fmt.Errorf("parse config: %w", err)
		}
		dec := yaml.NewDecoder(bytes.NewReader(expanded))
		dec.KnownFields(true)
		if err := dec.Decode(cfg); err != nil {
			return nil, fmt.Errorf("parse config: %w", err)
		}
	}

	cfg.applyDefaults()
	if err := overlayEnv(cfg, lookup); err != nil {
		return nil, err
	}
	cfg.applyLateDefaults()

	warnings, problems := cfg.validate()
	if len(problems) > 0 {
		return nil, &ValidationError{Problems: problems, MissingEnv: sortedKeys(missing)}
	}
	return &Result{Config: cfg, Warnings: warnings}, nil
}

// ValidationError lists every problem found, one per field.
type ValidationError struct {
	Problems   []string
	MissingEnv []string // ${VAR} references that were not set
}

func (e *ValidationError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "invalid config (%d problem", len(e.Problems))
	if len(e.Problems) != 1 {
		b.WriteString("s")
	}
	b.WriteString("):")
	for _, p := range e.Problems {
		b.WriteString("\n  - ")
		b.WriteString(p)
	}
	if len(e.MissingEnv) > 0 {
		b.WriteString("\nunset environment variables referenced by the config: ")
		b.WriteString(strings.Join(e.MissingEnv, ", "))
	}
	return b.String()
}

// IsValidation reports whether err is a *ValidationError.
func IsValidation(err error) bool {
	var v *ValidationError
	return errors.As(err, &v)
}

var envRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// expandNode replaces ${VAR} in every scalar value (not keys). Only the ${VAR}
// form is expanded, so literal '$' in values is left alone.
func expandNode(n *yaml.Node, lookup func(string) (string, bool), missing map[string]bool) {
	switch n.Kind {
	case yaml.DocumentNode, yaml.SequenceNode:
		for _, c := range n.Content {
			expandNode(c, lookup, missing)
		}
	case yaml.MappingNode:
		for i := 1; i < len(n.Content); i += 2 {
			expandNode(n.Content[i], lookup, missing)
		}
	case yaml.ScalarNode:
		if !strings.Contains(n.Value, "${") {
			return
		}
		n.Value = envRef.ReplaceAllStringFunc(n.Value, func(m string) string {
			name := envRef.FindStringSubmatch(m)[1]
			v, ok := lookup(name)
			if !ok || v == "" {
				missing[name] = true
			}
			return v
		})
		// An expanded value is always a string, never a YAML null/bool/number.
		n.Tag = "!!str"
		n.Style = yaml.DoubleQuotedStyle
	}
}

// overlayEnv applies RACKWARD_<SECTION>_<KEY> to scalar fields of the flat sections.
func overlayEnv(cfg *Config, lookup func(string) (string, bool)) error {
	sections := []struct {
		name string
		ptr  any
	}{
		{"server", &cfg.Server},
		{"storage", &cfg.Storage},
		{"log", &cfg.Log},
		{"schedule", &cfg.Schedule},
		{"retention", &cfg.Retention},
		{"faceplates", &cfg.Faceplates},
		{"services", &cfg.Services},
		{"logs", &cfg.Logs},
		{"metrics", &cfg.Metrics},
	}
	var problems []string
	for _, s := range sections {
		v := reflect.ValueOf(s.ptr).Elem()
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			key := strings.Split(t.Field(i).Tag.Get("yaml"), ",")[0]
			env := EnvPrefix + strings.ToUpper(s.name+"_"+key)
			raw, ok := lookup(env)
			if !ok {
				continue
			}
			if err := setScalar(v.Field(i), raw); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", env, err))
			}
		}
	}
	if len(problems) > 0 {
		return &ValidationError{Problems: problems}
	}
	return nil
}

var durationType = reflect.TypeOf(time.Duration(0))

func setScalar(f reflect.Value, raw string) error {
	switch {
	case f.Type() == durationType:
		d, err := time.ParseDuration(raw)
		if err != nil {
			return fmt.Errorf("not a duration (e.g. 30s, 5m): %q", raw)
		}
		f.SetInt(int64(d))
	case f.Kind() == reflect.String:
		f.SetString(raw)
	case f.Kind() == reflect.Pointer && f.Type().Elem().Kind() == reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("not a boolean: %q", raw)
		}
		f.Set(reflect.ValueOf(&b))
	case f.Kind() == reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("not a boolean: %q", raw)
		}
		f.SetBool(b)
	case f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.String:
		var items []string
		for _, it := range strings.Split(raw, ",") {
			if it = strings.TrimSpace(it); it != "" {
				items = append(items, it)
			}
		}
		f.Set(reflect.ValueOf(items))
	case f.Kind() == reflect.Int:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return fmt.Errorf("not an integer: %q", raw)
		}
		f.SetInt(int64(n))
	case f.Kind() == reflect.Pointer && f.Type().Elem().Kind() == reflect.Int:
		n, err := strconv.Atoi(raw)
		if err != nil {
			return fmt.Errorf("not an integer: %q", raw)
		}
		f.Set(reflect.ValueOf(&n))
	default:
		return fmt.Errorf("unsupported field type %s", f.Type())
	}
	return nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
