package metrics

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func render(t *testing.T, s *Set) string {
	t.Helper()
	var b bytes.Buffer
	if _, err := s.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestFormat(t *testing.T) {
	s := New()
	b := s.Gauge("zz_last", "Sorted after the rest.")
	b.Add(1)
	up := s.Gauge("app_up", "Is it up.\nSecond line with a \\ in it.")
	up.Add(0, "name", "b", "id", "2")
	up.Add(1, "name", "a", "id", "1")
	s.Gauge("app_empty", "Never given a sample.")
	got := render(t, s)
	want := `# HELP app_up Is it up.\nSecond line with a \\ in it.
# TYPE app_up gauge
app_up{id="1",name="a"} 1
app_up{id="2",name="b"} 0
# HELP zz_last Sorted after the rest.
# TYPE zz_last gauge
zz_last 1
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if s.Series() != 3 || s.Families() != 2 {
		t.Errorf("series %d, families %d", s.Series(), s.Families())
	}
}

func TestLabelEscapingAndUTF8(t *testing.T) {
	s := New()
	s.Gauge("x", "x").Add(2.5, "v", "a\"b\\c\nd", "u", "ok\xffbad")
	got := render(t, s)
	if !strings.Contains(got, `u="ok`+"�"+`bad"`) || !strings.Contains(got, `v="a\"b\\c\nd"`) {
		t.Errorf("escaping: %q", got)
	}
	if strings.Count(got, "\n") != 3 {
		t.Errorf("a raw newline got into a label value: %q", got)
	}
}

func TestDuplicatesAreWrittenOnce(t *testing.T) {
	s := New()
	f := s.Gauge("d", "d")
	f.Add(1, "a", "1", "b", "2")
	f.Add(0, "b", "2", "a", "1") // the same series, labels in another order
	f.Add(1, "a", "1", "b", "3")
	if s.Duplicates() != 1 || s.Series() != 2 {
		t.Errorf("duplicates %d, series %d", s.Duplicates(), s.Series())
	}
	if got := render(t, s); strings.Count(got, `d{a="1",b="2"}`) != 1 || !strings.Contains(got, `d{a="1",b="2"} 1`) {
		t.Errorf("the first one must win: %s", got)
	}
}

func TestSpecialValues(t *testing.T) {
	s := New()
	f := s.Gauge("v", "v")
	f.Add(math.NaN(), "k", "nan")
	f.Add(math.Inf(1), "k", "inf")
	f.Add(math.Inf(-1), "k", "ninf")
	f.Add(1e21, "k", "big")
	f.Add(0.25, "k", "frac")
	got := render(t, s)
	for _, w := range []string{`v{k="nan"} NaN`, `v{k="inf"} +Inf`, `v{k="ninf"} -Inf`, `v{k="big"} 1e+21`, `v{k="frac"} 0.25`} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in\n%s", w, got)
		}
	}
}

func TestBadNamesPanic(t *testing.T) {
	for name, fn := range map[string]func(){
		"metric name":   func() { New().Gauge("1bad", "h") },
		"reserved name": func() { New().Gauge("__x", "h") },
		"no help":       func() { New().Gauge("ok", "") },
		"label name":    func() { New().Gauge("ok", "h").Add(1, "bad-name", "v") },
		"reserved":      func() { New().Gauge("ok", "h").Add(1, "__x", "v") },
		"odd labels": func() {
			odd := strings.Fields("a") // not a constant, so the linter leaves the odd count alone
			New().Gauge("ok", "h").Add(1, odd...)
		},
		"label twice": func() { New().Gauge("ok", "h").Add(1, "a", "1", "a", "2") },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", name)
				}
			}()
			fn()
		}()
	}
}

func TestSameFamilyTwice(t *testing.T) {
	s := New()
	s.Gauge("g", "h").Add(1, "a", "1")
	s.Gauge("g", "ignored").Add(1, "a", "2")
	if got := render(t, s); strings.Count(got, "# TYPE g gauge") != 1 || strings.Count(got, "g{") != 2 {
		t.Errorf("one family expected:\n%s", got)
	}
}

func TestLintAcceptsWhatTheSetWrites(t *testing.T) {
	s := New()
	f := s.Gauge("a_b", "Help with \\ and\nnewline.")
	f.Add(1, "x", "q\"uote\\back\nline", "y", "plain")
	f.Add(math.NaN(), "x", "other")
	s.Gauge("c", "c").Add(3)
	if bad := Lint(render(t, s)); len(bad) != 0 {
		t.Errorf("lint: %v", bad)
	}
	if bad := Lint(""); len(bad) != 0 {
		t.Errorf("empty text: %v", bad)
	}
}

func TestLintCatchesWhatBreaksAScrape(t *testing.T) {
	for name, text := range map[string]string{
		"no newline":        "# HELP a h\n# TYPE a gauge\na 1",
		"sample first":      "a 1\n# HELP a h\n# TYPE a gauge\n",
		"no type":           "# HELP a h\na 1\n",
		"type before help":  "# TYPE a gauge\n# HELP a h\na 1\n",
		"help twice":        "# HELP a h\n# TYPE a gauge\na 1\n# HELP a h\n",
		"interleaved":       "# HELP a h\n# TYPE a gauge\na{k=\"1\"} 1\n# HELP b h\n# TYPE b gauge\nb 1\na{k=\"2\"} 1\n",
		"duplicate series":  "# HELP a h\n# TYPE a gauge\na{k=\"1\"} 1\na{k=\"1\"} 2\n",
		"bad escape":        "# HELP a h\n# TYPE a gauge\na{k=\"\\t\"} 1\n",
		"unclosed value":    "# HELP a h\n# TYPE a gauge\na{k=\"1} 1\n",
		"unquoted value":    "# HELP a h\n# TYPE a gauge\na{k=1} 1\n",
		"not a number":      "# HELP a h\n# TYPE a gauge\na twelve\n",
		"bad metric name":   "# HELP 1a h\n# TYPE 1a gauge\n",
		"label name":        "# HELP a h\n# TYPE a gauge\na{k-1=\"1\"} 1\n",
		"a stray comment":   "# nope\n",
		"two spaces":        "# HELP a h\n# TYPE a gauge\na  1\n",
		"sample without it": "# HELP a h\n# TYPE a gauge\nb 1\n",
	} {
		if len(Lint(text)) == 0 {
			t.Errorf("%s: lint found nothing wrong with %q", name, text)
		}
	}
}
