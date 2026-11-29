package about

import (
	"strings"
	"testing"

	rackward "github.com/Bestbow35/rackward"
)

const sample = `# Changelog
Intro.

## Unreleased
- work in progress

## v1.2.0 — 2026-12-20
### Added
- updates page

## [1.1.1] - 2026-12-10
- a fix

## v1.1.0 — 2026-12-01
- first
`

func TestParse(t *testing.T) {
	s := Parse(sample)
	if len(s) != 4 || s[0].Version != "" || s[1].Version != "1.2.0" || s[1].Date != "2026-12-20" ||
		s[2].Version != "1.1.1" || s[2].Date != "2026-12-10" || !strings.HasPrefix(s[1].Body, "### Added") {
		t.Fatalf("sections = %+v", s)
	}
	b := Between(s, "1.1.0", "v1.2.0")
	if len(b) != 2 || b[0].Version != "1.2.0" || b[1].Version != "1.1.1" {
		t.Errorf("between = %+v", b)
	}
	if Find(s, "v1.1.1") == nil || Find(s, "9.9.9") != nil {
		t.Error("find")
	}
}

func TestIsRelease(t *testing.T) {
	for v, want := range map[string]bool{"v1.0.0": true, "1.2.3": true, "dev": false, "v1.0.0-3-gabc123": false,
		"abc1234-dirty": false, "v1.0": false} {
		if IsRelease(v) != want {
			t.Errorf("IsRelease(%q) != %v", v, want)
		}
	}
}

// The embedded changelog parses and keeps an Unreleased section on top
// until a release is cut (the release workflow needs the tag's section).
func TestEmbeddedChangelog(t *testing.T) {
	s := Parse(rackward.Changelog)
	if len(s) == 0 {
		t.Fatal("CHANGELOG.md has no release sections")
	}
	for _, x := range s {
		if x.Body == "" {
			t.Errorf("section %q is empty", x.Version)
		}
	}
}
