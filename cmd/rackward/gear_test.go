package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Bestbow35/rackward/internal/config"
	"github.com/Bestbow35/rackward/internal/model"
	"github.com/Bestbow35/rackward/internal/store"
)

// A device keeps a NetBox type under its bare slug. Its gear, which stays when the device leaves (decision 0207), needs it as "nb/…".
func TestKeptGearOfANetBoxType(t *testing.T) {
	ctx := context.Background()
	cfg := &config.Config{}
	cfg.Storage.Path = filepath.Join(t.TempDir(), "g.db")
	st, err := store.Open(ctx, cfg.Storage.Path, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	lib, _, err := loadGear(ctx, cfg, st, quietLog())
	if err != nil {
		t.Fatal(err)
	}
	const slug = "netgear-gs308t"
	if lib.Get(slug) != nil || lib.Get("nb/"+slug) == nil {
		t.Fatalf("%s should be in the port catalog only", slug)
	}
	dev, err := st.AddManualDevice(ctx, store.ManualDevice{Name: "sw-attic-03", Kind: model.KindSwitch, Gear: slug})
	if err != nil {
		t.Fatal(err)
	}
	rack, err := st.AddRack(ctx, "R", 12, 19)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddRackItem(ctx, store.RackItem{RackID: rack, Kind: "switch", DeviceID: dev, Position: 1, Height: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteManualDevice(ctx, dev); err != nil {
		t.Fatal(err)
	}
	racks, err := st.Racks(ctx)
	if err != nil || len(racks) != 1 || len(racks[0].Items) != 1 || racks[0].Items[0].Gear != "nb/"+slug {
		t.Fatalf("racks = %+v, %v", racks, err)
	}
}
