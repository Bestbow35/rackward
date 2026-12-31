package sources

import (
	"path/filepath"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
)

// Every NAS source reports its storage, so the Media page fills in whichever
// one is added (decision 0046). A new storage kind needs a line here with a
// fixture that gives areas.
func TestEveryNASReportsStorage(t *testing.T) {
	fixtures := map[string][]string{
		"truenas":     {"truenas/25.10", "truenas/synthetic-storage"},
		"unraid":      {"unraid/7.2"},
		"synology":    {"synology/7.2"},
		"qnap":        {"qnap/5.2"},
		"unifi_drive": {"unifi_drive/synthetic-unas"},
		"msa":         {"msa/synthetic-p2000-g3"},
		"storwize":    {"storwize/synthetic-v5000"},
	}
	for _, k := range Kinds() {
		if k.Category != "storage" {
			continue
		}
		dirs, ok := fixtures[k.Kind]
		if !ok {
			t.Errorf("%s: a NAS kind with no storage fixture: report model.StorageArea and add it here", k.Kind)
			continue
		}
		raw := collector.Raw{}
		for _, d := range dirs {
			r, err := collector.ReadRaw(filepath.Join("../../testdata", d))
			if err != nil {
				t.Fatal(err)
			}
			for name, b := range r {
				raw[name] = b
			}
		}
		parse, ok := collector.ParserFor(k.Kind)
		if !ok {
			t.Fatalf("%s: no parser", k.Kind)
		}
		snap, err := parse("nas", raw)
		if err != nil {
			t.Fatal(err)
		}
		sized := 0
		for _, a := range snap.Storage {
			if a.Source != "nas" || a.Name == "" || a.Kind == "" || a.DeviceKey == "" || a.Used < 0 || (a.Unsized && a.Used != 0) {
				t.Errorf("%s: area %+v", k.Kind, a)
			}
			if !a.Unsized && a.Used > 0 {
				sized++
			}
		}
		if sized == 0 {
			t.Errorf("%s: no area with a size (%d areas)", k.Kind, len(snap.Storage))
		}
	}
}
