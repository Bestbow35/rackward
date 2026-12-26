package updates

import (
	"regexp"
	"slices"
	"strings"
)

// CVE is one known vulnerability of a product, with the versions it
// affects as NVD lists them.
type CVE struct {
	ID       string  `json:"id"`
	Severity string  `json:"severity,omitempty"` // CRITICAL | HIGH | MEDIUM | LOW
	Score    float64 `json:"score,omitempty"`    // CVSS base score
	Summary  string  `json:"summary,omitempty"`
	Ranges   []Range `json:"ranges"`
}

// Range is one vulnerable version or span: Version alone is one version
// ("8.4" also covers 8.4.x), else the Start/End bounds (any may be empty).
type Range struct {
	Version        string `json:"version,omitempty"`
	StartIncluding string `json:"start_including,omitempty"`
	StartExcluding string `json:"start_excluding,omitempty"`
	EndIncluding   string `json:"end_including,omitempty"`
	EndExcluding   string `json:"end_excluding,omitempty"`
}

// Affects reports whether version is in the range.
func (r Range) Affects(version string) bool {
	if r.Version != "" {
		if Compare(version, r.Version) == 0 {
			return true
		}
		// A version with two or more parts names a release line: "8.4" is
		// 8.4.x. A bare major ("7") is too broad to match its whole line.
		rp, vp := parts(r.Version), parts(version)
		return len(rp) >= 2 && len(vp) > len(rp) && slices.Equal(rp, vp[:len(rp)])
	}
	if r.StartIncluding == "" && r.StartExcluding == "" && r.EndIncluding == "" && r.EndExcluding == "" {
		return false // "every version": too vague to say this one
	}
	// NVD sometimes gives the day a service was fixed as the version: "before
	// 2020-06-15" says nothing about 1.43 (decision 0135).
	if !reDate.MatchString(version) {
		for _, b := range []string{r.StartIncluding, r.StartExcluding, r.EndIncluding, r.EndExcluding} {
			if reDate.MatchString(b) {
				return false
			}
		}
	}
	switch {
	case r.StartIncluding != "" && Compare(version, r.StartIncluding) < 0,
		r.StartExcluding != "" && Compare(version, r.StartExcluding) <= 0,
		r.EndIncluding != "" && Compare(version, r.EndIncluding) > 0,
		r.EndExcluding != "" && Compare(version, r.EndExcluding) >= 0:
		return false
	}
	return true
}

// reDate matches a whole date: "2020-06-15", "20200615".
var reDate = regexp.MustCompile(`^(19|20)\d\d-?[01]\d-?[0-3]\d$`)

// Fixed is the first version a range says is safe ("" if it doesn't).
func (r Range) Fixed() string { return r.EndExcluding }

// Affecting returns the CVEs that affect version, worst first, each with
// the version that fixes it when NVD says.
func Affecting(cves []CVE, version string) []Vuln {
	var out []Vuln
	for _, c := range cves {
		for _, r := range c.Ranges {
			if r.Affects(version) {
				out = append(out, Vuln{ID: c.ID, Severity: c.Severity, Score: c.Score, Summary: c.Summary, Fixed: r.Fixed()})
				break
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Vuln) int {
		if a.Score != b.Score {
			if a.Score > b.Score {
				return -1
			}
			return 1
		}
		return strings.Compare(b.ID, a.ID) // newer first
	})
	return out
}

// Vuln is a CVE that affects what runs.
type Vuln struct {
	ID       string  `json:"id"`
	Severity string  `json:"severity,omitempty"`
	Score    float64 `json:"score,omitempty"`
	Summary  string  `json:"summary,omitempty"`
	Fixed    string  `json:"fixed,omitempty"` // first fixed version, when known
}
