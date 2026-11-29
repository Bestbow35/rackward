// Package about is Rackward's own version story (M19, decision 0034): the
// changelog's releases, and what's new between two versions.
package about

import (
	"regexp"
	"strings"

	"github.com/Bestbow35/rackward/internal/updates"
)

// Section is one release in the changelog.
type Section struct {
	Version string `json:"version"`        // "1.2.0"; "" for Unreleased
	Date    string `json:"date,omitempty"` // "2026-12-01"
	Body    string `json:"body"`           // Markdown, without the heading
}

var reHeading = regexp.MustCompile(`^##\s+(?:\[?v?(\d+\.\d+\.\d+[^\]\s]*)\]?(?:\s*[—–-]+\s*(\d{4}-\d{2}-\d{2}))?|\[?Unreleased\]?)\s*$`)

// Parse splits a changelog into its release sections, newest first (the
// file's order).
func Parse(md string) []Section {
	var out []Section
	var cur *Section
	var body []string
	flush := func() {
		if cur != nil {
			cur.Body = strings.TrimSpace(strings.Join(body, "\n"))
			out = append(out, *cur)
		}
		body = nil
	}
	for _, line := range strings.Split(md, "\n") {
		if strings.HasPrefix(line, "## ") {
			if m := reHeading.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
				flush()
				cur = &Section{Version: m[1], Date: m[2]}
				continue
			}
		}
		if cur != nil {
			body = append(body, line)
		}
	}
	flush()
	return out
}

// IsRelease reports whether v is a release version ("v1.2.3", "1.2.3"),
// not a development build ("dev", "v1.2.3-4-gabc", "abc1234-dirty").
func IsRelease(v string) bool {
	return regexp.MustCompile(`^v?\d+\.\d+\.\d+$`).MatchString(strings.TrimSpace(v))
}

// Between returns the releases after from, up to and including to, newest
// first: what's new after upgrading from → to.
func Between(sections []Section, from, to string) []Section {
	var out []Section
	for _, s := range sections {
		if s.Version == "" {
			continue
		}
		if updates.Compare(s.Version, from) > 0 && updates.Compare(s.Version, to) <= 0 {
			out = append(out, s)
		}
	}
	return out
}

// Find returns the section for version v (nil if the changelog has none).
func Find(sections []Section, v string) *Section {
	for i := range sections {
		if sections[i].Version != "" && updates.Compare(sections[i].Version, v) == 0 {
			return &sections[i]
		}
	}
	return nil
}
