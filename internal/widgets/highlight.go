package widgets

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Highlight colours a block good, warning or danger (owner, 2026-12-08). Its
// shape is Homepage's `highlight` for one field, so M36's import carries it
// over: numeric rules first, then text rules; the first that matches wins.
type Highlight struct {
	Numeric   []NumRule `json:"numeric,omitempty"`
	String    []StrRule `json:"string,omitempty"`
	ValueOnly bool      `json:"valueOnly,omitempty"`
}

// Levels.
const (
	LevelGood   = "good"
	LevelWarn   = "warn"
	LevelDanger = "danger"
)

// NumRule is a numeric rule: when is gt, gte, lt, lte, eq, ne (Value), or
// between / outside (Min, Max).
type NumRule struct {
	Level  string   `json:"level"`
	When   string   `json:"when"`
	Value  *float64 `json:"value,omitempty"`
	Min    *float64 `json:"min,omitempty"`
	Max    *float64 `json:"max,omitempty"`
	Negate bool     `json:"negate,omitempty"`
}

// StrRule is a text rule: when is equals, includes, startsWith, endsWith or regex.
type StrRule struct {
	Level         string `json:"level"`
	When          string `json:"when"`
	Value         string `json:"value"`
	CaseSensitive bool   `json:"caseSensitive,omitempty"`
	Negate        bool   `json:"negate,omitempty"`
}

var numOps = []string{"gt", "gte", "lt", "lte", "eq", "ne", "between", "outside"}
var strOps = []string{"equals", "includes", "startsWith", "endsWith", "regex"}

// Check reports a rule that can never work.
func (h *Highlight) Check() error {
	if h == nil {
		return nil
	}
	if len(h.Numeric)+len(h.String) > 12 {
		return fmt.Errorf("at most 12 colour rules per field")
	}
	lvl := func(l string) error {
		if l != LevelGood && l != LevelWarn && l != LevelDanger {
			return fmt.Errorf("colour %q: use good, warn or danger", l)
		}
		return nil
	}
	for _, r := range h.Numeric {
		if err := lvl(r.Level); err != nil {
			return err
		}
		switch r.When {
		case "gt", "gte", "lt", "lte", "eq", "ne":
			if r.Value == nil {
				return fmt.Errorf("a %q rule needs a number", r.When)
			}
		case "between", "outside":
			if r.Min == nil && r.Max == nil {
				return fmt.Errorf("a %q rule needs a lower or an upper bound", r.When)
			}
		default:
			return fmt.Errorf("unknown comparison %q (use one of %s)", r.When, strings.Join(numOps, ", "))
		}
	}
	for _, r := range h.String {
		if err := lvl(r.Level); err != nil {
			return err
		}
		switch r.When {
		case "equals", "includes", "startsWith", "endsWith":
		case "regex":
			if len(r.Value) > 200 {
				return fmt.Errorf("a pattern longer than 200 characters")
			}
			if _, err := regexp.Compile(r.Value); err != nil {
				return fmt.Errorf("pattern %q: %w", r.Value, err)
			}
		default:
			return fmt.Errorf("unknown text match %q (use one of %s)", r.When, strings.Join(strOps, ", "))
		}
	}
	return nil
}

// Level is the colour a value gets: "" when no rule matches.
func (h *Highlight) Level(v any) string {
	if h == nil {
		return ""
	}
	if f, ok := numeric(v); ok {
		for _, r := range h.Numeric {
			if r.match(f) {
				return r.Level
			}
		}
	}
	var s string
	switch x := v.(type) {
	case string:
		s = x
	case float64:
		s = strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		s = strconv.FormatBool(x)
	default:
		return ""
	}
	for _, r := range h.String {
		if r.match(s) {
			return r.Level
		}
	}
	return ""
}

// numeric reads a value as a number: a number, or text that is one
// ("12 / 20" is not: Homepage's coercion takes a lone number only).
func numeric(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(x), "%")), 64)
		return f, err == nil
	}
	return 0, false
}

func (r NumRule) match(f float64) bool {
	var ok bool
	switch r.When {
	case "gt", "gte", "lt", "lte", "eq", "ne":
		if r.Value == nil {
			return false
		}
		t := *r.Value
		ok = map[string]bool{"gt": f > t, "gte": f >= t, "lt": f < t, "lte": f <= t, "eq": f == t, "ne": f != t}[r.When]
	case "between", "outside":
		if r.Min == nil && r.Max == nil {
			return false
		}
		lo, hi := math.Inf(-1), math.Inf(1)
		if r.Min != nil {
			lo = *r.Min
		}
		if r.Max != nil {
			hi = *r.Max
		}
		ok = f >= lo && f <= hi
		if r.When == "outside" {
			ok = f < lo || f > hi
		}
	default:
		return false
	}
	return ok != r.Negate
}

func (r StrRule) match(s string) bool {
	var ok bool
	a, b := s, r.Value
	if !r.CaseSensitive {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	switch r.When {
	case "equals":
		ok = a == b
	case "includes":
		ok = strings.Contains(a, b)
	case "startsWith":
		ok = strings.HasPrefix(a, b)
	case "endsWith":
		ok = strings.HasSuffix(a, b)
	case "regex":
		pat := r.Value
		if !r.CaseSensitive {
			pat = "(?i)" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return false
		}
		ok = re.MatchString(s)
	default:
		return false
	}
	return ok != r.Negate
}
