package api

import (
	"slices"
	"testing"

	"github.com/Bestbow35/rackward/internal/sources"
)

// Every logo named is bundled and belongs to a kind there is; the ones without a logo are listed here on purpose.
func TestSourceLogos(t *testing.T) {
	var without []string
	seen := map[string]bool{}
	for _, k := range sourceKinds() {
		seen[k.Kind] = true
		if k.Icon == "" {
			without = append(without, k.Kind)
		}
	}
	if len(sources.Kinds()) == 0 {
		t.Skip("no source kinds registered in this test binary")
	}
	slices.Sort(without)
	if want := []string{"backup_status", "edgeos", "genieacs", "ilo", "kea", "msa", "redfish", "smartplug", "snmp", "storwize", "telltaledns", "tplink_easysmart"}; !slices.Equal(without, want) {
		t.Errorf("kinds without a logo: %v, want %v", without, want)
	}
	for kind, slug := range sourceLogos {
		if u, _ := bundledURLs(slug); u == "" {
			t.Errorf("%s: icon %q isn't bundled: run make icons", kind, slug)
		}
		if !seen[kind] {
			t.Errorf("%s has a logo but is no source kind", kind)
		}
	}
}
