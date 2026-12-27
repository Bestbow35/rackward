package sources

import (
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
)

// Every source kind with a collector must be addable in the app, with a
// category and a step-by-step guide (decision 0027). A new collector fails
// this test until it has its form (specs) and guide (guides.go).
func TestEveryKindHasAGuide(t *testing.T) {
	cats := map[string]bool{}
	for _, c := range Categories {
		cats[c.ID] = true
	}
	for _, kind := range collector.Kinds() {
		if _, ok := spec(kind); !ok {
			t.Errorf("%s: has a collector but no form in specs (sources.go)", kind)
			continue
		}
		g, ok := guides[kind]
		switch {
		case !ok:
			t.Errorf("%s: no guide in guides.go", kind)
		case !cats[g.Category]:
			t.Errorf("%s: category %q isn't one of Categories", kind, g.Category)
		case g.Adds == "":
			t.Errorf("%s: no \"Adds\" line (what the source gives you)", kind)
		case g.Short == "" || len(g.Short) > 60:
			t.Errorf("%s: \"Short\" is the picker's one line: up to 60 characters, not %d", kind, len(g.Short))
		case len(g.Guide.Needs) == 0 || len(g.Guide.Steps) < 2 || g.Guide.Doc == "":
			t.Errorf("%s: a guide needs Needs, at least 2 Steps and a Doc section", kind)
		}
		for _, m := range g.Guide.More {
			if m.Title == "" || len(m.Steps) == 0 || slices.ContainsFunc(m.Steps, func(s GuideStep) bool { return s.Text == "" }) {
				t.Errorf("%s: a further section needs a title and steps with text", kind)
			}
		}
		for i, s := range g.Guide.Steps {
			if s.Text == "" {
				t.Errorf("%s: step %d has no text", kind, i+1)
			}
		}
	}
	for kind := range guides {
		if !slices.ContainsFunc(specs, func(s KindSpec) bool { return s.Kind == kind }) {
			t.Errorf("guide for %q, which has no form in specs", kind)
		}
	}
	for _, k := range Kinds() {
		if k.Category == "" || len(k.Guide.Steps) == 0 {
			t.Errorf("Kinds() lost the guide of %s", k.Kind)
		}
	}
}
