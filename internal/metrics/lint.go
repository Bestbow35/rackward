package metrics

import (
	"fmt"
	"strconv"
	"strings"
)

// Lint checks text against the exposition format's rules and returns what it
// breaks (none = clean): a final newline; # HELP then # TYPE before a family's
// first sample, each once; a family's samples together; valid names; label
// values closed and escaped only as \\, \" and \n; a value that is a number;
// every series once. It is what the tests hold /metrics to, and it reads the
// text as a scraper would, not through this package's own Set.
func Lint(text string) []string {
	var bad []string
	problem := func(n int, f string, a ...any) {
		bad = append(bad, fmt.Sprintf("line %d: "+f, append([]any{n}, a...)...))
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		bad = append(bad, "the text doesn't end with a newline")
	}
	if text == "" {
		return nil
	}
	var cur string // the family being written
	helped, typed := map[string]bool{}, map[string]bool{}
	closed := map[string]bool{} // families whose samples ended
	series := map[string]bool{}
	for i, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		n := i + 1
		switch {
		case line == "":
			problem(n, "an empty line")
		case strings.HasPrefix(line, "# HELP "):
			name, _, _ := strings.Cut(strings.TrimPrefix(line, "# HELP "), " ")
			switch {
			case !metricName.MatchString(name):
				problem(n, "HELP for %q, which is not a metric name", name)
			case helped[name]:
				problem(n, "HELP for %s twice", name)
			case closed[name]:
				problem(n, "%s comes back after another family", name)
			}
			helped[name] = true
			if cur != "" && cur != name {
				closed[cur] = true
			}
			cur = name
		case strings.HasPrefix(line, "# TYPE "):
			name, typ, _ := strings.Cut(strings.TrimPrefix(line, "# TYPE "), " ")
			switch {
			case name != cur || !helped[name]:
				problem(n, "TYPE for %s without its HELP just before", name)
			case typed[name]:
				problem(n, "TYPE for %s twice", name)
			case typ != "gauge" && typ != "counter" && typ != "untyped" && typ != "histogram" && typ != "summary":
				problem(n, "%s has the type %q", name, typ)
			}
			typed[name] = true
		case strings.HasPrefix(line, "#"):
			problem(n, "a comment that isn't HELP or TYPE")
		default:
			name, labels, value, err := parseSample(line)
			if err != nil {
				problem(n, "%v", err)
				continue
			}
			if name != cur || !typed[name] {
				problem(n, "sample of %s outside its family (HELP and TYPE first, samples together)", name)
			}
			if v, err := strconv.ParseFloat(value, 64); err != nil && value != "NaN" && value != "+Inf" && value != "-Inf" {
				problem(n, "value %q is not a number", value)
			} else {
				_ = v
			}
			key := name + "{" + labels + "}"
			if series[key] {
				problem(n, "series %s appears twice", key)
			}
			series[key] = true
		}
	}
	for name := range helped {
		if !typed[name] {
			bad = append(bad, "HELP for "+name+" without a TYPE")
		}
	}
	return bad
}

// parseSample splits `name{a="1",b="2"} value`, checking the label syntax. The
// labels come back as they were written, for telling series apart.
func parseSample(line string) (name, labels, value string, err error) {
	rest := line
	i := strings.IndexAny(rest, "{ ")
	if i < 0 {
		return "", "", "", fmt.Errorf("a sample without a value: %q", line)
	}
	name, rest = rest[:i], rest[i:]
	if !metricName.MatchString(name) {
		return "", "", "", fmt.Errorf("%q is not a metric name", name)
	}
	if strings.HasPrefix(rest, "{") {
		end, err := labelEnd(rest)
		if err != nil {
			return "", "", "", fmt.Errorf("%s: %w", name, err)
		}
		labels, rest = rest[1:end], rest[end+1:]
	}
	if !strings.HasPrefix(rest, " ") || strings.Count(rest, " ") != 1 {
		return "", "", "", fmt.Errorf("%s: expected one space and a value, got %q", name, rest)
	}
	return name, labels, rest[1:], nil
}

// labelEnd returns the index of the } that closes the label set starting at s[0].
func labelEnd(s string) (int, error) {
	i := 1
	seen := map[string]bool{}
	for {
		if i < len(s) && s[i] == '}' {
			return i, nil
		}
		eq := strings.IndexByte(s[i:], '=')
		if eq < 0 {
			return 0, fmt.Errorf("a label without =")
		}
		n := s[i : i+eq]
		if !labelName.MatchString(n) {
			return 0, fmt.Errorf("%q is not a label name", n)
		}
		if seen[n] {
			return 0, fmt.Errorf("label %s twice", n)
		}
		seen[n] = true
		i += eq + 1
		if i >= len(s) || s[i] != '"' {
			return 0, fmt.Errorf("label %s: the value isn't quoted", n)
		}
		i++
		for {
			if i >= len(s) {
				return 0, fmt.Errorf("label %s: the value never closes", n)
			}
			switch s[i] {
			case '"':
				i++
			case '\\':
				if i+1 >= len(s) || (s[i+1] != '\\' && s[i+1] != '"' && s[i+1] != 'n') {
					return 0, fmt.Errorf("label %s: a backslash that isn't \\\\, \\\" or \\n", n)
				}
				i += 2
				continue
			default:
				i++
				continue
			}
			break
		}
		if i < len(s) && s[i] == ',' {
			i++
		}
	}
}
