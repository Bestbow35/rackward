package icons_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Bestbow35/rackward/internal/home"
	"github.com/Bestbow35/rackward/internal/icons"
)

// TestBundledIconsAreSafe walks the whole set: every SVG passes CheckSVG and
// is at most MaxSVG; every file in the index exists.
func TestBundledIconsAreSafe(t *testing.T) {
	all := icons.All()
	if len(all) < 100 {
		t.Fatalf("%d icons bundled: run make icons", len(all))
	}
	for _, i := range all {
		for _, dark := range []bool{false, true} {
			if dark && !i.OnDark {
				continue
			}
			b, typ, err := icons.Data(i.App, dark)
			if err != nil {
				t.Errorf("%s: %v", i.App, err)
				continue
			}
			if i.Type == "svg" {
				if len(b) > icons.MaxSVG {
					t.Errorf("%s: an SVG of %d bytes", i.App, len(b))
				}
				if err := icons.CheckSVG(b); err != nil {
					t.Errorf("%s: %v", i.File(dark), err)
				}
			} else if typ != "image/png" || !strings.HasPrefix(string(b), "\x89PNG") {
				t.Errorf("%s: not a PNG", i.File(dark))
			}
		}
	}
}

// TestAppsWithoutIcon lists the recognised apps the set has no icon for.
// Update the list when apps or ICONS_REF change.
func TestAppsWithoutIcon(t *testing.T) {
	want := []string{"atsumeru", "bambuddy", "discopanel", "edgeos", "exporter", "grimmory", "holyarrs", "network-optimizer", "nginx-ui", "node-exporter", "opencloud", "opendtu", "pegaprox", "pve-ups",
		"rackward", "swag-dashboard", "telltaledns", "tofa", "trek"}
	var got []string
	for _, a := range home.Apps {
		if _, ok := icons.ForApp(a.Slug); !ok && !slices.Contains(got, a.Slug) {
			got = append(got, a.Slug)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("apps without an icon: %v, want %v", got, want)
	}
}

// TestExtraIcons: the picker finds the icons for custom media apps (decision 0138).
func TestExtraIcons(t *testing.T) {
	for _, x := range slices.Concat(icons.Extra, icons.Cluster, icons.Sources) {
		if _, ok := icons.ForApp(x); !ok {
			t.Errorf("%s isn't bundled: run make icons", x)
		}
	}
	if r := icons.Search("discord", 5); len(r) == 0 || r[0].App != "discord" {
		t.Errorf("search discord: %+v", r)
	}
}

func TestCheckSVG(t *testing.T) {
	ok := []string{
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><defs><linearGradient id="g"/></defs><rect fill="url(#g)"/><use href="#g"/></svg>`,
		`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><style>.a{fill:#fff}</style></svg>`,
	}
	for _, s := range ok {
		if err := icons.CheckSVG([]byte(s)); err != nil {
			t.Errorf("refused a safe SVG: %v", err)
		}
	}
	bad := []string{
		`<svg><script>alert(1)</script></svg>`,
		`<svg onload="alert(1)"/>`,
		`<svg><foreignObject><p/></foreignObject></svg>`,
		`<svg><image href="https://example.invalid/x.png"/></svg>`,
		`<svg xmlns:xlink="http://www.w3.org/1999/xlink"><use xlink:href="other.svg#a"/></svg>`,
		`<svg><rect style="fill:url(https://example.invalid/a)"/></svg>`,
		`<svg><style>@import "https://example.invalid/a.css";</style></svg>`,
		`<!DOCTYPE svg [<!ENTITY x "y">]><svg>&x;</svg>`,
		`<svg><a href="javascript:alert(1)"/></svg>`,
		`<html/>`,
		`not xml`,
	}
	for _, s := range bad {
		if icons.CheckSVG([]byte(s)) == nil {
			t.Errorf("accepted %s", s)
		}
	}
}

func TestSearch(t *testing.T) {
	r := icons.Search("pi-hole", 5)
	if len(r) == 0 || r[0].App != "pihole" {
		t.Errorf("search pi-hole: %+v", r)
	}
	if len(icons.Search("", 10)) != 10 {
		t.Error("empty search with a limit")
	}
}

// TestRefMatchesMakefile: Ref is the ICONS_REF the set was made at.
func TestRefMatchesMakefile(t *testing.T) {
	b, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Skip(err)
	}
	if !strings.Contains(string(b), "ICONS_REF ?= "+icons.Ref) {
		t.Errorf("icons.Ref %s isn't the Makefile's ICONS_REF", icons.Ref)
	}
}
