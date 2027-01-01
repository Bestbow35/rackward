package all

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
)

// Every source names a pool's or storage's sizes its own way. The forecast
// (decision 0133) works in bytes when it can, so whatever a source gives a
// fill level for has to be readable as "this much of that much" too.
func TestFillLevelsHaveBytes(t *testing.T) {
	const root = "../../../testdata"
	kinds, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	for _, k := range kinds {
		parse, ok := collector.ParserFor(k.Name())
		if !ok {
			continue
		}
		dirs := []string{filepath.Join(root, k.Name())}
		subs, _ := os.ReadDir(dirs[0])
		for _, s := range subs {
			if s.IsDir() && s.Name() != "raw" {
				dirs = append(dirs, filepath.Join(dirs[0], s.Name()))
			}
		}
		for _, dir := range dirs {
			raw, err := collector.ReadRaw(dir)
			if err != nil {
				continue
			}
			snap, err := parse(k.Name(), raw)
			if err != nil || snap == nil {
				continue
			}
			for i := range snap.Health {
				h := &snap.Health[i]
				if h.UsedPct == nil || !h.Fills() {
					continue
				}
				seen[k.Name()]++
				if _, _, ok := h.Bytes(); !ok {
					t.Errorf("%s: %s is %.1f%% full, but its sizes don't say so: %v", dir, h.Key(), *h.UsedPct, h.Detail)
				}
			}
		}
	}
	for _, k := range []string{"proxmox", "truenas", "unraid", "synology", "qnap", "unifi_drive", "storwize"} {
		if seen[k] == 0 {
			t.Errorf("%s: no fill level in its fixtures", k)
		}
	}
}
