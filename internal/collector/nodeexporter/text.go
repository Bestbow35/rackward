package nodeexporter

import (
	"math"
	"strconv"
	"strings"
)

// sample is one line of Prometheus's text format: name{label="value",…} value.
type sample struct {
	name   string
	labels map[string]string
	v      float64
}

// page is every sample by name, in the order they came.
type page map[string][]sample

// readPage reads the lines it understands and skips the rest: a script that
// writes a broken line must not hide the machine.
func readPage(b []byte) page {
	p := page{}
	for line := range strings.Lines(string(b)) {
		if s, ok := readLine(strings.TrimSpace(line)); ok {
			p[s.name] = append(p[s.name], s)
		}
	}
	return p
}

func readLine(l string) (sample, bool) {
	if l == "" || l[0] == '#' {
		return sample{}, false
	}
	i := strings.IndexAny(l, "{ \t")
	if i <= 0 {
		return sample{}, false
	}
	s := sample{name: l[:i], labels: map[string]string{}}
	rest := l[i:]
	if rest[0] == '{' {
		var ok bool
		if rest, ok = readLabels(rest[1:], s.labels); !ok {
			return sample{}, false
		}
	}
	f := strings.Fields(rest) // the value, then perhaps a time
	if len(f) == 0 {
		return sample{}, false
	}
	v, err := strconv.ParseFloat(f[0], 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return sample{}, false
	}
	s.v = v
	return s, true
}

// readLabels reads up to the closing brace and returns what follows it.
func readLabels(s string, into map[string]string) (rest string, ok bool) {
	for {
		s = strings.TrimLeft(s, ", \t")
		if strings.HasPrefix(s, "}") {
			return s[1:], true
		}
		key, after, found := strings.Cut(s, "=")
		after = strings.TrimLeft(after, " \t")
		if !found || !strings.HasPrefix(after, `"`) {
			return "", false
		}
		var val strings.Builder
		i, closed := 1, false
		for ; i < len(after); i++ {
			c := after[i]
			if c == '"' {
				closed = true
				i++
				break
			}
			if c == '\\' && i+1 < len(after) {
				i++
				if c = after[i]; c == 'n' {
					c = '\n'
				}
			}
			val.WriteByte(c)
		}
		if !closed {
			return "", false
		}
		into[strings.TrimSpace(key)] = strings.TrimSpace(val.String())
		s = after[i:]
	}
}

// one is a metric's first value.
func (p page) one(name string) (float64, bool) {
	if s := p[name]; len(s) > 0 {
		return s[0].v, true
	}
	return 0, false
}

// info is the labels of a metric that carries only labels (value 1).
func (p page) info(name string) map[string]string {
	if s := p[name]; len(s) > 0 {
		return s[0].labels
	}
	return nil
}

// by gives a metric's values by the label named.
func (p page) by(name, label string) map[string]float64 {
	out := map[string]float64{}
	for _, s := range p[name] {
		out[s.labels[label]] = s.v
	}
	return out
}
