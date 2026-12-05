// Package metrics writes the Prometheus text exposition format (version 0.0.4)
// by hand (M28, decision 0056). It knows nothing about Rackward: a Set holds
// families of gauge samples and writes them out in the order the format asks
// for, so the output is the same for the same lab.
//
// The rules it keeps, so a scraper never has to guess:
//   - every family has # HELP and # TYPE before its first sample, and its
//     samples follow together;
//   - label values are escaped (\\, \" and \n), HELP text is escaped (\\, \n);
//   - every series (name + labels) appears once: a second one with the same
//     labels is dropped and counted (Duplicates), never written twice;
//   - names and label names are checked against the format's grammar when the
//     family is made, so a typo is a failing test and never a broken scrape;
//   - values that aren't numbers (NaN, ±Inf) are written the way the format
//     spells them, and a family with no samples is left out.
package metrics

import (
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// ContentType is what a scrape is answered with.
const ContentType = "text/plain; version=0.0.4; charset=utf-8"

var (
	metricName = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)
	labelName  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
)

// Label is one name="value" pair.
type Label struct{ Name, Value string }

type sample struct {
	labels []Label
	key    string // the sorted labels, for ordering and for telling duplicates apart
	value  float64
}

// Family is one metric name with its help text and samples.
type Family struct {
	name, help, typ string
	samples         []sample
	seen            map[string]bool
	set             *Set
}

// Set is the families of one scrape.
type Set struct {
	families []*Family
	byName   map[string]*Family
	dups     int
}

// New returns an empty set.
func New() *Set { return &Set{byName: map[string]*Family{}} }

// Gauge returns the family with this name, making it the first time. The name
// and the help text are fixed by the first call; a name that isn't valid, or
// that is reused as another type, panics: it is a programming error, found by
// the tests and never by a scrape.
func (s *Set) Gauge(name, help string) *Family { return s.family(name, help, "gauge") }

func (s *Set) family(name, help, typ string) *Family {
	if f := s.byName[name]; f != nil {
		if f.typ != typ {
			panic(fmt.Sprintf("metrics: %s is a %s, not a %s", name, f.typ, typ))
		}
		return f
	}
	if !metricName.MatchString(name) || strings.HasPrefix(name, "__") {
		panic(fmt.Sprintf("metrics: %q is not a valid metric name", name))
	}
	if help == "" {
		panic(fmt.Sprintf("metrics: %s has no help text", name))
	}
	f := &Family{name: name, help: help, typ: typ, seen: map[string]bool{}, set: s}
	s.families = append(s.families, f)
	s.byName[name] = f
	return f
}

// Add records one sample. labels are name, value pairs. A series that is
// already there is dropped (the first one wins) and counted in Duplicates.
func (f *Family) Add(value float64, labels ...string) {
	if len(labels)%2 != 0 {
		panic("metrics: " + f.name + ": labels come in name, value pairs")
	}
	ls := make([]Label, 0, len(labels)/2)
	for i := 0; i+1 < len(labels); i += 2 {
		n := labels[i]
		if !labelName.MatchString(n) || strings.HasPrefix(n, "__") {
			panic(fmt.Sprintf("metrics: %s: %q is not a valid label name", f.name, n))
		}
		ls = append(ls, Label{n, strings.ToValidUTF8(labels[i+1], "�")})
	}
	sort.SliceStable(ls, func(i, j int) bool { return ls[i].Name < ls[j].Name })
	for i := 1; i < len(ls); i++ {
		if ls[i].Name == ls[i-1].Name {
			panic(fmt.Sprintf("metrics: %s: label %q twice", f.name, ls[i].Name))
		}
	}
	var key strings.Builder
	for _, l := range ls {
		key.WriteString(l.Name)
		key.WriteByte(0)
		key.WriteString(l.Value)
		key.WriteByte(1)
	}
	if f.seen[key.String()] {
		f.set.dups++
		return
	}
	f.seen[key.String()] = true
	f.samples = append(f.samples, sample{labels: ls, key: key.String(), value: value})
}

// Bool is 1 for true and 0 for false.
func Bool(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// Duplicates counts the samples dropped because their series was already there.
func (s *Set) Duplicates() int { return s.dups }

// Series counts the samples that will be written.
func (s *Set) Series() int {
	n := 0
	for _, f := range s.families {
		n += len(f.samples)
	}
	return n
}

// Families counts the families that have a sample.
func (s *Set) Families() int {
	n := 0
	for _, f := range s.families {
		if len(f.samples) > 0 {
			n++
		}
	}
	return n
}

// WriteTo writes the set in the text format. Families are in name order and
// each family's samples in label order.
func (s *Set) WriteTo(w io.Writer) (int64, error) {
	var b strings.Builder
	fams := slices.Clone(s.families)
	sort.Slice(fams, func(i, j int) bool { return fams[i].name < fams[j].name })
	for _, f := range fams {
		if len(f.samples) == 0 {
			continue
		}
		b.WriteString("# HELP " + f.name + " " + escapeHelp(f.help) + "\n")
		b.WriteString("# TYPE " + f.name + " " + f.typ + "\n")
		ss := slices.Clone(f.samples)
		sort.SliceStable(ss, func(i, j int) bool { return ss[i].key < ss[j].key })
		for _, sm := range ss {
			b.WriteString(f.name)
			if len(sm.labels) > 0 {
				b.WriteByte('{')
				for i, l := range sm.labels {
					if i > 0 {
						b.WriteByte(',')
					}
					b.WriteString(l.Name + `="` + escapeValue(l.Value) + `"`)
				}
				b.WriteByte('}')
			}
			b.WriteByte(' ')
			b.WriteString(formatFloat(sm.value))
			b.WriteByte('\n')
		}
	}
	n, err := io.WriteString(w, b.String())
	return int64(n), err
}

func formatFloat(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

var (
	helpEscaper  = strings.NewReplacer(`\`, `\\`, "\n", `\n`)
	valueEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
)

func escapeHelp(s string) string  { return helpEscaper.Replace(s) }
func escapeValue(s string) string { return valueEscaper.Replace(s) }
