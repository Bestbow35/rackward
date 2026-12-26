// Command icons writes internal/icons/bundled from a homarr-labs/dashboard-icons
// checkout at ICONS_REF (`make icons`): one icon per app internal/home
// recognises and per icons.Extra, its variant for dark backgrounds when the set has one. -paths
// prints the files it needs (so the checkout can fetch only those).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/icons"
)

type meta struct {
	Base    string            `json:"base"`
	Aliases []string          `json:"aliases"`
	Colors  map[string]string `json:"colors"`
}

func main() {
	src := flag.String("src", "", "a dashboard-icons checkout")
	out := flag.String("out", "internal/icons/bundled", "where to write")
	paths := flag.Bool("paths", false, "print the files needed, relative to the checkout")
	flag.Parse()
	if err := run(*src, *out, *paths); err != nil {
		fmt.Fprintln(os.Stderr, "icons:", err)
		os.Exit(1)
	}
}

// variants: the icon for light backgrounds, and the one for dark ("" = none).
func variants(name string, m meta) (string, string) {
	light, dark := name, ""
	if v := m.Colors["dark"]; v != "" {
		light = v
	}
	if v := m.Colors["light"]; v != "" && v != light {
		dark = v
	}
	return light, dark
}

func run(src, out string, onlyPaths bool) error {
	b, err := os.ReadFile(filepath.Join(src, "metadata.json")) //nolint:gosec // the checkout `make icons` made
	if err != nil {
		return err
	}
	all := map[string]meta{}
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	type pick struct {
		app, name string
		m         meta
	}
	var picks []pick
	seen := map[string]bool{}
	slugs := slices.Clone(icons.Extra)
	for _, a := range home.Apps {
		slugs = append(slugs, a.Slug)
	}
	for _, slug := range slugs {
		if seen[slug] {
			continue
		}
		seen[slug] = true
		name := slug
		if n := icons.Names[slug]; n != "" {
			name = n
		}
		if m, ok := all[name]; ok {
			picks = append(picks, pick{slug, name, m})
		}
	}
	sort.Slice(picks, func(i, j int) bool { return picks[i].app < picks[j].app })
	if onlyPaths {
		for _, p := range picks {
			l, d := variants(p.name, p.m)
			for _, n := range []string{l, d} {
				if n != "" {
					fmt.Printf("svg/%s.svg\npng/%s.png\n", n, n)
				}
			}
		}
		fmt.Println("LICENSE")
		return nil
	}
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil { //nolint:gosec // committed source files
		return err
	}
	// one returns the best file of a variant: the SVG when it's small and
	// safe, else the PNG.
	one := func(n string) ([]byte, string, error) {
		svg, err := os.ReadFile(filepath.Join(src, "svg", n+".svg")) //nolint:gosec // names from the set's own metadata
		if err == nil && len(svg) <= icons.MaxSVG && icons.CheckSVG(svg) == nil {
			return svg, "svg", nil
		}
		png, err := os.ReadFile(filepath.Join(src, "png", n+".png")) //nolint:gosec // names from the set's own metadata
		return png, "png", err
	}
	var index []icons.Icon
	for _, p := range picks {
		l, d := variants(p.name, p.m)
		data, typ, err := one(l)
		if err != nil {
			fmt.Fprintf(os.Stderr, "icons: %s: no usable file: %v\n", p.app, err)
			continue
		}
		ic := icons.Icon{App: p.app, Name: p.name, Aliases: slices.Compact(slices.Sorted(slices.Values(p.m.Aliases))), Type: typ}
		if d != "" {
			// Both variants share one type, so the page swaps them at once.
			dd, dt, err := one(d)
			if err == nil && dt != typ && typ == "svg" {
				png, err2 := os.ReadFile(filepath.Join(src, "png", l+".png")) //nolint:gosec // names from the set's own metadata
				if err2 == nil {
					data, typ, ic.Type = png, "png", "png"
				}
			}
			if err == nil && dt == typ {
				ic.OnDark = true
				if err := os.WriteFile(filepath.Join(out, ic.File(true)), dd, 0o644); err != nil { //nolint:gosec // committed source files
					return err
				}
			}
		}
		if err := os.WriteFile(filepath.Join(out, ic.File(false)), data, 0o644); err != nil { //nolint:gosec // committed source files
			return err
		}
		index = append(index, ic)
	}
	// The set's licence travels with it (Apache-2.0).
	lic, err := os.ReadFile(filepath.Join(src, "LICENSE")) //nolint:gosec // the checkout `make icons` made
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "LICENSE"), lic, 0o644); err != nil { //nolint:gosec // committed source files
		return err
	}
	ib, err := json.MarshalIndent(index, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "index.json"), append(ib, '\n'), 0o644); err != nil { //nolint:gosec // committed source files
		return err
	}
	fmt.Printf("icons: %d apps\n", len(index))
	return nil
}
