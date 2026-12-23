// Package fileflows reads the counts FileFlows prints on its own dashboard page
// (decision 0121). Pure: the media reader and the Home widget fetch the page.
package fileflows

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

// Counts are the four figures above the file list.
type Counts struct {
	Running  int `json:"running"`  // files a runner works on now
	Upcoming int `json:"upcoming"` // files waiting
	Finished int `json:"finished"`
	Failed   int `json:"failed"`
}

// A figure is an icon and a label that starts with a number: "10,406 Finished".
// The icon says which one it is, in any language.
var rePill = regexp.MustCompile(`<i class="frame-icon fa[a-z]* (fa-running|fa-clock|fa-check-circle|fa-times-circle)"[^>]*></i>\s*<span class="frame-label"[^>]*>\s*(\d[\d.,'’\s\x{a0}\x{202f}]*)`)

// ParsePage finds the counts in FileFlows' web page; nil unless all four are
// there (another version, or a sign-in page).
func ParsePage(page []byte) *Counts {
	s := string(page)
	if !strings.Contains(s, "<title>") || !strings.Contains(s, "FileFlows") {
		return nil
	}
	got := map[string]int{}
	for _, m := range rePill.FindAllStringSubmatch(html.UnescapeString(s), -1) {
		if _, had := got[m[1]]; had {
			continue
		}
		n, err := strconv.Atoi(strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, m[2]))
		if err != nil {
			return nil
		}
		got[m[1]] = n
	}
	if len(got) != 4 {
		return nil
	}
	return &Counts{Running: got["fa-running"], Upcoming: got["fa-clock"], Finished: got["fa-check-circle"], Failed: got["fa-times-circle"]}
}
