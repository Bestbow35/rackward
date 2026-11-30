package diff

import (
	"testing"

	"github.com/Bestbow35/rackward/internal/collector"
	"github.com/Bestbow35/rackward/internal/model"
)

// Sizes are read with health: a cycle without them keeps the last ones, a
// cycle with them replaces them, and a removed source takes them along.
func TestStorageCarried(t *testing.T) {
	w := newWorld(t)
	snaps := func(used ...int64) map[string]*collector.Snapshot {
		s := collector.NewSnapshot("nas", "truenas")
		s.Devices = []model.Device{{Key: "nas", Kind: model.KindNAS, Name: "nas-01", Serial: "N1", Status: model.StatusUp, Source: "truenas"}}
		for i, u := range used {
			s.Storage = append(s.Storage, model.StorageArea{DeviceKey: "nas", Kind: model.AreaDataset,
				Name: []string{"tank/a", "tank/b"}[i], Used: u})
		}
		return map[string]*collector.Snapshot{"nas": s}
	}
	w.cycle(snaps(1, 2))
	if st := w.state.Storage; len(st) != 2 || st[0].Source != "nas" || st[0].DeviceID != w.state.Devices[0].ID || st[0].ReadAt.IsZero() {
		t.Fatalf("storage %+v", st)
	}
	first := w.state.Storage[0].ReadAt
	want(t, w.cycle(snaps()))
	if st := w.state.Storage; len(st) != 2 || !st[0].ReadAt.Equal(first) {
		t.Fatalf("not carried: %+v", st)
	}
	want(t, w.cycle(snaps(9)))
	if st := w.state.Storage; len(st) != 1 || st[0].Used != 9 {
		t.Fatalf("not replaced: %+v", st)
	}
	w.cycle(map[string]*collector.Snapshot{})
	if len(w.state.Storage) != 0 {
		t.Fatalf("a removed source kept its storage: %+v", w.state.Storage)
	}
}
