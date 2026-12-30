package ilo

import (
	"html"
	"regexp"
	"strings"
)

// tag is an element of an iLO's answer. The answer is several XML documents
// one after the other, and not always valid XML: some firmware closes the root
// at once, leaves quotes in values, or writes drives as
// `<Drive Bay: "1"; status: "Ok"; uid led: "Off">`. So the tags are read one by
// one, and what doesn't look like a tag is left out.
type tag struct {
	name string
	attr map[string]string
	kids []*tag
}

var (
	reTag   = regexp.MustCompile(`<(/?)([A-Za-z_][A-Za-z0-9_]*)((?:\s+[A-Za-z_][A-Za-z0-9_]*\s*=\s*(?:"[^"<]*"|'[^'<]*'))*)\s*(/?)>`)
	reAttr  = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(?:"([^"<]*)"|'([^'<]*)')`)
	reDrive = regexp.MustCompile(`<Drive Bay: "([^"]*)"; status: "([^"]*)"; uid led: "[^"]*">`)
	rePlane = regexp.MustCompile(`<Backplane firmware version="[^"]*", enclosure addr="([^"]*)"/>`)
	reRoot  = regexp.MustCompile(`<RIBCL VERSION="[^"]*"\s*/>`)
)

// parseTags reads an answer into one tree. Names are upper case.
func parseTags(b []byte) *tag {
	s := reRoot.ReplaceAllString(string(b), "")
	s = rePlane.ReplaceAllString(s, `<ENCLOSURE_ADDR VALUE="$1"/>`)
	s = reDrive.ReplaceAllString(s, `<DRIVE_BAY VALUE="$1"/><STATUS VALUE="$2"/>`)
	root := &tag{}
	open := []*tag{root}
	for _, m := range reTag.FindAllStringSubmatch(s, -1) {
		name := strings.ToUpper(m[2])
		if m[1] != "" {
			for i := len(open) - 1; i > 0; i-- {
				if open[i].name == name {
					open = open[:i]
					break
				}
			}
			continue
		}
		t := &tag{name: name, attr: map[string]string{}}
		for _, a := range reAttr.FindAllStringSubmatch(m[3], -1) {
			t.attr[strings.ToUpper(a[1])] = strings.TrimSpace(html.UnescapeString(a[2] + a[3]))
		}
		p := open[len(open)-1]
		p.kids = append(p.kids, t)
		if m[4] == "" && len(open) < 40 {
			open = append(open, t)
		}
	}
	return root
}

// all lists the elements of that name, at any depth.
func (t *tag) all(name string) []*tag {
	var out []*tag
	for _, k := range t.kids {
		if k.name == name {
			out = append(out, k)
		}
		out = append(out, k.all(name)...)
	}
	return out
}

func (t *tag) first(name string) *tag {
	if l := t.all(name); len(l) > 0 {
		return l[0]
	}
	return &tag{}
}

// val is the VALUE of the first child with one of these names; "N/A" is none.
func (t *tag) val(names ...string) string {
	for _, n := range names {
		for _, k := range t.kids {
			if v := k.attr["VALUE"]; k.name == n && v != "" && !strings.EqualFold(v, "N/A") {
				return v
			}
		}
	}
	return ""
}
