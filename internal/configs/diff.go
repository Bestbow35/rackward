package configs

import (
	"strings"
)

// Op is what happened to a line.
type Op byte

// Line operations.
const (
	Same    Op = '='
	Removed Op = '-'
	Added   Op = '+'
)

// Edit is one line of a diff: A and B are 1-based line numbers in the old
// and new text (0 when the line isn't in that side).
type Edit struct {
	Op   Op
	A, B int
	Text string
}

// maxEdits bounds the diff's work: past this many differing lines the two
// texts are shown as all removed / all added.
const maxEdits = 2000

// SplitLines splits text into lines without their newline.
func SplitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// Lines diffs two texts line by line (Myers' algorithm), common prefix and
// suffix trimmed first.
func Lines(a, b string) []Edit {
	x, y := SplitLines(a), SplitLines(b)
	pre := 0
	for pre < len(x) && pre < len(y) && x[pre] == y[pre] {
		pre++
	}
	suf := 0
	for suf < len(x)-pre && suf < len(y)-pre && x[len(x)-1-suf] == y[len(y)-1-suf] {
		suf++
	}
	var out []Edit
	for i := range pre {
		out = append(out, Edit{Same, i + 1, i + 1, x[i]})
	}
	mid := myers(x[pre:len(x)-suf], y[pre:len(y)-suf])
	for _, e := range mid {
		if e.A > 0 {
			e.A += pre
		}
		if e.B > 0 {
			e.B += pre
		}
		out = append(out, e)
	}
	for i := range suf {
		ai, bi := len(x)-suf+i, len(y)-suf+i
		out = append(out, Edit{Same, ai + 1, bi + 1, x[ai]})
	}
	return out
}

func myers(x, y []string) []Edit {
	n, m := len(x), len(y)
	all := func() []Edit {
		var out []Edit
		for i, l := range x {
			out = append(out, Edit{Removed, i + 1, 0, l})
		}
		for j, l := range y {
			out = append(out, Edit{Added, 0, j + 1, l})
		}
		return out
	}
	if n == 0 || m == 0 {
		return all()
	}
	maxD := n + m
	if maxD > maxEdits {
		maxD = maxEdits
	}
	off := maxD
	v := make([]int, 2*maxD+2)
	// trace[d] is v[off-d .. off+d] before step d (all step d reads).
	var trace [][]int
	found := false
	for d := 0; d <= maxD && !found; d++ {
		lo, hi := max(0, off-d-1), min(len(v), off+d+2)
		trace = append(trace, append([]int(nil), v[lo:hi]...))
		for k := -d; k <= d; k += 2 {
			var i int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				i = v[off+k+1]
			} else {
				i = v[off+k-1] + 1
			}
			j := i - k
			for i < n && j < m && x[i] == y[j] {
				i++
				j++
			}
			v[off+k] = i
			if i >= n && j >= m {
				found = true
				break
			}
		}
	}
	if !found {
		return all()
	}
	// Walk back through the trace.
	var rev []Edit
	i, j := n, m
	for d := len(trace) - 1; d >= 0; d-- {
		lo := max(0, off-d-1)
		at := func(k int) int { return trace[d][off+k-lo] }
		k := i - j
		var pk int
		if k == -d || (k != d && at(k-1) < at(k+1)) {
			pk = k + 1
		} else {
			pk = k - 1
		}
		pi := at(pk)
		pj := pi - pk
		for i > pi && j > pj {
			i--
			j--
			rev = append(rev, Edit{Same, i + 1, j + 1, x[i]})
		}
		if d > 0 {
			if i == pi {
				j--
				rev = append(rev, Edit{Added, 0, j + 1, y[j]})
			} else {
				i--
				rev = append(rev, Edit{Removed, i + 1, 0, x[i]})
			}
		}
		i, j = pi, pj
	}
	out := make([]Edit, len(rev))
	for k := range rev {
		out[k] = rev[len(rev)-1-k]
	}
	return regroup(out)
}

// regroup puts each run of changes as all its removals, then all its
// additions (reads better side by side).
func regroup(es []Edit) []Edit {
	out := make([]Edit, 0, len(es))
	for i := 0; i < len(es); {
		if es[i].Op == Same {
			out = append(out, es[i])
			i++
			continue
		}
		j := i
		for j < len(es) && es[j].Op != Same {
			j++
		}
		for _, e := range es[i:j] {
			if e.Op == Removed {
				out = append(out, e)
			}
		}
		for _, e := range es[i:j] {
			if e.Op == Added {
				out = append(out, e)
			}
		}
		i = j
	}
	return out
}

// Stat counts the lines added and removed.
func Stat(es []Edit) (added, removed int) {
	for _, e := range es {
		switch e.Op {
		case Added:
			added++
		case Removed:
			removed++
		}
	}
	return
}

// Cell is one side of a side-by-side row.
type Cell struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}

// Row is one row of a side-by-side diff. Kind is "same", "changed",
// "removed", "added", or "skip" (Skip unchanged lines left out).
type Row struct {
	Kind  string `json:"kind"`
	Left  *Cell  `json:"left,omitempty"`
	Right *Cell  `json:"right,omitempty"`
	Skip  int    `json:"skip,omitempty"`
}

// SideBySide lays a diff out in rows: a run of removals next to the run of
// additions that replaced it, and only context lines of unchanged text
// around each change (context < 0 keeps every line).
func SideBySide(es []Edit, context int) []Row {
	var rows []Row
	for i := 0; i < len(es); {
		if es[i].Op == Same {
			rows = append(rows, Row{Kind: "same", Left: &Cell{es[i].A, es[i].Text}, Right: &Cell{es[i].B, es[i].Text}})
			i++
			continue
		}
		var rm, ad []Edit
		for i < len(es) && es[i].Op == Removed {
			rm = append(rm, es[i])
			i++
		}
		for i < len(es) && es[i].Op == Added {
			ad = append(ad, es[i])
			i++
		}
		for k := 0; k < len(rm) || k < len(ad); k++ {
			r := Row{}
			if k < len(rm) {
				r.Left = &Cell{rm[k].A, rm[k].Text}
			}
			if k < len(ad) {
				r.Right = &Cell{ad[k].B, ad[k].Text}
			}
			switch {
			case r.Left != nil && r.Right != nil:
				r.Kind = "changed"
			case r.Left != nil:
				r.Kind = "removed"
			default:
				r.Kind = "added"
			}
			rows = append(rows, r)
		}
	}
	if context < 0 {
		return rows
	}
	keep := make([]bool, len(rows))
	for i, r := range rows {
		if r.Kind == "same" {
			continue
		}
		for j := max(0, i-context); j <= min(len(rows)-1, i+context); j++ {
			keep[j] = true
		}
	}
	var out []Row
	for i := 0; i < len(rows); {
		if keep[i] {
			out = append(out, rows[i])
			i++
			continue
		}
		j := i
		for j < len(rows) && !keep[j] {
			j++
		}
		out = append(out, Row{Kind: "skip", Skip: j - i})
		i = j
	}
	return out
}

// Sections names the parts of a config a diff touches, in order, from the
// format's section headers: "[link.b]" (ini), "/ip address" (routeros),
// "config interface 'lan'" (uci), the key (kv). Nil for formats without
// sections (xml, json).
func Sections(format, a, b string, es []Edit) []string {
	head := header(format)
	if head == nil {
		return nil
	}
	sectionAt := func(lines []string) []string {
		out := make([]string, len(lines))
		cur := ""
		for i, l := range lines {
			if h, ok := head(l); ok {
				cur = h
			}
			out[i] = cur
		}
		return out
	}
	sa, sb := sectionAt(SplitLines(a)), sectionAt(SplitLines(b))
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, e := range es {
		switch e.Op {
		case Removed:
			add(sa[e.A-1])
		case Added:
			add(sb[e.B-1])
		}
	}
	return out
}

func header(format string) func(string) (string, bool) {
	switch format {
	case "ini":
		return func(l string) (string, bool) {
			if strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") {
				return strings.Trim(l, "[]"), true
			}
			return "", false
		}
	case "routeros":
		return func(l string) (string, bool) {
			if strings.HasPrefix(l, "/") {
				return l, true
			}
			return "", false
		}
	case "uci":
		return func(l string) (string, bool) {
			if strings.HasPrefix(l, "package ") {
				return strings.TrimPrefix(l, "package "), true
			}
			if strings.HasPrefix(l, "config ") {
				return strings.TrimPrefix(l, "config "), true
			}
			return "", false
		}
	case "kv":
		return func(l string) (string, bool) {
			if l != "" && l[0] != ' ' {
				k, _, ok := strings.Cut(l, ":")
				return k, ok
			}
			return "", false
		}
	}
	return nil
}
