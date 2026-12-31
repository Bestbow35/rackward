package faceplate

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ExportYAML renders a layout as a hint file (faceplates/<vendor>/<model>.yaml),
// ready to drop into a data dir or send as a pull request ("Export faceplate").
func ExportYAML(l *Layout, vendor, from string) []byte {
	var b strings.Builder
	q := strconv.Quote
	fmt.Fprintf(&b, "# Exported from Rackward on %s (%s).\n", time.Now().UTC().Format("2006-01-02"), from)
	fmt.Fprintf(&b, "# Save as faceplates/%s/%s.yaml. Before a pull request, check it against a\n",
		fileSafe(strings.ToLower(vendor), "vendor"), fileSafe(l.Model, "model"))
	b.WriteString("# front photo of the device and say which one in a comment here.\n")
	fmt.Fprintf(&b, "model: %s\n", q(l.Model))
	fmt.Fprintf(&b, "height_u: %s\n", strconv.FormatFloat(l.HeightU, 'f', -1, 64))
	if l.Look != "" {
		fmt.Fprintf(&b, "look: %s\n", q(l.Look))
	}
	b.WriteString("groups:\n")
	for _, g := range l.Groups {
		fmt.Fprintf(&b, "  - type: %s\n", g.Type)
		fmt.Fprintf(&b, "    count: %d\n", g.Count)
		fmt.Fprintf(&b, "    rows: %d\n", max(g.Rows, 1))
		if g.Order != "" {
			fmt.Fprintf(&b, "    order: %s\n", g.Order)
		}
		if g.Start > 0 {
			fmt.Fprintf(&b, "    start: %d\n", g.Start)
		}
		if g.Cluster > 0 {
			fmt.Fprintf(&b, "    cluster: %d\n", g.Cluster)
		}
		if g.Label != "" {
			fmt.Fprintf(&b, "    label: %s\n", q(g.Label))
		}
		if g.Break {
			b.WriteString("    break: true\n")
		}
		if g.Below {
			b.WriteString("    below: true\n")
		}
		if g.Gap > 0 {
			fmt.Fprintf(&b, "    gap: %d\n", g.Gap)
		}
		if g.NamePattern != "" {
			fmt.Fprintf(&b, "    name_pattern: %s\n", q(g.NamePattern))
		}
		oses := make([]string, 0, len(g.NamePatterns))
		for k := range g.NamePatterns {
			oses = append(oses, k)
		}
		slices.Sort(oses)
		for _, k := range oses {
			fmt.Fprintf(&b, "    name_pattern_%s: %s\n", fileSafe(k, "os"), q(g.NamePatterns[k]))
		}
		if len(g.Ports) > 0 {
			b.WriteString("    ports: # by position; interface pins a port there (decision 0083)\n")
			for _, p := range g.Ports {
				f := []string{}
				if p.Interface != "" {
					f = append(f, "interface: "+q(p.Interface))
				}
				if p.Label != "" {
					f = append(f, "label: "+q(p.Label))
				}
				fmt.Fprintf(&b, "      - {%s}\n", strings.Join(f, ", "))
			}
		}
	}
	return []byte(b.String())
}

// fileSafe keeps letters, digits, '+', '-', '_' and '.' so a name can't
// escape its directory.
func fileSafe(s, def string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("+-_.", r):
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return def
	}
	return out
}
